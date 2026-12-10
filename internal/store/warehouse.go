package store

import (
	"database/sql"
	"errors"
	"strings"
)

// WarehouseRow is the current stock for one material and unit in the company warehouse.
type WarehouseRow struct {
	MaterialID int64   `json:"material_id"`
	Material   string  `json:"material"`
	Unit       string  `json:"unit"`
	Qty        float64 `json:"qty"`
}

// WarehouseMovement is one in/out line against the warehouse.
type WarehouseMovement struct {
	ID         int64   `json:"id"`
	MaterialID int64   `json:"material_id"`
	Material   string  `json:"material"`
	Qty        float64 `json:"qty"`
	Unit       string  `json:"unit"`
	MovedOn    string  `json:"moved_on"`
	Note       string  `json:"note"`
	ProjectID  int64   `json:"project_id,omitempty"`
	Project    string  `json:"project,omitempty"`
	CreatedBy  int64   `json:"created_by"`
	Creator    string  `json:"creator"`
}

// WarehouseBalance returns current stock (sum of movements) per material+unit.
// Zero and negative rows are kept so shortages stay visible.
func (s *Store) WarehouseBalance() ([]WarehouseRow, error) {
	rows, err := s.DB.Query(`SELECT m.id, m.name, w.unit, SUM(w.qty)
		FROM warehouse_movements w JOIN materials m ON m.id=w.material_id
		GROUP BY w.material_id, w.unit
		ORDER BY m.name COLLATE NOCASE, w.unit`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WarehouseRow{}
	for rows.Next() {
		var r WarehouseRow
		if err := rows.Scan(&r.MaterialID, &r.Material, &r.Unit, &r.Qty); err != nil {
			return nil, err
		}
		r.Qty = round3(r.Qty)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListWarehouseMovements returns recent movements, newest first. limit 0 means 200.
func (s *Store) ListWarehouseMovements(limit int) ([]WarehouseMovement, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.DB.Query(`SELECT w.id, w.material_id, m.name, w.qty, w.unit, w.moved_on, w.note,
		IFNULL(w.project_id, 0), IFNULL(p.name, ''), w.created_by, u.display_name
		FROM warehouse_movements w
		JOIN materials m ON m.id=w.material_id
		JOIN users u ON u.id=w.created_by
		LEFT JOIN projects p ON p.id=w.project_id
		ORDER BY w.moved_on DESC, w.id DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WarehouseMovement{}
	for rows.Next() {
		var mv WarehouseMovement
		if err := rows.Scan(&mv.ID, &mv.MaterialID, &mv.Material, &mv.Qty, &mv.Unit, &mv.MovedOn, &mv.Note,
			&mv.ProjectID, &mv.Project, &mv.CreatedBy, &mv.Creator); err != nil {
			return nil, err
		}
		out = append(out, mv)
	}
	return out, rows.Err()
}

// InsertWarehouseMovement records a stock change. qty may be negative (kiadás).
// When projectID > 0 and qty < 0, a matching material_order is also created for that project
// so the project balance receives the stock.
func InsertWarehouseMovement(q Querier, m MaterialUse, movedOn, note string, projectID, by int64) (int64, error) {
	if m.Qty == 0 {
		return 0, errors.New("a mennyiség nem lehet 0")
	}
	unit := strings.TrimSpace(m.Unit)
	if unit == "" {
		unit = "db"
	}
	mid, err := FindOrCreateMaterial(q, m.Name, unit)
	if err != nil {
		return 0, err
	}
	var projArg any
	if projectID > 0 {
		projArg = projectID
	}
	res, err := q.Exec(`INSERT INTO warehouse_movements(material_id, qty, unit, moved_on, note, project_id, created_by, created_at)
		VALUES(?,?,?,?,?,?,?,?)`, mid, m.Qty, unit, movedOn, strings.TrimSpace(note), projArg, by, now())
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	if projectID > 0 && m.Qty < 0 {
		// Issuing to a project counts as ordered stock on that project.
		if _, err := InsertOrder(q, projectID, MaterialUse{Name: m.Name, Qty: -m.Qty, Unit: unit}, movedOn, "", note, by); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// DeleteWarehouseMovement removes a movement. Linked project orders created by an
// issue-to-project are not auto-deleted (they stay as project stock history).
func (s *Store) DeleteWarehouseMovement(id int64) error {
	res, err := s.DB.Exec("DELETE FROM warehouse_movements WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// WarehouseMovementCreator returns who created the movement.
func (s *Store) WarehouseMovementCreator(id int64) (int64, error) {
	var by int64
	err := s.DB.QueryRow("SELECT created_by FROM warehouse_movements WHERE id=?", id).Scan(&by)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return by, err
}
