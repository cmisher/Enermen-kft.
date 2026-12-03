package server

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"enermen-munkalap/internal/parser"
	"enermen-munkalap/internal/store"
)

func (s *Server) handleMaterials(w http.ResponseWriter, r *http.Request) {
	ms, err := s.st.ListMaterials()
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ms)
}

func (s *Server) handleBalance(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Balance(s.st.DB, parseInt64(r.URL.Query().Get("project")))
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleListOrders(w http.ResponseWriter, r *http.Request) {
	os, err := s.st.ListOrders(parseInt64(r.URL.Query().Get("project")))
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, os)
}

var orderPrefix = regexp.MustCompile(`(?i)^\s*rendel[ée]s\s*:\s*`)

// handleCreateOrder logs materials ordered for a project. Either project_id and
// an item list ("10db ds18b20, 5m kábel"), or the quick form
// "rendelés: Tiszaparti Apartman: 10db ds18b20, 5m kábel" in text.
func (s *Server) handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProjectID int64  `json:"project_id"`
		Text      string `json:"text"`
		Date      string `json:"date"`
		Supplier  string `json:"supplier"`
		Note      string `json:"note"`
	}
	if !decode(w, r, &in) {
		return
	}
	text := strings.TrimSpace(in.Text)
	pid := in.ProjectID
	if orderPrefix.MatchString(text) || pid == 0 {
		text = orderPrefix.ReplaceAllString(text, "")
		i := strings.Index(text, ":")
		if i < 0 {
			writeErr(w, http.StatusBadRequest, "Formátum: rendelés: Projekt: 10db anyag, 5m kábel")
			return
		}
		site := strings.TrimSpace(text[:i])
		text = text[i+1:]
		m, err := s.st.MatchProject(s.st.DB, site)
		if err != nil {
			serverErr(w, err)
			return
		}
		if m == nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("Ismeretlen projekt: %q, válassz a listából", site))
			return
		}
		pid = m.ProjectID
	}
	if _, err := s.st.ProjectByID(pid); err != nil {
		writeErr(w, http.StatusBadRequest, "Ismeretlen projekt")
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
	items, warns := parser.ParseMaterials(text)
	if len(items) == 0 {
		msg := "Nincs értelmezhető anyag"
		if len(warns) > 0 {
			msg += ": " + strings.Join(warns, "; ")
		}
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	me := userFrom(r)
	err := s.st.Tx(r.Context(), func(tx *storeTx) error {
		for _, it := range items {
			if _, err := store.InsertOrder(tx, pid, store.MaterialUse{Name: it.Name, Qty: it.Qty, Unit: it.Unit},
				date, cleanText(in.Supplier), cleanText(in.Note), me.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		serverErr(w, err)
		return
	}
	bal, _ := s.st.Balance(s.st.DB, pid)
	writeJSON(w, http.StatusCreated, map[string]any{"created": len(items), "warnings": warns, "balance": bal})
}

func (s *Server) handleDeleteOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "Érvénytelen azonosító")
		return
	}
	by, err := s.st.OrderCreator(id)
	if err != nil {
		serverErr(w, err)
		return
	}
	me := userFrom(r)
	if by != me.ID && !me.IsAdmin {
		writeErr(w, http.StatusForbidden, "Csak a saját rendelésedet törölheted")
		return
	}
	if err := s.st.DeleteOrder(id); err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

var _ = errors.New
