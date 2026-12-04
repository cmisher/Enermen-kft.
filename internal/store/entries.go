package store

import (
	"database/sql"
	"errors"
	"sort"
	"strings"

	"enermen-munkalap/internal/parser"
)

type MaterialUse struct {
	Name string  `json:"name"`
	Qty  float64 `json:"qty"`
	Unit string  `json:"unit"`
}

type Entry struct {
	ID          int64         `json:"id"`
	AuthorID    int64         `json:"author_id"`
	Author      string        `json:"author"`
	Date        string        `json:"date"`
	DayPart     string        `json:"day_part"`
	ProjectID   int64         `json:"project_id"`
	Project     string        `json:"project"`
	Description string        `json:"description"`
	OvertimeMin *int          `json:"overtime_min"`
	SiteLine    string        `json:"site_line"`
	RawBlock    string        `json:"raw_block"`
	Materials   []MaterialUse `json:"materials"`
	// MaterialsText is the Anyagok cell as typed (kept verbatim for export);
	// Tools is the free-text ESZKÖZLISTA cell of the row.
	MaterialsText string `json:"materials_text"`
	Tools         string `json:"tools"`
	CreatedAt     int64  `json:"created_at"`
}

// FindOrCreateMaterial resolves a name to one catalog item via its folded key.
func FindOrCreateMaterial(q Querier, name, unit string) (int64, error) {
	name = strings.TrimSpace(name)
	key := parser.Key(name)
	if key == "" {
		return 0, errors.New("az anyag neve kötelező")
	}
	var id int64
	err := q.QueryRow("SELECT id FROM materials WHERE key=?", key).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if unit == "" {
		unit = "db"
	}
	res, err := q.Exec("INSERT INTO materials(key, name, default_unit) VALUES(?,?,?)", key, name, unit)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

type EntryInput struct {
	AuthorID      int64
	Date          string
	DayPart       string
	ProjectID     int64
	Description   string
	OvertimeMin   *int
	SiteLine      string
	RawBlock      string
	Materials     []MaterialUse
	MaterialsText string
	Tools         string
}

func InsertEntry(q Querier, in EntryInput) (int64, error) {
	t := now()
	res, err := q.Exec(`INSERT INTO entries(author_id, date, day_part, project_id, description, overtime_override_min, site_line, raw_block, materials_text, tools, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, in.AuthorID, in.Date, in.DayPart, in.ProjectID, in.Description, in.OvertimeMin, in.SiteLine, in.RawBlock, in.MaterialsText, in.Tools, t, t)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	if err := ReplaceUses(q, id, in.Materials); err != nil {
		return 0, err
	}
	return id, nil
}

func ReplaceUses(q Querier, entryID int64, mats []MaterialUse) error {
	if _, err := q.Exec("DELETE FROM material_uses WHERE entry_id=?", entryID); err != nil {
		return err
	}
	for _, m := range mats {
		mid, err := FindOrCreateMaterial(q, m.Name, m.Unit)
		if err != nil {
			return err
		}
		if _, err := q.Exec("INSERT INTO material_uses(entry_id, material_id, qty, unit) VALUES(?,?,?,?)", entryID, mid, m.Qty, m.Unit); err != nil {
			return err
		}
	}
	return nil
}

func UpdateEntry(q Querier, id int64, in EntryInput) error {
	res, err := q.Exec(`UPDATE entries SET date=?, day_part=?, project_id=?, description=?, overtime_override_min=?, materials_text=?, tools=?, updated_at=? WHERE id=?`,
		in.Date, in.DayPart, in.ProjectID, in.Description, in.OvertimeMin, in.MaterialsText, in.Tools, now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return ReplaceUses(q, id, in.Materials)
}

func (s *Store) DeleteEntry(id int64) error {
	res, err := s.DB.Exec("DELETE FROM entries WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

type EntryFilter struct {
	From, To  string
	AuthorID  int64
	ProjectID int64
	IDs       []int64
}

func (s *Store) ListEntries(f EntryFilter) ([]Entry, error) {
	q := `SELECT e.id, e.author_id, u.display_name, e.date, e.day_part, e.project_id, p.name, e.description,
		e.overtime_override_min, e.site_line, e.raw_block, e.materials_text, e.tools, e.created_at
		FROM entries e JOIN users u ON u.id=e.author_id JOIN projects p ON p.id=e.project_id WHERE 1=1`
	var args []any
	if f.From != "" {
		q += " AND e.date >= ?"
		args = append(args, f.From)
	}
	if f.To != "" {
		q += " AND e.date <= ?"
		args = append(args, f.To)
	}
	if f.AuthorID != 0 {
		q += " AND e.author_id = ?"
		args = append(args, f.AuthorID)
	}
	if f.ProjectID != 0 {
		q += " AND e.project_id = ?"
		args = append(args, f.ProjectID)
	}
	if len(f.IDs) > 0 {
		q += " AND e.id IN (" + placeholders(len(f.IDs)) + ")"
		for _, id := range f.IDs {
			args = append(args, id)
		}
	}
	q += " ORDER BY e.date, u.display_name COLLATE NOCASE, e.id"
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	idx := map[int64]int{}
	for rows.Next() {
		var e Entry
		var ot sql.NullInt64
		if err := rows.Scan(&e.ID, &e.AuthorID, &e.Author, &e.Date, &e.DayPart, &e.ProjectID, &e.Project, &e.Description, &ot, &e.SiteLine, &e.RawBlock, &e.MaterialsText, &e.Tools, &e.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		if ot.Valid {
			v := int(ot.Int64)
			e.OvertimeMin = &v
		}
		e.Materials = []MaterialUse{}
		idx[e.ID] = len(out)
		out = append(out, e)
	}
	rows.Close()
	if len(out) == 0 {
		return out, nil
	}
	ids := make([]any, 0, len(out))
	for _, e := range out {
		ids = append(ids, e.ID)
	}
	mr, err := s.DB.Query(`SELECT u.entry_id, m.name, u.qty, u.unit FROM material_uses u JOIN materials m ON m.id=u.material_id
		WHERE u.entry_id IN (`+placeholders(len(ids))+`) ORDER BY u.id`, ids...)
	if err != nil {
		return nil, err
	}
	defer mr.Close()
	for mr.Next() {
		var eid int64
		var m MaterialUse
		if err := mr.Scan(&eid, &m.Name, &m.Qty, &m.Unit); err != nil {
			return nil, err
		}
		out[idx[eid]].Materials = append(out[idx[eid]].Materials, m)
	}
	return out, mr.Err()
}

func (s *Store) EntryByID(id int64) (*Entry, error) {
	es, err := s.ListEntries(EntryFilter{IDs: []int64{id}})
	if err != nil {
		return nil, err
	}
	if len(es) == 0 {
		return nil, ErrNotFound
	}
	return &es[0], nil
}

// BalanceRow is ordered minus used for one project, material and unit.
type BalanceRow struct {
	ProjectID  int64    `json:"project_id"`
	Project    string   `json:"project"`
	MaterialID int64    `json:"material_id"`
	Material   string   `json:"material"`
	Unit       string   `json:"unit"`
	Ordered    float64  `json:"ordered"`
	Used       float64  `json:"used"`
	Left       float64  `json:"left"`
	Flags      []string `json:"flags"`
}

// Balance derives the order-in / use-out balance. projectID 0 means all projects.
func (s *Store) Balance(q Querier, projectID int64) ([]BalanceRow, error) {
	type key struct {
		p, m int64
		u    string
	}
	rowsByKey := map[key]*BalanceRow{}
	get := func(p int64, pname string, m int64, mname, unit string) *BalanceRow {
		k := key{p, m, unit}
		if r, ok := rowsByKey[k]; ok {
			return r
		}
		r := &BalanceRow{ProjectID: p, Project: pname, MaterialID: m, Material: mname, Unit: unit, Flags: []string{}}
		rowsByKey[k] = r
		return r
	}
	filter := ""
	var args []any
	if projectID != 0 {
		filter = " WHERE project_id = ?"
		args = append(args, projectID)
	}
	or, err := q.Query(`SELECT o.project_id, p.name, o.material_id, m.name, o.unit, SUM(o.qty)
		FROM material_orders o JOIN projects p ON p.id=o.project_id JOIN materials m ON m.id=o.material_id`+
		strings.Replace(filter, "project_id", "o.project_id", 1)+` GROUP BY o.project_id, o.material_id, o.unit`, args...)
	if err != nil {
		return nil, err
	}
	for or.Next() {
		var p, m int64
		var pn, mn, u string
		var qty float64
		if err := or.Scan(&p, &pn, &m, &mn, &u, &qty); err != nil {
			or.Close()
			return nil, err
		}
		get(p, pn, m, mn, u).Ordered += qty
	}
	or.Close()
	ur, err := q.Query(`SELECT e.project_id, p.name, u.material_id, m.name, u.unit, SUM(u.qty)
		FROM material_uses u JOIN entries e ON e.id=u.entry_id JOIN projects p ON p.id=e.project_id JOIN materials m ON m.id=u.material_id`+
		strings.Replace(filter, "project_id", "e.project_id", 1)+` GROUP BY e.project_id, u.material_id, u.unit`, args...)
	if err != nil {
		return nil, err
	}
	for ur.Next() {
		var p, m int64
		var pn, mn, u string
		var qty float64
		if err := ur.Scan(&p, &pn, &m, &mn, &u, &qty); err != nil {
			ur.Close()
			return nil, err
		}
		get(p, pn, m, mn, u).Used += qty
	}
	ur.Close()

	type pm struct{ p, m int64 }
	orderedUnits := map[pm][]string{}
	for k, r := range rowsByKey {
		if r.Ordered > 0 {
			orderedUnits[pm{k.p, k.m}] = append(orderedUnits[pm{k.p, k.m}], k.u)
		}
	}
	out := make([]BalanceRow, 0, len(rowsByKey))
	for k, r := range rowsByKey {
		r.Left = round3(r.Ordered - r.Used)
		r.Ordered, r.Used = round3(r.Ordered), round3(r.Used)
		if r.Left < 0 {
			if r.Ordered == 0 {
				r.Flags = append(r.Flags, "nincs_rendelés")
			} else {
				r.Flags = append(r.Flags, "nincs_fedezet")
			}
		}
		if r.Ordered == 0 && r.Used > 0 && len(orderedUnits[pm{k.p, k.m}]) > 0 {
			r.Flags = append(r.Flags, "mértékegység_eltérés (rendelve: "+strings.Join(orderedUnits[pm{k.p, k.m}], ", ")+")")
		}
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Project != b.Project {
			return strings.ToLower(a.Project) < strings.ToLower(b.Project)
		}
		if a.Material != b.Material {
			return strings.ToLower(a.Material) < strings.ToLower(b.Material)
		}
		return a.Unit < b.Unit
	})
	return out, nil
}

func round3(f float64) float64 {
	return float64(int64(f*1000+sign(f)*0.5)) / 1000
}

func sign(f float64) float64 {
	if f < 0 {
		return -1
	}
	return 1
}

type Order struct {
	ID        int64   `json:"id"`
	ProjectID int64   `json:"project_id"`
	Project   string  `json:"project"`
	Material  string  `json:"material"`
	Qty       float64 `json:"qty"`
	Unit      string  `json:"unit"`
	OrderedOn string  `json:"ordered_on"`
	Supplier  string  `json:"supplier"`
	Note      string  `json:"note"`
	CreatedBy int64   `json:"created_by"`
	Creator   string  `json:"creator"`
}

func InsertOrder(q Querier, projectID int64, m MaterialUse, orderedOn, supplier, note string, by int64) (int64, error) {
	mid, err := FindOrCreateMaterial(q, m.Name, m.Unit)
	if err != nil {
		return 0, err
	}
	res, err := q.Exec(`INSERT INTO material_orders(project_id, material_id, qty, unit, ordered_on, supplier, note, created_by, created_at)
		VALUES(?,?,?,?,?,?,?,?,?)`, projectID, mid, m.Qty, m.Unit, orderedOn, supplier, note, by, now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) ListOrders(projectID int64) ([]Order, error) {
	q := `SELECT o.id, o.project_id, p.name, m.name, o.qty, o.unit, o.ordered_on, o.supplier, o.note, o.created_by, u.display_name
		FROM material_orders o JOIN projects p ON p.id=o.project_id JOIN materials m ON m.id=o.material_id JOIN users u ON u.id=o.created_by`
	var args []any
	if projectID != 0 {
		q += " WHERE o.project_id=?"
		args = append(args, projectID)
	}
	q += " ORDER BY o.ordered_on DESC, o.id DESC"
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Order{}
	for rows.Next() {
		var o Order
		if err := rows.Scan(&o.ID, &o.ProjectID, &o.Project, &o.Material, &o.Qty, &o.Unit, &o.OrderedOn, &o.Supplier, &o.Note, &o.CreatedBy, &o.Creator); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) OrderCreator(id int64) (int64, error) {
	var by int64
	err := s.DB.QueryRow("SELECT created_by FROM material_orders WHERE id=?", id).Scan(&by)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return by, err
}

func (s *Store) DeleteOrder(id int64) error {
	res, err := s.DB.Exec("DELETE FROM material_orders WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListMaterials() ([]string, error) {
	rows, err := s.DB.Query("SELECT name FROM materials ORDER BY name COLLATE NOCASE")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
