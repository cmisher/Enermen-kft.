package server

import (
	"net/http"
	"sort"
	"strconv"
	"time"

	"enermen-munkalap/internal/overtime"
	"enermen-munkalap/internal/store"
)

var weekdayHU = [...]string{"vasárnap", "hétfő", "kedd", "szerda", "csütörtök", "péntek", "szombat"}

// DayView is one person's resolved day.
type DayView struct {
	Date       string             `json:"date"`
	Weekday    string             `json:"weekday"`
	UserID     int64              `json:"user_id"`
	User       string             `json:"user"`
	NonWorkday bool               `json:"non_workday"`
	DayName    string             `json:"day_name"`
	Entries    []store.Entry      `json:"entries"`
	EntryOTMin *int               `json:"entry_overtime_min"`
	Override   store.DayOverride  `json:"override"`
	Punches    bool               `json:"punches_enabled"`
	Result     overtime.DayResult `json:"result"`
}

// dayCtx caches per-request data shared by many day resolutions.
type dayCtx struct {
	s        *Server
	holidays map[string]string
	analyses map[int64]*overtime.Analysis
}

func (s *Server) newDayCtx() (*dayCtx, error) {
	h, err := s.st.Holidays()
	if err != nil {
		return nil, err
	}
	return &dayCtx{s: s, holidays: h, analyses: map[int64]*overtime.Analysis{}}, nil
}

func (c *dayCtx) analysis(userID int64) (*overtime.Analysis, error) {
	if a, ok := c.analyses[userID]; ok {
		return a, nil
	}
	rows, err := c.s.st.UserPunches(userID)
	if err != nil {
		return nil, err
	}
	ps := make([]overtime.Punch, 0, len(rows))
	for _, p := range rows {
		ps = append(ps, overtime.Punch{ID: p.ID, TS: time.Unix(p.TS, 0), Kind: overtime.Kind(p.Kind)})
	}
	a := overtime.Analyze(ps, c.s.cfg.Location)
	c.analyses[userID] = &a
	return &a, nil
}

// resolve computes a user's day. entries are that user's saved entries for the
// date; extraOT are overtime overrides of not-yet-saved preview blocks.
func (c *dayCtx) resolve(u *store.User, date string, entries []store.Entry, extraOT []int) (DayView, error) {
	t, _ := time.Parse("2006-01-02", date)
	nw, name := overtime.NonWorkday(date, c.holidays)
	v := DayView{Date: date, Weekday: weekdayHU[t.Weekday()], UserID: u.ID, User: u.DisplayName,
		NonWorkday: nw, DayName: name, Entries: entries, Punches: u.PunchesEnabled}
	if v.Entries == nil {
		v.Entries = []store.Entry{}
	}
	sum, any := 0, false
	for _, e := range entries {
		if e.OvertimeMin != nil {
			sum += *e.OvertimeMin
			any = true
		}
	}
	for _, m := range extraOT {
		sum += m
		any = true
	}
	if any {
		v.EntryOTMin = &sum
	}
	ov, err := c.s.st.GetDayOverride(u.ID, date)
	if err != nil {
		return v, err
	}
	v.Override = ov
	a, err := c.analysis(u.ID)
	if err != nil {
		return v, err
	}
	in := overtime.DayInput{NonWorkday: nw, PunchesEnabled: u.PunchesEnabled, Punches: a.Day(date), ManualHoursMin: ov.HoursMin}
	// A UI day override beats overtime typed in entry text.
	switch {
	case ov.OvertimeMin != nil:
		in.ManualOTMin = ov.OvertimeMin
	case v.EntryOTMin != nil:
		in.ManualOTMin = v.EntryOTMin
	}
	v.Result = overtime.ResolveDay(in)
	return v, nil
}

type userTotals struct {
	UserID      int64  `json:"user_id"`
	User        string `json:"user"`
	OvertimeMin int    `json:"overtime_min"`
	WorkedMin   int    `json:"worked_min"`
	Days        int    `json:"days"`
	Unresolved  int    `json:"unresolved"`
}

func monthRange(month string) (string, string, bool) {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return "", "", false
	}
	return t.Format("2006-01-02"), t.AddDate(0, 1, -1).Format("2006-01-02"), true
}

// monthDays resolves a month for one user (all calendar days) or for every
// user (only days with activity).
func (s *Server) monthDays(month string, userID int64) ([]DayView, []userTotals, error) {
	from, to, ok := monthRange(month)
	if !ok {
		return nil, nil, errBadMonth
	}
	return s.rangeDays(from, to, userID)
}

// rangeDays is monthDays for any inclusive date range.
func (s *Server) rangeDays(from, to string, userID int64) ([]DayView, []userTotals, error) {
	c, err := s.newDayCtx()
	if err != nil {
		return nil, nil, err
	}
	users, err := s.st.ListUsers()
	if err != nil {
		return nil, nil, err
	}
	entries, err := s.st.ListEntries(store.EntryFilter{From: from, To: to, AuthorID: userID})
	if err != nil {
		return nil, nil, err
	}
	type key struct {
		uid  int64
		date string
	}
	byDay := map[key][]store.Entry{}
	for _, e := range entries {
		k := key{e.AuthorID, e.Date}
		byDay[k] = append(byDay[k], e)
	}
	ovs, err := s.st.DayOverrides(userID, from, to)
	if err != nil {
		return nil, nil, err
	}
	var days []DayView
	totals := map[int64]*userTotals{}
	for _, u := range users {
		if userID != 0 && u.ID != userID {
			continue
		}
		u := u
		a, err := c.analysis(u.ID)
		if err != nil {
			return nil, nil, err
		}
		start, _ := time.Parse("2006-01-02", from)
		end, _ := time.Parse("2006-01-02", to)
		for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
			date := d.Format("2006-01-02")
			es := byDay[key{u.ID, date}]
			_, hasOv := ovs[date][u.ID]
			active := len(es) > 0 || hasOv || a.Day(date).HasPunches
			if userID == 0 && !active {
				continue
			}
			v, err := c.resolve(&u, date, es, nil)
			if err != nil {
				return nil, nil, err
			}
			days = append(days, v)
			t := totals[u.ID]
			if t == nil {
				t = &userTotals{UserID: u.ID, User: u.DisplayName}
				totals[u.ID] = t
			}
			if active {
				t.Days++
			}
			if v.Result.OvertimeMin != nil {
				t.OvertimeMin += *v.Result.OvertimeMin
			}
			if v.Result.WorkedMin != nil {
				t.WorkedMin += *v.Result.WorkedMin
			}
			if v.Result.Basis == overtime.BasisUnresolved || v.Result.Basis == overtime.BasisHoursNeeded {
				t.Unresolved++
			}
		}
	}
	sort.SliceStable(days, func(i, j int) bool {
		if days[i].Date != days[j].Date {
			return days[i].Date < days[j].Date
		}
		return days[i].User < days[j].User
	})
	var tl []userTotals
	for _, t := range totals {
		tl = append(tl, *t)
	}
	sort.Slice(tl, func(i, j int) bool { return tl[i].User < tl[j].User })
	if days == nil {
		days = []DayView{}
	}
	if tl == nil {
		tl = []userTotals{}
	}
	return days, tl, nil
}

type monthError struct{}

func (monthError) Error() string { return "Érvénytelen hónap (ÉÉÉÉ-HH)" }

var errBadMonth = monthError{}

func (s *Server) userFilter(r *http.Request) (int64, bool) {
	q := r.URL.Query().Get("user")
	switch q {
	case "", "me":
		return userFrom(r).ID, true
	case "all":
		return 0, true
	}
	id, err := strconv.ParseInt(q, 10, 64)
	return id, err == nil
}

func (s *Server) handleMonth(w http.ResponseWriter, r *http.Request) {
	month := r.URL.Query().Get("month")
	if month == "" {
		month = s.today()[:7]
	}
	uid, ok := s.userFilter(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "Érvénytelen felhasználó")
		return
	}
	days, totals, err := s.monthDays(month, uid)
	if err != nil {
		if err == errBadMonth {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"month": month, "days": days, "totals": totals})
}

func (s *Server) handleDay(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	if date == "" {
		date = s.today()
	}
	if !validDate(date) {
		writeErr(w, http.StatusBadRequest, "Érvénytelen dátum")
		return
	}
	u, err := s.targetUser(r)
	if err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	c, err := s.newDayCtx()
	if err != nil {
		serverErr(w, err)
		return
	}
	es, err := s.st.ListEntries(store.EntryFilter{From: date, To: date, AuthorID: u.ID})
	if err != nil {
		serverErr(w, err)
		return
	}
	v, err := c.resolve(u, date, es, nil)
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleSetDayOverride(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date        string `json:"date"`
		HoursMin    *int   `json:"hours_min"`
		OvertimeMin *int   `json:"overtime_min"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !validDate(in.Date) {
		writeErr(w, http.StatusBadRequest, "Érvénytelen dátum")
		return
	}
	if (in.HoursMin != nil && (*in.HoursMin < 0 || *in.HoursMin > 24*60)) || (in.OvertimeMin != nil && (*in.OvertimeMin < -24*60 || *in.OvertimeMin > 24*60)) {
		writeErr(w, http.StatusBadRequest, "Érvénytelen óraszám")
		return
	}
	u, err := s.targetUser(r)
	if err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	if err := s.st.SetDayOverride(u.ID, in.Date, store.DayOverride{HoursMin: in.HoursMin, OvertimeMin: in.OvertimeMin}); err != nil {
		serverErr(w, err)
		return
	}
	s.handleDay(w, withQuery(r, "date", in.Date, "user_id", strconv.FormatInt(u.ID, 10)))
}

func withQuery(r *http.Request, kv ...string) *http.Request {
	r2 := r.Clone(r.Context())
	u := *r.URL
	q := u.Query()
	for i := 0; i+1 < len(kv); i += 2 {
		q.Set(kv[i], kv[i+1])
	}
	u.RawQuery = q.Encode()
	r2.URL = &u
	return r2
}

func (s *Server) handleHolidays(w http.ResponseWriter, r *http.Request) {
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	if year == 0 {
		year = time.Now().In(s.cfg.Location).Year()
	}
	custom, err := s.st.Holidays()
	if err != nil {
		serverErr(w, err)
		return
	}
	type h struct {
		Date   string `json:"date"`
		Name   string `json:"name"`
		Custom bool   `json:"custom"`
	}
	var out []h
	for d, n := range overtime.HungarianHolidays(year) {
		out = append(out, h{d, n, false})
	}
	for d, n := range custom {
		out = append(out, h{d, n, true})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	if out == nil {
		out = []h{}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddHoliday(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date string `json:"date"`
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !validDate(in.Date) || cleanText(in.Name) == "" {
		writeErr(w, http.StatusBadRequest, "Dátum és név szükséges")
		return
	}
	if err := s.st.AddHoliday(in.Date, cleanText(in.Name)); err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteHoliday(w http.ResponseWriter, r *http.Request) {
	d := r.PathValue("date")
	if !validDate(d) {
		writeErr(w, http.StatusBadRequest, "Érvénytelen dátum")
		return
	}
	if err := s.st.DeleteHoliday(d); err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
