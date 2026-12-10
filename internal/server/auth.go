package server

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"enermen-munkalap/internal/store"
)

func (s *Server) throttleKey(r *http.Request, username string) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return host + "|" + strings.ToLower(strings.TrimSpace(username))
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	key := s.throttleKey(r, in.Username)
	s.thr.Lock()
	f := s.fail[key]
	if f != nil && time.Now().Before(f.until) {
		s.thr.Unlock()
		writeErr(w, http.StatusTooManyRequests, "Túl sok sikertelen próbálkozás, próbáld újra egy perc múlva")
		return
	}
	s.thr.Unlock()

	u, err := s.st.Authenticate(in.Username, in.Password)
	if err != nil {
		s.thr.Lock()
		if s.fail[key] == nil {
			s.fail[key] = &failState{}
		}
		s.fail[key].n++
		if s.fail[key].n >= 5 {
			s.fail[key].until = time.Now().Add(time.Minute)
			s.fail[key].n = 0
		}
		s.thr.Unlock()
		writeErr(w, http.StatusUnauthorized, "Hibás felhasználónév vagy jelszó")
		return
	}
	s.thr.Lock()
	delete(s.fail, key)
	s.thr.Unlock()

	tok, err := s.st.CreateSession(u.ID)
	if err != nil {
		serverErr(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: tok, Path: "/", HttpOnly: true, Secure: s.cfg.SecureCookie,
		SameSite: http.SameSiteLaxMode, MaxAge: int(store.SessionTTL / time.Second),
	})
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		s.st.DeleteSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", HttpOnly: true, MaxAge: -1, SameSite: http.SameSiteLaxMode})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, userFrom(r))
}

func (s *Server) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DisplayName    *string `json:"display_name"`
		PunchesEnabled *bool   `json:"punches_enabled"`
	}
	if !decode(w, r, &in) {
		return
	}
	me := userFrom(r)
	if err := s.st.UpdateUser(me.ID, in.DisplayName, in.PunchesEnabled, nil, nil); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	u, _ := s.st.UserByID(me.ID)
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !decode(w, r, &in) {
		return
	}
	me := userFrom(r)
	if _, err := s.st.Authenticate(me.Username, in.Current); err != nil {
		writeErr(w, http.StatusForbidden, "A jelenlegi jelszó hibás")
		return
	}
	if err := s.st.SetPassword(me.Username, in.New); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	tok, err := s.st.CreateSession(me.ID)
	if err != nil {
		serverErr(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", HttpOnly: true, Secure: s.cfg.SecureCookie,
		SameSite: http.SameSiteLaxMode, MaxAge: int(store.SessionTTL / time.Second)})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	us, err := s.st.ListUsers()
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, us)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
		IsAdmin     bool   `json:"is_admin"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, err := s.st.CreateUser(in.Username, in.DisplayName, in.Password, in.IsAdmin)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "Érvénytelen azonosító")
		return
	}
	var in struct {
		DisplayName    *string `json:"display_name"`
		PunchesEnabled *bool   `json:"punches_enabled"`
		IsAdmin        *bool   `json:"is_admin"`
		Active         *bool   `json:"active"`
		Password       *string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	me := userFrom(r)
	if id == me.ID && ((in.Active != nil && !*in.Active) || (in.IsAdmin != nil && !*in.IsAdmin)) {
		writeErr(w, http.StatusBadRequest, "Saját magadat nem tilthatod le / vehetsz el admin jogot")
		return
	}
	u, err := s.st.UserByID(id)
	if err != nil {
		serverErr(w, err)
		return
	}
	if in.Password != nil {
		if err := s.st.SetPassword(u.Username, *in.Password); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := s.st.UpdateUser(id, in.DisplayName, in.PunchesEnabled, in.IsAdmin, in.Active); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	u, _ = s.st.UserByID(id)
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	ps, err := s.st.ListProjects()
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ps)
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name    string `json:"name"`
		Client  string `json:"client"`
		Address string `json:"address"`
		Status  string `json:"status"`
	}
	if !decode(w, r, &in) {
		return
	}
	p, err := store.CreateProject(s.st.DB, in.Name, in.Client, in.Address, in.Status)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleUpdateProject(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "Érvénytelen azonosító")
		return
	}
	var in struct {
		Name          string   `json:"name"`
		Client        string   `json:"client"`
		Address       string   `json:"address"`
		Status        string   `json:"status"`
		MaterialsNote *string  `json:"materials_note"`
		Tools         *string  `json:"tools"`
		Aliases       []string `json:"aliases"`
	}
	if !decode(w, r, &in) {
		return
	}
	cur, err := s.st.ProjectByID(id)
	if err != nil {
		serverErr(w, err)
		return
	}
	mn, tl := cur.MaterialsNote, cur.Tools
	if in.MaterialsNote != nil {
		mn = *in.MaterialsNote
	}
	if in.Tools != nil {
		tl = *in.Tools
	}
	if err := s.st.UpdateProject(id, in.Name, in.Client, in.Address, in.Status, mn, tl, in.Aliases); err != nil {
		if err == store.ErrNotFound {
			serverErr(w, err)
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	p, _ := s.st.ProjectByID(id)
	writeJSON(w, http.StatusOK, p)
}

func parseInt64(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}
