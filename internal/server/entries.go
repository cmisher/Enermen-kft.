package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"enermen-munkalap/internal/parser"
	"enermen-munkalap/internal/store"
)

type ProjectInfo struct {
	ID    int64   `json:"id"`
	Name  string  `json:"name"`
	Exact bool    `json:"exact"`
	Score float64 `json:"score"`
}

type MatInfo struct {
	Name       string   `json:"name"`
	Qty        float64  `json:"qty"`
	Unit       string   `json:"unit"`
	Ordered    float64  `json:"ordered"`
	UsedBefore float64  `json:"used_before"`
	Left       float64  `json:"left"`
	Flags      []string `json:"flags"`
}

type PreviewBlock struct {
	parser.Block
	Project    *ProjectInfo `json:"project"`
	NewProject bool         `json:"new_project"`
	MatInfo    []MatInfo    `json:"materials_info"`
	Day        *DayView     `json:"day"`
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
		Date string `json:"date"`
	}
	if !decode(w, r, &in) {
		return
	}
	date := in.Date
	if !validDate(date) {
		date = s.today()
	}
	res := parser.Parse(in.Text, date)
	me := userFrom(r)
	c, err := s.newDayCtx()
	if err != nil {
		serverErr(w, err)
		return
	}

	blocks := make([]PreviewBlock, len(res.Blocks))
	var prev *ProjectInfo
	// running balance adjustments for earlier blocks of the same paste
	type bk struct {
		p int64
		k string
		u string
	}
	usedNow := map[bk]float64{}
	balCache := map[int64][]store.BalanceRow{}
	extraOT := map[string][]int{}
	for i, b := range res.Blocks {
		pb := PreviewBlock{Block: b, MatInfo: []MatInfo{}}
		if b.SiteLine != "" {
			m, err := s.st.MatchProject(s.st.DB, b.SiteLine)
			if err != nil {
				serverErr(w, err)
				return
			}
			if m != nil {
				pb.Project = &ProjectInfo{ID: m.ProjectID, Name: m.Name, Exact: m.Exact, Score: m.Score}
			} else {
				pb.NewProject = true
			}
		} else if prev != nil {
			cp := *prev
			pb.Project = &cp
		}
		if pb.Project != nil {
			prev = pb.Project
		}
		for _, mat := range b.Materials {
			mi := MatInfo{Name: mat.Name, Qty: mat.Qty, Unit: mat.Unit, Flags: []string{}}
			if pb.Project == nil {
				mi.Flags = append(mi.Flags, "nincs_projekt")
				mi.Left = -mat.Qty
				pb.MatInfo = append(pb.MatInfo, mi)
				continue
			}
			rows, ok := balCache[pb.Project.ID]
			if !ok {
				rows, err = s.st.Balance(s.st.DB, pb.Project.ID)
				if err != nil {
					serverErr(w, err)
					return
				}
				balCache[pb.Project.ID] = rows
			}
			key := parser.Key(mat.Name)
			otherUnits := []string{}
			for _, row := range rows {
				if parser.Key(row.Material) != key {
					continue
				}
				if row.Unit == mat.Unit {
					mi.Ordered, mi.UsedBefore = row.Ordered, row.Used
				} else if row.Ordered > 0 {
					otherUnits = append(otherUnits, row.Unit)
				}
			}
			k := bk{pb.Project.ID, key, mat.Unit}
			mi.UsedBefore += usedNow[k]
			usedNow[k] += mat.Qty
			mi.Left = mi.Ordered - mi.UsedBefore - mat.Qty
			if mi.Ordered == 0 {
				mi.Flags = append(mi.Flags, "nincs_rendelés")
				if len(otherUnits) > 0 {
					mi.Flags = append(mi.Flags, "mértékegység_eltérés (rendelve: "+strings.Join(otherUnits, ", ")+")")
				}
			} else if mi.Left < 0 {
				mi.Flags = append(mi.Flags, "nincs_fedezet")
			}
			pb.MatInfo = append(pb.MatInfo, mi)
		}
		if b.OvertimeMin != nil {
			extraOT[b.Date] = append(extraOT[b.Date], *b.OvertimeMin)
		}
		blocks[i] = pb
	}
	// Day results once per date, counting every pasted block's overtime.
	dayViews := map[string]*DayView{}
	for i := range blocks {
		d := blocks[i].Date
		if _, ok := dayViews[d]; !ok {
			es, err := s.st.ListEntries(store.EntryFilter{From: d, To: d, AuthorID: me.ID})
			if err != nil {
				serverErr(w, err)
				return
			}
			v, err := c.resolve(me, d, es, extraOT[d])
			if err != nil {
				serverErr(w, err)
				return
			}
			v.Entries = nil
			dayViews[d] = &v
		}
		blocks[i].Day = dayViews[d]
	}
	writeJSON(w, http.StatusOK, map[string]any{"blocks": blocks, "warnings": res.Warnings})
}

type saveBlock struct {
	SiteLine    string              `json:"site_line"`
	ProjectID   int64               `json:"project_id"`
	NewProject  string              `json:"new_project"`
	Date        string              `json:"date"`
	DayPart     string              `json:"day_part"`
	Description string              `json:"description"`
	OvertimeMin *int                `json:"overtime_min"`
	Materials   []store.MaterialUse `json:"materials"`
	Raw         string              `json:"raw"`
	// MaterialsText and Tools are free text; nil on update keeps the stored value.
	MaterialsText *string `json:"materials_text"`
	Tools         *string `json:"tools"`
}

func cleanEntry(b *saveBlock) error {
	b.Description = cleanText(b.Description)
	b.DayPart = strings.ToLower(strings.TrimSpace(b.DayPart))
	if !validDate(b.Date) {
		return fmt.Errorf("érvénytelen dátum: %q", b.Date)
	}
	if b.DayPart != "" && b.DayPart != "de" && b.DayPart != "du" {
		return fmt.Errorf("a nap része csak de vagy du lehet")
	}
	if b.Description == "" {
		return errors.New("a leírás nem lehet üres")
	}
	if b.OvertimeMin != nil && (*b.OvertimeMin < -24*60 || *b.OvertimeMin > 24*60) {
		return errors.New("érvénytelen túlóra")
	}
	mats := make([]store.MaterialUse, 0, len(b.Materials))
	for _, m := range b.Materials {
		m.Name = cleanText(m.Name)
		m.Unit = parser.NormalizeUnit(m.Unit)
		if m.Unit == "" {
			m.Unit = "db"
		}
		if m.Name == "" || m.Qty <= 0 {
			return errors.New("az anyagnak neve és pozitív mennyisége kell legyen")
		}
		mats = append(mats, m)
	}
	b.Materials = mats
	if b.MaterialsText != nil {
		t := cleanText(*b.MaterialsText)
		b.MaterialsText = &t
	}
	if b.Tools != nil {
		t := cleanText(*b.Tools)
		b.Tools = &t
	}
	return nil
}

func strVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (s *Server) handleSaveEntries(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Blocks []saveBlock `json:"blocks"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Blocks) == 0 {
		writeErr(w, http.StatusBadRequest, "Nincs mentendő blokk")
		return
	}
	me := userFrom(r)
	for i := range in.Blocks {
		if err := cleanEntry(&in.Blocks[i]); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("%d. blokk: %s", i+1, err))
			return
		}
	}
	var ids []int64
	projects := map[int64]bool{}
	err := s.st.Tx(r.Context(), func(tx *storeTx) error {
		for i, b := range in.Blocks {
			pid := b.ProjectID
			if pid == 0 {
				name := cleanText(b.NewProject)
				if name == "" {
					return fmt.Errorf("%d. blokk: válassz vagy adj meg projektet", i+1)
				}
				m, err := s.st.MatchProject(tx, name)
				if err != nil {
					return err
				}
				if m != nil && m.Exact {
					pid = m.ProjectID
				} else {
					p, err := store.CreateProject(tx, name, "", "", "")
					if err != nil {
						return err
					}
					pid = p.ID
				}
			} else {
				var n int
				if err := tx.QueryRow("SELECT COUNT(*) FROM projects WHERE id=?", pid).Scan(&n); err != nil || n == 0 {
					return fmt.Errorf("%d. blokk: ismeretlen projekt", i+1)
				}
			}
			if b.SiteLine != "" {
				store.AddAlias(tx, pid, b.SiteLine)
			}
			id, err := store.InsertEntry(tx, store.EntryInput{
				AuthorID: me.ID, Date: b.Date, DayPart: b.DayPart, ProjectID: pid, Description: b.Description,
				OvertimeMin: b.OvertimeMin, SiteLine: b.SiteLine, RawBlock: b.Raw, Materials: b.Materials,
				MaterialsText: strVal(b.MaterialsText), Tools: strVal(b.Tools),
			})
			if err != nil {
				return err
			}
			ids = append(ids, id)
			projects[pid] = true
		}
		return nil
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	entries, err := s.st.ListEntries(store.EntryFilter{IDs: ids})
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"entries": entries, "warnings": s.balanceWarnings(entries)})
}

// balanceWarnings lists materials of the given entries whose project balance is negative.
func (s *Server) balanceWarnings(entries []store.Entry) []string {
	out := []string{}
	seen := map[string]bool{}
	cache := map[int64][]store.BalanceRow{}
	for _, e := range entries {
		rows, ok := cache[e.ProjectID]
		if !ok {
			rows, _ = s.st.Balance(s.st.DB, e.ProjectID)
			cache[e.ProjectID] = rows
		}
		for _, m := range e.Materials {
			for _, row := range rows {
				if parser.Key(row.Material) == parser.Key(m.Name) && row.Unit == m.Unit && row.Left < 0 {
					msg := fmt.Sprintf("%s / %s: egyenleg %g %s", e.Project, row.Material, row.Left, row.Unit)
					if len(row.Flags) > 0 {
						msg += " (" + strings.Join(row.Flags, ", ") + ")"
					}
					if !seen[msg] {
						seen[msg] = true
						out = append(out, msg)
					}
				}
			}
		}
	}
	return out
}

func (s *Server) handleListEntries(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.EntryFilter{From: q.Get("from"), To: q.Get("to"), ProjectID: parseInt64(q.Get("project"))}
	if (f.From != "" && !validDate(f.From)) || (f.To != "" && !validDate(f.To)) {
		writeErr(w, http.StatusBadRequest, "Érvénytelen dátum")
		return
	}
	if q.Get("user") != "all" && q.Get("user") != "" {
		uid, ok := s.userFilter(r)
		if !ok {
			writeErr(w, http.StatusBadRequest, "Érvénytelen felhasználó")
			return
		}
		f.AuthorID = uid
	}
	if f.From == "" && f.To == "" && f.ProjectID == 0 {
		f.From = s.today()[:7] + "-01"
	}
	es, err := s.st.ListEntries(f)
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, es)
}

func (s *Server) ownedEntry(w http.ResponseWriter, r *http.Request) (*store.Entry, bool) {
	id, ok := idParam(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "Érvénytelen azonosító")
		return nil, false
	}
	e, err := s.st.EntryByID(id)
	if err != nil {
		serverErr(w, err)
		return nil, false
	}
	me := userFrom(r)
	if e.AuthorID != me.ID && !me.IsAdmin {
		writeErr(w, http.StatusForbidden, "Csak a saját bejegyzésed módosíthatod")
		return nil, false
	}
	return e, true
}

func (s *Server) handleUpdateEntry(w http.ResponseWriter, r *http.Request) {
	e, ok := s.ownedEntry(w, r)
	if !ok {
		return
	}
	var b saveBlock
	if !decode(w, r, &b) {
		return
	}
	if err := cleanEntry(&b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if b.ProjectID == 0 {
		b.ProjectID = e.ProjectID
	}
	mt, tl := e.MaterialsText, e.Tools
	if b.MaterialsText != nil {
		mt = *b.MaterialsText
	}
	if b.Tools != nil {
		tl = *b.Tools
	}
	err := s.st.Tx(r.Context(), func(tx *storeTx) error {
		return store.UpdateEntry(tx, e.ID, store.EntryInput{Date: b.Date, DayPart: b.DayPart, ProjectID: b.ProjectID,
			Description: b.Description, OvertimeMin: b.OvertimeMin, Materials: b.Materials,
			MaterialsText: mt, Tools: tl})
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ne, _ := s.st.EntryByID(e.ID)
	writeJSON(w, http.StatusOK, map[string]any{"entry": ne, "warnings": s.balanceWarnings([]store.Entry{*ne})})
}

func (s *Server) handleDeleteEntry(w http.ResponseWriter, r *http.Request) {
	e, ok := s.ownedEntry(w, r)
	if !ok {
		return
	}
	if err := s.st.DeleteEntry(e.ID); err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
