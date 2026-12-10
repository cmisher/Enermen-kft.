package server

import (
	"net/http"
	"strings"

	"enermen-munkalap/internal/parser"
	"enermen-munkalap/internal/store"
)

func (s *Server) handleWarehouseBalance(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.WarehouseBalance()
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleListWarehouse(w http.ResponseWriter, r *http.Request) {
	ms, err := s.st.ListWarehouseMovements(int(parseInt64(r.URL.Query().Get("limit"))))
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ms)
}

// handleCreateWarehouseMovement records a warehouse in/out.
// Body: { text: "10db ds18b20, 5m kábel", date, note, project_id?, out?: bool }
// When out is true (or project_id is set), quantities are stored as negative and,
// with a project, also create a project order (kiadás projektre).
func (s *Server) handleCreateWarehouseMovement(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text      string  `json:"text"`
		Date      string  `json:"date"`
		Note      string  `json:"note"`
		ProjectID int64   `json:"project_id"`
		Out       bool    `json:"out"`
		Qty       float64 `json:"qty"`
		Unit      string  `json:"unit"`
		Name      string  `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	date := in.Date
	if date == "" {
		date = s.today()
	}
	if !validDate(date) {
		writeErr(w, http.StatusBadRequest, "Érvénytelen dátum")
		return
	}
	out := in.Out || in.ProjectID > 0
	var items []parser.Material
	var warns []string
	text := strings.TrimSpace(in.Text)
	if text != "" {
		items, warns = parser.ParseMaterials(text)
	} else if strings.TrimSpace(in.Name) != "" {
		qty := in.Qty
		if qty == 0 {
			qty = 1
		}
		unit := in.Unit
		if unit == "" {
			unit = "db"
		}
		items = []parser.Material{{Name: strings.TrimSpace(in.Name), Qty: qty, Unit: unit}}
	}
	if len(items) == 0 {
		msg := "Nincs értelmezhető anyag"
		if len(warns) > 0 {
			msg += ": " + strings.Join(warns, "; ")
		}
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if in.ProjectID > 0 {
		if _, err := s.st.ProjectByID(in.ProjectID); err != nil {
			writeErr(w, http.StatusBadRequest, "Ismeretlen projekt")
			return
		}
	}
	me := userFrom(r)
	created := 0
	err := s.st.Tx(r.Context(), func(tx *storeTx) error {
		for _, it := range items {
			qty := it.Qty
			if out {
				qty = -qty
			}
			if _, err := store.InsertWarehouseMovement(tx, store.MaterialUse{Name: it.Name, Qty: qty, Unit: it.Unit},
				date, cleanText(in.Note), in.ProjectID, me.ID); err != nil {
				return err
			}
			created++
		}
		return nil
	})
	if err != nil {
		serverErr(w, err)
		return
	}
	bal, _ := s.st.WarehouseBalance()
	writeJSON(w, http.StatusCreated, map[string]any{"created": created, "warnings": warns, "balance": bal})
}

func (s *Server) handleDeleteWarehouseMovement(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "Érvénytelen azonosító")
		return
	}
	by, err := s.st.WarehouseMovementCreator(id)
	if err != nil {
		serverErr(w, err)
		return
	}
	me := userFrom(r)
	if by != me.ID && !me.IsAdmin {
		writeErr(w, http.StatusForbidden, "Csak a saját mozgásodat törölheted")
		return
	}
	if err := s.st.DeleteWarehouseMovement(id); err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
