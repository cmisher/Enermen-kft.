package server

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"enermen-munkalap/internal/overtime"
	"enermen-munkalap/internal/store"
	"enermen-munkalap/internal/xlsx"
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// hoursHU renders minutes as decimal hours with a decimal comma ("1,5").
func hoursHU(min int) string {
	h := float64(min) / 60
	s := strconv.FormatFloat(h, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return strings.ReplaceAll(s, ".", ",")
}

func hoursPtr(p *int) string {
	if p == nil {
		return ""
	}
	return hoursHU(*p)
}

func intPtr(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

var basisHU = map[string]string{
	overtime.BasisManualOT:    "kézi túlóra",
	overtime.BasisManualHours: "kézi óraszám",
	overtime.BasisPunches:     "időbélyegek",
	overtime.BasisUnresolved:  "lezáratlan időbélyeg",
	overtime.BasisHoursNeeded: "óraszám szükséges",
	overtime.BasisNoData:      "nincs adat",
}

// csvSafe neutralises spreadsheet formula injection in text cells.
var negHours = regexp.MustCompile(`^-\d+(,\d+)? óra$`)

func csvSafe(s string) string {
	if negHours.MatchString(s) {
		return s
	}
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func qtyHU(q float64) string {
	return strings.ReplaceAll(strconv.FormatFloat(q, 'f', -1, 64), ".", ",")
}

// materialsText writes materials the way people type them: "3db ds18b20, 2m kábel".
func materialsText(ms []store.MaterialUse) string {
	parts := make([]string, 0, len(ms))
	for _, m := range ms {
		parts = append(parts, qtyHU(m.Qty)+m.Unit+" "+m.Name)
	}
	return strings.Join(parts, ", ")
}

// entryMaterials prefers the Anyagok text as it was typed or imported.
func entryMaterials(e store.Entry) string {
	if e.MaterialsText != "" {
		return e.MaterialsText
	}
	return materialsText(e.Materials)
}

func otText(min int) string { return hoursHU(min) + " óra" }

type exportRow struct {
	date  time.Time
	user  string
	entry store.Entry
	ot    string
}

// statusCell colours project status: kész green, other notes red, empty plain.
func statusCell(status string) xlsx.Cell {
	s := strings.TrimSpace(status)
	if s == "" {
		return xlsx.S("", xlsx.ProjectNote)
	}
	if strings.EqualFold(s, "kész") {
		return xlsx.S(status, xlsx.ProjectStatus)
	}
	return xlsx.S(status, xlsx.ProjectStatusNote)
}

// layoutSheet builds the sheet in the layout of the real Excel: columns
// Dátum | Elvégzett munka | Anyagok | Túlóra | ESZKÖZLISTA, grouped by project.
// Each project starts with a header row (name, status, ordered materials or the
// imported materials note, project tools) and ends with a blank row. With
// several users a sixth column Munkatárs is appended (CSV only; XLSX uses one
// sheet per person instead).
func (s *Server) layoutSheet(days []DayView, withUser bool, projectFilter int64) (xlsx.Sheet, error) {
	return s.layoutSheetNamed(days, withUser, projectFilter, "Munkalap")
}

func (s *Server) layoutSheetNamed(days []DayView, withUser bool, projectFilter int64, name string) (xlsx.Sheet, error) {
	projects, err := s.st.ListProjects()
	if err != nil {
		return xlsx.Sheet{}, err
	}
	byID := map[int64]store.Project{}
	for _, p := range projects {
		byID[p.ID] = p
	}
	bal, err := s.st.Balance(s.st.DB, 0)
	if err != nil {
		return xlsx.Sheet{}, err
	}
	ordered := map[int64][]string{}
	for _, b := range bal {
		if b.Ordered > 0 {
			ordered[b.ProjectID] = append(ordered[b.ProjectID], qtyHU(b.Ordered)+b.Unit+" "+b.Material)
		}
	}

	rows := map[int64][]exportRow{}
	for _, d := range days {
		if len(d.Entries) == 0 {
			continue
		}
		t, _ := time.Parse("2006-01-02", d.Date)
		firstID := d.Entries[0].ID
		for _, e := range d.Entries {
			if projectFilter != 0 && e.ProjectID != projectFilter {
				continue
			}
			ot := ""
			switch {
			case d.Override.OvertimeMin != nil:
				if e.ID == firstID && *d.Override.OvertimeMin != 0 {
					ot = otText(*d.Override.OvertimeMin)
				}
			case e.OvertimeMin != nil:
				if *e.OvertimeMin != 0 {
					ot = otText(*e.OvertimeMin)
				}
			case d.EntryOTMin == nil && e.ID == firstID && d.Result.OvertimeMin != nil && *d.Result.OvertimeMin != 0:
				ot = otText(*d.Result.OvertimeMin)
			}
			rows[e.ProjectID] = append(rows[e.ProjectID], exportRow{date: t, user: d.User, entry: e, ot: ot})
		}
	}
	ids := make([]int64, 0, len(rows))
	for id := range rows {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		return strings.ToLower(byID[ids[i]].Name) < strings.ToLower(byID[ids[j]].Name)
	})

	head := []xlsx.Cell{xlsx.S("Dátum", xlsx.Header), xlsx.S("Elvégzett munka", xlsx.Header), xlsx.S("Anyagok", xlsx.Header), xlsx.S("Túlóra", xlsx.Header), xlsx.S("ESZKÖZLISTA", xlsx.Header)}
	widths := []float64{26, 90, 72, 12, 36}
	if withUser {
		head = append(head, xlsx.S("Munkatárs", xlsx.Header))
		widths = append(widths, 20)
	}
	if name == "" {
		name = "Munkalap"
	}
	sh := xlsx.Sheet{Name: name, Widths: widths, FreezeRows: 1, Rows: [][]xlsx.Cell{head}}
	for _, id := range ids {
		p := byID[id]
		note := strings.Join(ordered[id], ", ")
		if note == "" {
			note = p.MaterialsNote
		}
		hdr := []xlsx.Cell{xlsx.S(p.Name, xlsx.ProjectName), statusCell(p.Status), xlsx.S(note, xlsx.ProjectNote), xlsx.S("", xlsx.ProjectNote), xlsx.S(p.Tools, xlsx.ProjectNote)}
		if withUser {
			hdr = append(hdr, xlsx.S("", xlsx.ProjectNote))
		}
		sh.Rows = append(sh.Rows, hdr)
		rs := rows[id]
		sort.SliceStable(rs, func(i, j int) bool {
			if !rs[i].date.Equal(rs[j].date) {
				return rs[i].date.Before(rs[j].date)
			}
			return rs[i].entry.ID < rs[j].entry.ID
		})
		for _, r := range rs {
			row := []xlsx.Cell{xlsx.D(r.date, xlsx.Date), xlsx.S(r.entry.Description, xlsx.Wrap), xlsx.S(entryMaterials(r.entry), xlsx.Wrap), xlsx.S(r.ot, xlsx.Overtime), xlsx.S(r.entry.Tools, xlsx.Wrap)}
			if withUser {
				row = append(row, xlsx.S(r.user, xlsx.Muted))
			}
			sh.Rows = append(sh.Rows, row)
		}
		sh.Rows = append(sh.Rows, []xlsx.Cell{})
	}
	return sh, nil
}

// layoutSheets returns one 5-column Munkalap sheet. With several people (all),
// it returns one sheet per person named after them, matching the real Excel
// (no person column).
func (s *Server) layoutSheets(days []DayView, all bool, projectFilter int64) ([]xlsx.Sheet, error) {
	if !all {
		sh, err := s.layoutSheetNamed(days, false, projectFilter, "Munkalap")
		if err != nil {
			return nil, err
		}
		return []xlsx.Sheet{sh}, nil
	}
	byUser := map[string][]DayView{}
	for _, d := range days {
		byUser[d.User] = append(byUser[d.User], d)
	}
	names := make([]string, 0, len(byUser))
	for n := range byUser {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		return strings.ToLower(names[i]) < strings.ToLower(names[j])
	})
	out := make([]xlsx.Sheet, 0, len(names))
	for _, n := range names {
		has := false
		for _, d := range byUser[n] {
			for _, e := range d.Entries {
				if projectFilter == 0 || e.ProjectID == projectFilter {
					has = true
					break
				}
			}
			if has {
				break
			}
		}
		if !has {
			continue
		}
		sh, err := s.layoutSheetNamed(byUser[n], false, projectFilter, n)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	if len(out) == 0 {
		sh, err := s.layoutSheetNamed(nil, false, projectFilter, "Munkalap")
		if err != nil {
			return nil, err
		}
		return []xlsx.Sheet{sh}, nil
	}
	return out, nil
}

func hoursCell(p *int) xlsx.Cell {
	if p == nil {
		return xlsx.S("", xlsx.Number)
	}
	return xlsx.N(float64(*p)/60, xlsx.Number)
}

func intCell(p *int) xlsx.Cell {
	if p == nil {
		return xlsx.S("", xlsx.Number)
	}
	return xlsx.N(float64(*p), xlsx.Number)
}

func daysSheet(days []DayView, totals []userTotals) xlsx.Sheet {
	sh := xlsx.Sheet{Name: "Napi összesítő", FreezeRows: 1, Widths: []float64{14, 12, 20, 12, 14, 12, 18, 18, 18, 22, 70}}
	hdrs := []string{"Dátum", "Nap", "Munkatárs", "Bejegyzések", "Munkaidő (óra)", "Túlóra (óra)", "Szükséges pihenő (perc)", "Kivett pihenő (perc)", "Hiányzó pihenő (perc)", "Számítás módja", "Megjegyzés"}
	var hr []xlsx.Cell
	for _, h := range hdrs {
		hr = append(hr, xlsx.S(h, xlsx.Header))
	}
	sh.Rows = append(sh.Rows, hr)
	for _, d := range days {
		res := d.Result
		if len(d.Entries) == 0 && res.OvertimeMin == nil && res.WorkedMin == nil {
			continue
		}
		t, _ := time.Parse("2006-01-02", d.Date)
		sh.Rows = append(sh.Rows, []xlsx.Cell{xlsx.D(t, xlsx.Date), xlsx.S(d.Weekday, xlsx.Default), xlsx.S(d.User, xlsx.Default),
			xlsx.N(float64(len(d.Entries)), xlsx.Number), hoursCell(res.WorkedMin), hoursCell(res.OvertimeMin),
			intCell(res.RequiredRestMin), intCell(res.RestTakenMin), intCell(res.MissingRestMin),
			xlsx.S(basisHU[res.Basis], xlsx.Default), xlsx.S(res.Explain, xlsx.Wrap)})
	}
	sh.Rows = append(sh.Rows, []xlsx.Cell{})
	for _, t := range totals {
		sh.Rows = append(sh.Rows, []xlsx.Cell{xlsx.S("Összesen", xlsx.ProjectName), xlsx.S("", xlsx.ProjectName), xlsx.S(t.User, xlsx.ProjectName), xlsx.S("", xlsx.ProjectName),
			xlsx.N(float64(t.WorkedMin)/60, xlsx.Number), xlsx.N(float64(t.OvertimeMin)/60, xlsx.Number)})
	}
	return sh
}

func (s *Server) balanceSheet(projectFilter int64) (xlsx.Sheet, error) {
	bal, err := s.st.Balance(s.st.DB, projectFilter)
	if err != nil {
		return xlsx.Sheet{}, err
	}
	sh := xlsx.Sheet{Name: "Anyagmérleg", FreezeRows: 1, Widths: []float64{34, 30, 10, 12, 12, 12, 40}}
	var hr []xlsx.Cell
	for _, h := range []string{"Projekt / helyszín", "Anyag", "Egység", "Rendelt", "Felhasznált", "Maradék", "Állapot"} {
		hr = append(hr, xlsx.S(h, xlsx.Header))
	}
	sh.Rows = append(sh.Rows, hr)
	for _, b := range bal {
		state := "Rendben"
		if len(b.Flags) > 0 {
			state = strings.ReplaceAll(strings.Join(b.Flags, ", "), "_", " ")
		} else if b.Left == 0 {
			state = "Elfogyott"
		}
		left := xlsx.N(b.Left, xlsx.Number)
		if b.Left < 0 {
			left.Style = xlsx.Overtime
		}
		sh.Rows = append(sh.Rows, []xlsx.Cell{xlsx.S(b.Project, xlsx.Default), xlsx.S(b.Material, xlsx.Default), xlsx.S(b.Unit, xlsx.Default),
			xlsx.N(b.Ordered, xlsx.Number), xlsx.N(b.Used, xlsx.Number), left, xlsx.S(state, xlsx.Default)})
	}
	return sh, nil
}

type exportParams struct {
	days    []DayView
	totals  []userTotals
	all     bool
	project int64
	label   string
}

func (s *Server) exportData(r *http.Request) (*exportParams, int, error) {
	q := r.URL.Query()
	uid, ok := s.userFilter(r)
	if !ok {
		return nil, http.StatusBadRequest, fmt.Errorf("Érvénytelen felhasználó")
	}
	var from, to, label string
	if f, t := q.Get("from"), q.Get("to"); f != "" || t != "" {
		if !validDate(f) || !validDate(t) {
			return nil, http.StatusBadRequest, fmt.Errorf("Érvénytelen dátum (from/to)")
		}
		from, to, label = f, t, f+"_"+t
	} else {
		month := q.Get("month")
		if month == "" {
			month = s.today()[:7]
		}
		var ok bool
		from, to, ok = monthRange(month)
		if !ok {
			return nil, http.StatusBadRequest, errBadMonth
		}
		label = month
	}
	days, totals, err := s.rangeDays(from, to, uid)
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	return &exportParams{days: days, totals: totals, all: uid == 0, project: parseInt64(q.Get("project")), label: label}, 0, nil
}

// handleExportCSV exports the real-sheet layout (default), a flat table
// (kind=flat) or the per-day summary (kind=days). UTF-8 with BOM and
// semicolons so Hungarian Excel opens it directly.
func (s *Server) handleExportCSV(w http.ResponseWriter, r *http.Request) {
	p, status, err := s.exportData(r)
	if err != nil {
		writeErr(w, status, err.Error())
		return
	}
	kind := r.URL.Query().Get("kind")
	var rows [][]string
	switch kind {
	case "days":
		sh := daysSheet(p.days, p.totals)
		rows = sheetText(sh)
	case "flat":
		rows = s.flatRows(p)
	default:
		sh, err := s.layoutSheet(p.days, p.all, p.project)
		if err != nil {
			serverErr(w, err)
			return
		}
		rows = sheetText(sh)
	}
	name := map[string]string{"days": "napok", "flat": "bejegyzesek"}[kind]
	if name == "" {
		name = "munkalap"
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.csv"`, name, p.label))
	w.Write([]byte("\xEF\xBB\xBF"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	for _, row := range rows {
		cw.Write(row)
	}
	cw.Flush()
}

func sheetText(sh xlsx.Sheet) [][]string {
	out := make([][]string, 0, len(sh.Rows))
	for _, row := range sh.Rows {
		cells := make([]string, len(row))
		for i, c := range row {
			cells[i] = csvSafe(c.Text())
		}
		out = append(out, cells)
	}
	return out
}

func (s *Server) flatRows(p *exportParams) [][]string {
	rows := [][]string{{"Dátum", "Nap", "Munkatárs", "Nap része", "Projekt", "Leírás", "Anyag", "Eszközlista", "Bejegyzés túlóra (óra)", "Napi túlóra (óra)", "Napi munkaidő (óra)", "Számítás módja"}}
	for _, d := range p.days {
		first := true
		for _, e := range d.Entries {
			if p.project != 0 && e.ProjectID != p.project {
				continue
			}
			dayOT, dayWork, basis := "", "", ""
			if first {
				dayOT, dayWork, basis = hoursPtr(d.Result.OvertimeMin), hoursPtr(d.Result.WorkedMin), basisHU[d.Result.Basis]
				first = false
			}
			rows = append(rows, []string{d.Date, d.Weekday, csvSafe(d.User), e.DayPart, csvSafe(e.Project), csvSafe(e.Description),
				csvSafe(entryMaterials(e)), csvSafe(e.Tools), hoursPtr(e.OvertimeMin), dayOT, dayWork, basis})
		}
	}
	return rows
}

// handleExportXLSX writes a workbook: the real-sheet layout (one Munkalap sheet
// per person when exporting everyone), the per-day summary and the materials
// balance.
func (s *Server) handleExportXLSX(w http.ResponseWriter, r *http.Request) {
	p, status, err := s.exportData(r)
	if err != nil {
		writeErr(w, status, err.Error())
		return
	}
	layouts, err := s.layoutSheets(p.days, p.all, p.project)
	if err != nil {
		serverErr(w, err)
		return
	}
	bal, err := s.balanceSheet(p.project)
	if err != nil {
		serverErr(w, err)
		return
	}
	sheets := append(layouts, daysSheet(p.days, p.totals), bal)
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="munkalap-%s.xlsx"`, p.label))
	if err := xlsx.Write(w, sheets); err != nil {
		fmt.Println("xlsx:", err)
	}
}
