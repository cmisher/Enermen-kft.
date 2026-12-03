package store

import (
	"database/sql"
	"errors"
	"time"
)

type PunchRow struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	TS     int64  `json:"ts"`
	Kind   string `json:"kind"`
	Note   string `json:"note"`
}

func (s *Store) InsertPunch(userID int64, ts time.Time, kind, note string) (int64, error) {
	res, err := s.DB.Exec("INSERT INTO work_punches(user_id, ts, kind, note, created_at) VALUES(?,?,?,?,?)",
		userID, ts.Truncate(time.Minute).Unix(), kind, note, now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) PunchByID(id int64) (*PunchRow, error) {
	var p PunchRow
	err := s.DB.QueryRow("SELECT id, user_id, ts, kind, note FROM work_punches WHERE id=?", id).Scan(&p.ID, &p.UserID, &p.TS, &p.Kind, &p.Note)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &p, err
}

func (s *Store) UpdatePunch(id int64, ts time.Time, kind, note string) error {
	_, err := s.DB.Exec("UPDATE work_punches SET ts=?, kind=?, note=? WHERE id=?", ts.Truncate(time.Minute).Unix(), kind, note, id)
	return err
}

func (s *Store) DeletePunch(id int64) error {
	_, err := s.DB.Exec("DELETE FROM work_punches WHERE id=?", id)
	return err
}

// UserPunches returns every punch of a user, ordered by time. Pairing needs
// the whole history because a stop may close a start from an earlier day.
func (s *Store) UserPunches(userID int64) ([]PunchRow, error) {
	rows, err := s.DB.Query("SELECT id, user_id, ts, kind, note FROM work_punches WHERE user_id=? ORDER BY ts, id", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PunchRow{}
	for rows.Next() {
		var p PunchRow
		if err := rows.Scan(&p.ID, &p.UserID, &p.TS, &p.Kind, &p.Note); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

type DayOverride struct {
	HoursMin    *int `json:"hours_min"`
	OvertimeMin *int `json:"overtime_min"`
}

func (s *Store) GetDayOverride(userID int64, date string) (DayOverride, error) {
	var h, o sql.NullInt64
	err := s.DB.QueryRow("SELECT hours_min, overtime_min FROM day_overrides WHERE user_id=? AND date=?", userID, date).Scan(&h, &o)
	if errors.Is(err, sql.ErrNoRows) {
		return DayOverride{}, nil
	}
	return toOverride(h, o), err
}

func toOverride(h, o sql.NullInt64) DayOverride {
	var d DayOverride
	if h.Valid {
		v := int(h.Int64)
		d.HoursMin = &v
	}
	if o.Valid {
		v := int(o.Int64)
		d.OvertimeMin = &v
	}
	return d
}

// SetDayOverride stores both values; when both are nil the row is removed.
func (s *Store) SetDayOverride(userID int64, date string, d DayOverride) error {
	if d.HoursMin == nil && d.OvertimeMin == nil {
		_, err := s.DB.Exec("DELETE FROM day_overrides WHERE user_id=? AND date=?", userID, date)
		return err
	}
	_, err := s.DB.Exec(`INSERT INTO day_overrides(user_id, date, hours_min, overtime_min) VALUES(?,?,?,?)
		ON CONFLICT(user_id, date) DO UPDATE SET hours_min=excluded.hours_min, overtime_min=excluded.overtime_min`,
		userID, date, d.HoursMin, d.OvertimeMin)
	return err
}

// DayOverrides lists overrides in a date range for one user (0 = all users).
func (s *Store) DayOverrides(userID int64, from, to string) (map[string]map[int64]DayOverride, error) {
	q := "SELECT user_id, date, hours_min, overtime_min FROM day_overrides WHERE date>=? AND date<=?"
	args := []any{from, to}
	if userID != 0 {
		q += " AND user_id=?"
		args = append(args, userID)
	}
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[int64]DayOverride{}
	for rows.Next() {
		var uid int64
		var date string
		var h, o sql.NullInt64
		if err := rows.Scan(&uid, &date, &h, &o); err != nil {
			return nil, err
		}
		if out[date] == nil {
			out[date] = map[int64]DayOverride{}
		}
		out[date][uid] = toOverride(h, o)
	}
	return out, rows.Err()
}

func (s *Store) Holidays() (map[string]string, error) {
	rows, err := s.DB.Query("SELECT date, name FROM holidays")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var d, n string
		if err := rows.Scan(&d, &n); err != nil {
			return nil, err
		}
		out[d] = n
	}
	return out, rows.Err()
}

func (s *Store) AddHoliday(date, name string) error {
	_, err := s.DB.Exec("INSERT INTO holidays(date, name) VALUES(?,?) ON CONFLICT(date) DO UPDATE SET name=excluded.name", date, name)
	return err
}

func (s *Store) DeleteHoliday(date string) error {
	_, err := s.DB.Exec("DELETE FROM holidays WHERE date=?", date)
	return err
}
