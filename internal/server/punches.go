package server

import (
	"errors"
	"net/http"
	"time"

	"enermen-munkalap/internal/overtime"
	"enermen-munkalap/internal/store"
)

type punchView struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	TS    string `json:"ts"`
	Local string `json:"local"`
	Note  string `json:"note"`
	// Status: "paired", "open" (no stop/continue yet), "orphan" or "".
	Status string `json:"status"`
	Issue  string `json:"issue"`
}

type pairView struct {
	Start     string `json:"start"`
	Stop      string `json:"stop"`
	PauseMin  int    `json:"pause_min"`
	WorkedMin int    `json:"worked_min"`
}

func (s *Server) parseLocal(v string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02 15:04", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, v, s.cfg.Location); err == nil {
			return t.Truncate(time.Minute), nil
		}
	}
	return time.Time{}, errors.New("érvénytelen időpont (ÉÉÉÉ-HH-NNTÓÓ:PP)")
}

func (s *Server) handlePunches(w http.ResponseWriter, r *http.Request) {
	u, err := s.targetUser(r)
	if err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	date := r.URL.Query().Get("date")
	if date == "" {
		date = s.today()
	}
	if !validDate(date) {
		writeErr(w, http.StatusBadRequest, "Érvénytelen dátum")
		return
	}
	c, err := s.newDayCtx()
	if err != nil {
		serverErr(w, err)
		return
	}
	a, err := c.analysis(u.ID)
	if err != nil {
		serverErr(w, err)
		return
	}
	rows, err := s.st.UserPunches(u.ID)
	if err != nil {
		serverErr(w, err)
		return
	}
	open := map[int64]bool{}
	for _, id := range a.OpenStarts {
		open[id] = true
	}
	for _, id := range a.OpenPauses {
		open[id] = true
	}
	issues := map[int64]string{}
	orphan := map[int64]bool{}
	for _, is := range a.Issues {
		issues[is.PunchID] = is.Message
		if is.Kind == overtime.IssueOrphanStop || is.Kind == overtime.IssueOrphanContinue {
			orphan[is.PunchID] = true
		}
	}
	loc := s.cfg.Location
	views := []punchView{}
	for _, p := range rows {
		t := time.Unix(p.TS, 0).In(loc)
		if t.Format("2006-01-02") != date {
			continue
		}
		v := punchView{ID: p.ID, Kind: p.Kind, TS: t.Format(time.RFC3339), Local: t.Format("2006-01-02T15:04"), Note: p.Note, Issue: issues[p.ID], Status: "paired"}
		if open[p.ID] {
			v.Status = "open"
		} else if orphan[p.ID] {
			v.Status = "orphan"
		}
		views = append(views, v)
	}
	pairs := []pairView{}
	for _, pr := range a.Pairs {
		if pr.Start.In(loc).Format("2006-01-02") == date {
			pairs = append(pairs, pairView{Start: pr.Start.In(loc).Format("15:04"), Stop: pr.Stop.In(loc).Format("15:04"), PauseMin: pr.PauseMin, WorkedMin: pr.WorkedMin})
		}
	}
	es, err := s.st.ListEntries(store.EntryFilter{From: date, To: date, AuthorID: u.ID})
	if err != nil {
		serverErr(w, err)
		return
	}
	day, err := c.resolve(u, date, es, nil)
	if err != nil {
		serverErr(w, err)
		return
	}
	day.Entries = nil
	writeJSON(w, http.StatusOK, map[string]any{
		"date": date, "enabled": u.PunchesEnabled, "punches": views, "pairs": pairs, "day": day,
		"state": map[string]bool{"open_start": len(a.OpenStarts) > 0, "open_pause": len(a.OpenPauses) > 0},
	})
}

func (s *Server) handleAddPunch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind string `json:"kind"`
		TS   string `json:"ts"`
		Note string `json:"note"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, err := s.targetUser(r)
	if err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	if !u.PunchesEnabled {
		writeErr(w, http.StatusForbidden, "Az időbélyeg gombok nincsenek bekapcsolva")
		return
	}
	if !overtime.ValidKind(in.Kind) {
		writeErr(w, http.StatusBadRequest, "Érvénytelen típus (start, stop, pause, continue)")
		return
	}
	var ts time.Time
	if in.TS == "" {
		ts = time.Now().Truncate(time.Minute)
		// Live presses must make sense; manual additions (with ts) never block.
		c, err := s.newDayCtx()
		if err != nil {
			serverErr(w, err)
			return
		}
		a, err := c.analysis(u.ID)
		if err != nil {
			serverErr(w, err)
			return
		}
		switch overtime.Kind(in.Kind) {
		case overtime.Stop:
			if len(a.OpenStarts) == 0 {
				writeErr(w, http.StatusConflict, "Nincs nyitott indítás, amit befejezhetnél")
				return
			}
		case overtime.Pause:
			if len(a.OpenStarts) == 0 {
				writeErr(w, http.StatusConflict, "Szünetet csak indítás után lehet kezdeni")
				return
			}
			if len(a.OpenPauses) > 0 {
				writeErr(w, http.StatusConflict, "Már van nyitott szünet")
				return
			}
		case overtime.Continue:
			if len(a.OpenPauses) == 0 {
				writeErr(w, http.StatusConflict, "Nincs nyitott szünet")
				return
			}
		}
	} else if ts, err = s.parseLocal(in.TS); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := s.st.InsertPunch(u.ID, ts, in.Kind, cleanText(in.Note))
	if err != nil {
		serverErr(w, err)
		return
	}
	s.handlePunches(w, withQuery(r, "date", ts.In(s.cfg.Location).Format("2006-01-02"), "user_id", itoa(u.ID)))
	_ = id
}

func (s *Server) ownedPunch(w http.ResponseWriter, r *http.Request) (*store.PunchRow, bool) {
	id, ok := idParam(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "Érvénytelen azonosító")
		return nil, false
	}
	p, err := s.st.PunchByID(id)
	if err != nil {
		serverErr(w, err)
		return nil, false
	}
	me := userFrom(r)
	if p.UserID != me.ID && !me.IsAdmin {
		writeErr(w, http.StatusForbidden, "Csak a saját időbélyegeidet módosíthatod")
		return nil, false
	}
	return p, true
}

func (s *Server) handleUpdatePunch(w http.ResponseWriter, r *http.Request) {
	p, ok := s.ownedPunch(w, r)
	if !ok {
		return
	}
	var in struct {
		Kind string `json:"kind"`
		TS   string `json:"ts"`
		Note string `json:"note"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !overtime.ValidKind(in.Kind) {
		writeErr(w, http.StatusBadRequest, "Érvénytelen típus")
		return
	}
	ts, err := s.parseLocal(in.TS)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.st.UpdatePunch(p.ID, ts, in.Kind, cleanText(in.Note)); err != nil {
		serverErr(w, err)
		return
	}
	s.handlePunches(w, withQuery(r, "date", ts.In(s.cfg.Location).Format("2006-01-02"), "user_id", itoa(p.UserID)))
}

func (s *Server) handleDeletePunch(w http.ResponseWriter, r *http.Request) {
	p, ok := s.ownedPunch(w, r)
	if !ok {
		return
	}
	if err := s.st.DeletePunch(p.ID); err != nil {
		serverErr(w, err)
		return
	}
	date := time.Unix(p.TS, 0).In(s.cfg.Location).Format("2006-01-02")
	s.handlePunches(w, withQuery(r, "date", date, "user_id", itoa(p.UserID)))
}
