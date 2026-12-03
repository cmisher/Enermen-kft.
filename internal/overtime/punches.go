// Package overtime pairs work punches and resolves a person's daily overtime.
package overtime

import (
	"fmt"
	"sort"
	"time"
)

type Kind string

const (
	Start    Kind = "start"
	Stop     Kind = "stop"
	Pause    Kind = "pause"
	Continue Kind = "continue"
)

func ValidKind(k string) bool {
	switch Kind(k) {
	case Start, Stop, Pause, Continue:
		return true
	}
	return false
}

// Punch is one stored timestamp. Timestamps are whole minutes.
type Punch struct {
	ID   int64
	TS   time.Time
	Kind Kind
}

// Issue kinds. Blocking issues leave the day's result unresolved.
const (
	IssueOpenStart      = "open_start"
	IssueOpenPause      = "open_pause"
	IssueOrphanStop     = "orphan_stop"
	IssueOrphanContinue = "orphan_continue"
	IssuePauseOutside   = "pause_outside"
	IssueCrossMidnight  = "cross_midnight"
)

type Issue struct {
	Kind     string    `json:"kind"`
	PunchID  int64     `json:"punch_id"`
	TS       time.Time `json:"ts"`
	Blocking bool      `json:"blocking"`
	Message  string    `json:"message"`
}

// Pair is a matched start-to-stop interval.
type Pair struct {
	StartID, StopID int64
	Start, Stop     time.Time
	PauseMin        int
	WorkedMin       int
}

// PauseInterval is a closed pause-to-continue interval.
type PauseInterval struct {
	PauseID, ContinueID int64
	Start, End          time.Time
	Min                 int
	InPair              bool
}

// Analysis is the pairing result for one user's whole punch history.
type Analysis struct {
	Loc    *time.Location
	Pairs  []Pair
	Pauses []PauseInterval
	Issues []Issue
	// OpenStarts and OpenPauses are the unmatched punches (for UI button state).
	OpenStarts []int64
	OpenPauses []int64
	punchDates map[string]bool
}

func minutes(a, b time.Time) int {
	return int(b.Sub(a) / time.Minute)
}

func (a *Analysis) date(t time.Time) string {
	return t.In(a.Loc).Format("2006-01-02")
}

// Analyze walks punches in time order. A stop closes the most recent unmatched
// start; a continue closes the most recent open pause. Unmatched punches
// produce issues and never contribute a duration.
func Analyze(punches []Punch, loc *time.Location) Analysis {
	ps := append([]Punch(nil), punches...)
	sort.SliceStable(ps, func(i, j int) bool {
		if ps[i].TS.Equal(ps[j].TS) {
			return ps[i].ID < ps[j].ID
		}
		return ps[i].TS.Before(ps[j].TS)
	})
	a := Analysis{Loc: loc, punchDates: map[string]bool{}}
	byID := map[int64]Punch{}
	var starts, pauses []Punch
	for _, p := range ps {
		byID[p.ID] = p
		a.punchDates[a.date(p.TS)] = true
		switch p.Kind {
		case Start:
			starts = append(starts, p)
		case Stop:
			if len(starts) == 0 {
				a.Issues = append(a.Issues, Issue{Kind: IssueOrphanStop, PunchID: p.ID, TS: p.TS, Blocking: true,
					Message: "Befejezés indítás nélkül"})
				continue
			}
			s := starts[len(starts)-1]
			starts = starts[:len(starts)-1]
			a.Pairs = append(a.Pairs, Pair{StartID: s.ID, StopID: p.ID, Start: s.TS, Stop: p.TS})
		case Pause:
			pauses = append(pauses, p)
		case Continue:
			if len(pauses) == 0 {
				a.Issues = append(a.Issues, Issue{Kind: IssueOrphanContinue, PunchID: p.ID, TS: p.TS,
					Message: "Folytatás szünet nélkül"})
				continue
			}
			s := pauses[len(pauses)-1]
			pauses = pauses[:len(pauses)-1]
			a.Pauses = append(a.Pauses, PauseInterval{PauseID: s.ID, ContinueID: p.ID, Start: s.TS, End: p.TS, Min: minutes(s.TS, p.TS)})
		}
	}
	for _, s := range starts {
		a.OpenStarts = append(a.OpenStarts, s.ID)
		a.Issues = append(a.Issues, Issue{Kind: IssueOpenStart, PunchID: s.ID, TS: s.TS, Blocking: true,
			Message: "Indítás befejezés nélkül, nincs számolt időtartam"})
	}
	for _, p := range pauses {
		a.OpenPauses = append(a.OpenPauses, p.ID)
		a.Issues = append(a.Issues, Issue{Kind: IssueOpenPause, PunchID: p.ID, TS: p.TS, Blocking: true,
			Message: "Szünet folytatás nélkül, nincs számolt időtartam"})
	}

	for i := range a.Pairs {
		a.Pairs[i].WorkedMin = minutes(a.Pairs[i].Start, a.Pairs[i].Stop)
	}
	for i := range a.Pauses {
		pi := &a.Pauses[i]
		best := -1
		for j, pr := range a.Pairs {
			if pi.Start.Before(pr.Start) || pi.End.After(pr.Stop) {
				continue
			}
			if best < 0 || pr.Stop.Sub(pr.Start) < a.Pairs[best].Stop.Sub(a.Pairs[best].Start) {
				best = j
			}
		}
		if best < 0 {
			a.Issues = append(a.Issues, Issue{Kind: IssuePauseOutside, PunchID: pi.PauseID, TS: pi.Start,
				Message: "Szünet egy indítás-befejezés páron kívül, nem számít bele"})
			continue
		}
		pi.InPair = true
		a.Pairs[best].PauseMin += pi.Min
		a.Pairs[best].WorkedMin -= pi.Min
	}
	for _, pr := range a.Pairs {
		if a.date(pr.Start) != a.date(pr.Stop) {
			a.Issues = append(a.Issues, Issue{Kind: IssueCrossMidnight, PunchID: pr.StartID, TS: pr.Start,
				Message: fmt.Sprintf("Éjfélt átlépő időszak (%s - %s), ellenőrizd", pr.Start.In(a.Loc).Format("01.02. 15:04"), pr.Stop.In(a.Loc).Format("01.02. 15:04"))})
		}
	}
	sort.SliceStable(a.Pairs, func(i, j int) bool { return a.Pairs[i].Start.Before(a.Pairs[j].Start) })
	sort.SliceStable(a.Pauses, func(i, j int) bool { return a.Pauses[i].Start.Before(a.Pauses[j].Start) })
	sort.SliceStable(a.Issues, func(i, j int) bool { return a.Issues[i].TS.Before(a.Issues[j].TS) })
	return a
}

// DayPunches is the punch-derived view of one local calendar date. A pair
// belongs to the date of its start.
type DayPunches struct {
	HasPunches   bool    `json:"has_punches"`
	WorkedMin    int     `json:"worked_min"`
	RestTakenMin int     `json:"rest_taken_min"`
	Pairs        int     `json:"pairs"`
	Blocking     []Issue `json:"blocking"`
	Warnings     []Issue `json:"warnings"`
}

func (a Analysis) Day(date string) DayPunches {
	d := DayPunches{HasPunches: a.punchDates[date], Blocking: []Issue{}, Warnings: []Issue{}}
	for _, pr := range a.Pairs {
		if a.date(pr.Start) == date {
			d.Pairs++
			d.WorkedMin += pr.WorkedMin
			d.RestTakenMin += pr.PauseMin
		}
	}
	for _, is := range a.Issues {
		if a.date(is.TS) != date {
			continue
		}
		if is.Blocking {
			d.Blocking = append(d.Blocking, is)
		} else {
			d.Warnings = append(d.Warnings, is)
		}
	}
	return d
}
