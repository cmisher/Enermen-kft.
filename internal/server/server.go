// Package server is the HTTP/JSON API and static web app.
package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"enermen-munkalap/internal/store"
)

type Config struct {
	Location     *time.Location
	SecureCookie bool
	Static       fs.FS

	// Google Sheets push (optional). Credentials stay on disk; only the path is configured.
	GoogleCredentialsFile string
	GoogleSheetID         string
	GoogleSheetGID        int64 // spreadsheet tab gid; 0 → 1515227055
	// SheetSync, when set, replaces the live Google client (tests).
	SheetSync interface {
		ReplaceValues(ctx context.Context, rows [][]string) error
	}
}

type Server struct {
	st   *store.Store
	cfg  Config
	mux  *http.ServeMux
	thr  sync.Mutex
	fail map[string]*failState

	sheetMu   sync.Mutex
	sheetSync interface {
		ReplaceValues(ctx context.Context, rows [][]string) error
	}
}

type failState struct {
	n     int
	until time.Time
}

type ctxKey struct{}

func New(st *store.Store, cfg Config) *Server {
	if cfg.Location == nil {
		cfg.Location = time.UTC
	}
	s := &Server{st: st, cfg: cfg, mux: http.NewServeMux(), fail: map[string]*failState{}}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.secure(s.mux)
}

func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'")
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if o := r.Header.Get("Origin"); o != "" {
				u, err := url.Parse(o)
				if err != nil || u.Host != r.Host {
					writeErr(w, http.StatusForbidden, "Érvénytelen eredet (Origin)")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("POST /api/login", s.handleLogin)
	m.HandleFunc("POST /api/logout", s.handleLogout)
	m.HandleFunc("GET /api/me", s.auth(s.handleMe))
	m.HandleFunc("PUT /api/me", s.auth(s.handleUpdateMe))
	m.HandleFunc("POST /api/me/password", s.auth(s.handleChangePassword))

	m.HandleFunc("GET /api/users", s.auth(s.handleListUsers))
	m.HandleFunc("POST /api/users", s.admin(s.handleCreateUser))
	m.HandleFunc("PUT /api/users/{id}", s.admin(s.handleUpdateUser))

	m.HandleFunc("GET /api/projects", s.auth(s.handleListProjects))
	m.HandleFunc("POST /api/projects", s.auth(s.handleCreateProject))
	m.HandleFunc("PUT /api/projects/{id}", s.auth(s.handleUpdateProject))

	m.HandleFunc("POST /api/import", s.auth(s.handleImport))
	m.HandleFunc("POST /api/entries/preview", s.auth(s.handlePreview))
	m.HandleFunc("POST /api/entries", s.auth(s.handleSaveEntries))
	m.HandleFunc("GET /api/entries", s.auth(s.handleListEntries))
	m.HandleFunc("PUT /api/entries/{id}", s.auth(s.handleUpdateEntry))
	m.HandleFunc("DELETE /api/entries/{id}", s.auth(s.handleDeleteEntry))

	m.HandleFunc("GET /api/month", s.auth(s.handleMonth))
	m.HandleFunc("GET /api/day", s.auth(s.handleDay))
	m.HandleFunc("PUT /api/day-overrides", s.auth(s.handleSetDayOverride))
	m.HandleFunc("GET /api/holidays", s.auth(s.handleHolidays))
	m.HandleFunc("POST /api/holidays", s.admin(s.handleAddHoliday))
	m.HandleFunc("DELETE /api/holidays/{date}", s.admin(s.handleDeleteHoliday))

	m.HandleFunc("GET /api/materials", s.auth(s.handleMaterials))
	m.HandleFunc("GET /api/balance", s.auth(s.handleBalance))
	m.HandleFunc("GET /api/orders", s.auth(s.handleListOrders))
	m.HandleFunc("POST /api/orders", s.auth(s.handleCreateOrder))
	m.HandleFunc("DELETE /api/orders/{id}", s.auth(s.handleDeleteOrder))

	m.HandleFunc("GET /api/warehouse", s.auth(s.handleWarehouseBalance))
	m.HandleFunc("GET /api/warehouse/movements", s.auth(s.handleListWarehouse))
	m.HandleFunc("POST /api/warehouse", s.auth(s.handleCreateWarehouseMovement))
	m.HandleFunc("DELETE /api/warehouse/{id}", s.auth(s.handleDeleteWarehouseMovement))

	m.HandleFunc("GET /api/punches", s.auth(s.handlePunches))
	m.HandleFunc("POST /api/punches", s.auth(s.handleAddPunch))
	m.HandleFunc("PUT /api/punches/{id}", s.auth(s.handleUpdatePunch))
	m.HandleFunc("DELETE /api/punches/{id}", s.auth(s.handleDeletePunch))

	m.HandleFunc("GET /api/export.csv", s.auth(s.handleExportCSV))
	m.HandleFunc("GET /api/export.xlsx", s.auth(s.handleExportXLSX))

	m.HandleFunc("GET /api/sheets/status", s.auth(s.handleSheetsStatus))
	m.HandleFunc("POST /api/sheets/push", s.auth(s.handleSheetsPush))

	if s.cfg.Static != nil {
		m.Handle("GET /", http.FileServer(http.FS(s.cfg.Static)))
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	return decodeNoLimit(w, r, v)
}

// decodeNoLimit decodes JSON from a body the caller has already size-limited.
func decodeNoLimit(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "Érvénytelen kérés: "+err.Error())
		return false
	}
	return true
}

func serverErr(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "Nem található")
		return
	}
	writeErr(w, http.StatusInternalServerError, "Szerverhiba: "+err.Error())
}

func idParam(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func userFrom(r *http.Request) *store.User {
	u, _ := r.Context().Value(ctxKey{}).(*store.User)
	return u
}

const cookieName = "mk_session"

func (s *Server) auth(next func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "Bejelentkezés szükséges")
			return
		}
		u, err := s.st.UserBySession(c.Value)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "Bejelentkezés szükséges")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	}
}

func (s *Server) admin(next func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return s.auth(func(w http.ResponseWriter, r *http.Request) {
		if !userFrom(r).IsAdmin {
			writeErr(w, http.StatusForbidden, "Csak adminisztrátornak")
			return
		}
		next(w, r)
	})
}

// targetUser returns the user a request acts on: the caller, or (admin only)
// the user named by user_id.
func (s *Server) targetUser(r *http.Request) (*store.User, error) {
	me := userFrom(r)
	q := r.URL.Query().Get("user_id")
	if q == "" || q == strconv.FormatInt(me.ID, 10) {
		return me, nil
	}
	if !me.IsAdmin {
		return nil, errors.New("Más felhasználó adatai csak adminnak módosíthatók")
	}
	id, err := strconv.ParseInt(q, 10, 64)
	if err != nil {
		return nil, errors.New("Érvénytelen user_id")
	}
	return s.st.UserByID(id)
}

func validDate(d string) bool {
	_, err := time.Parse("2006-01-02", d)
	return err == nil
}

func (s *Server) today() string {
	return time.Now().In(s.cfg.Location).Format("2006-01-02")
}

func cleanText(v string) string {
	return strings.TrimSpace(v)
}

// storeTx is the transaction type handed to store.Tx callbacks.
type storeTx = sql.Tx
