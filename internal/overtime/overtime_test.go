package overtime

import (
	"testing"
	"time"
)

var loc = time.UTC

func at(date string, hm string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", date+" "+hm, loc)
	if err != nil {
		panic(err)
	}
	return t
}

type ev struct {
	k  Kind
	hm string
}

func punches(date string, evs ...ev) []Punch {
	var ps []Punch
	for i, e := range evs {
		ps = append(ps, Punch{ID: int64(i + 1), Kind: e.k, TS: at(date, e.hm)})
	}
	return ps
}

const wed = "2026-12-02" // workday
const sat = "2026-12-05"

func resolvePunched(date string, evs ...ev) DayResult {
	a := Analyze(punches(date, evs...), loc)
	nw, _ := NonWorkday(date, nil)
	return ResolveDay(DayInput{NonWorkday: nw, PunchesEnabled: true, Punches: a.Day(date)})
}

func want(t *testing.T, name string, r DayResult, ot int) {
	t.Helper()
	if r.OvertimeMin == nil {
		t.Errorf("%s: overtime nil (%s; %v)", name, r.Basis, r.Flags)
		return
	}
	if *r.OvertimeMin != ot {
		t.Errorf("%s: overtime = %d, want %d (%s)", name, *r.OvertimeMin, ot, r.Explain)
	}
}

func TestRequiredRest(t *testing.T) {
	cases := map[int]int{
		0: 0, 119: 0, 120: 5, 239: 5, 240: 10, 360: 15, 479: 15, 480: 20,
		510: 20, 540: 20, 541: 45, 570: 45,
	}
	for w, r := range cases {
		if got := RequiredRestMin(w); got != r {
			t.Errorf("W=%d: got %d want %d", w, got, r)
		}
	}
}

func TestWorkdayRestRules(t *testing.T) {
	// W 8h, 20 min pause: need 20, taken 20 -> 0.
	want(t, "8h+20min pause", resolvePunched(wed, ev{Start, "07:00"}, ev{Pause, "11:00"}, ev{Continue, "11:20"}, ev{Stop, "15:20"}), 0)
	// W 8h no pause -> 20 min.
	want(t, "8h no pause", resolvePunched(wed, ev{Start, "07:00"}, ev{Stop, "15:00"}), 20)
	// W 8h with 10 min pause -> 10.
	want(t, "8h 10min pause", resolvePunched(wed, ev{Start, "07:00"}, ev{Pause, "11:00"}, ev{Continue, "11:10"}, ev{Stop, "15:10"}), 10)
	// W 5h no pause: R 10, overtime 10 though under 8 h.
	want(t, "5h no pause", resolvePunched(wed, ev{Start, "07:00"}, ev{Stop, "12:00"}), 10)
	// W 3h59: R 5.
	r := resolvePunched(wed, ev{Start, "07:00"}, ev{Stop, "10:59"})
	want(t, "3h59", r, 5)
	if *r.RequiredRestMin != 5 {
		t.Errorf("3h59 required %d", *r.RequiredRestMin)
	}
	// W 8h30: R 20 (tier stays).
	r = resolvePunched(wed, ev{Start, "07:00"}, ev{Stop, "15:30"})
	if *r.RequiredRestMin != 20 {
		t.Errorf("8h30 required %d", *r.RequiredRestMin)
	}
	want(t, "8h30 no pause", r, 30+20)
	// W exactly 9h needs R 20.
	r = resolvePunched(wed, ev{Start, "07:00"}, ev{Stop, "16:00"})
	if *r.RequiredRestMin != 20 {
		t.Errorf("9h required %d", *r.RequiredRestMin)
	}
	// W 9h30 with a 45 min pause: 1h30, no missing rest.
	want(t, "9h30 45pause", resolvePunched(wed, ev{Start, "06:00"}, ev{Pause, "10:00"}, ev{Continue, "10:45"}, ev{Stop, "16:15"}), 90)
	// W 9h30 with a 20 min pause: 1h30 + 25.
	want(t, "9h30 20pause", resolvePunched(wed, ev{Start, "06:00"}, ev{Pause, "10:00"}, ev{Continue, "10:20"}, ev{Stop, "15:50"}), 115)
}

func TestWeekendAllOvertime(t *testing.T) {
	r := resolvePunched(sat, ev{Start, "08:00"}, ev{Stop, "14:00"})
	want(t, "weekend 6h", r, 360)
	r = ResolveDay(DayInput{NonWorkday: true})
	if r.Basis != BasisHoursNeeded || r.OvertimeMin != nil {
		t.Errorf("weekend without hours: %+v", r)
	}
}

func TestManualTrusted(t *testing.T) {
	m := 4 * 60
	r := ResolveDay(DayInput{ManualOTMin: &m, PunchesEnabled: true, Punches: Analyze(punches(wed, ev{Start, "07:00"}, ev{Stop, "17:00"}), loc).Day(wed)})
	want(t, "manual OT wins", r, 240)
	h := 9 * 60
	r = ResolveDay(DayInput{ManualHoursMin: &h})
	want(t, "typed 9h workday", r, 60)
	r = ResolveDay(DayInput{ManualHoursMin: &h, NonWorkday: true})
	want(t, "typed 9h weekend", r, 540)
	zero := 0
	r = ResolveDay(DayInput{ManualOTMin: &zero})
	want(t, "manual zero", r, 0)
}

func TestPunchesDisabledIgnoresPunches(t *testing.T) {
	a := Analyze(punches(wed, ev{Start, "07:00"}, ev{Stop, "17:00"}), loc)
	r := ResolveDay(DayInput{PunchesEnabled: false, Punches: a.Day(wed)})
	if r.Basis != BasisNoData || r.OvertimeMin != nil {
		t.Errorf("%+v", r)
	}
}

func TestPairing(t *testing.T) {
	// start, start, stop: stop pairs with last start, first start open.
	a := Analyze(punches(wed, ev{Start, "07:00"}, ev{Start, "08:00"}, ev{Stop, "12:00"}), loc)
	if len(a.Pairs) != 1 || a.Pairs[0].WorkedMin != 240 || len(a.OpenStarts) != 1 {
		t.Fatalf("%+v", a)
	}
	r := ResolveDay(DayInput{PunchesEnabled: true, Punches: a.Day(wed)})
	if r.Basis != BasisUnresolved || r.OvertimeMin != nil {
		t.Errorf("open start must be unresolved: %+v", r)
	}
	// two pairs
	a = Analyze(punches(wed, ev{Start, "07:00"}, ev{Stop, "11:00"}, ev{Start, "12:00"}, ev{Stop, "16:00"}), loc)
	if len(a.Pairs) != 2 || a.Day(wed).WorkedMin != 480 {
		t.Errorf("%+v", a.Day(wed))
	}
	// orphan stop
	a = Analyze(punches(wed, ev{Stop, "11:00"}), loc)
	if len(a.Issues) != 1 || a.Issues[0].Kind != IssueOrphanStop {
		t.Errorf("%+v", a.Issues)
	}
	// open start only: no duration
	a = Analyze(punches(wed, ev{Start, "07:00"}), loc)
	if len(a.Pairs) != 0 || a.Day(wed).WorkedMin != 0 {
		t.Errorf("%+v", a)
	}
}

func TestPauses(t *testing.T) {
	// open pause leaves day unresolved, nothing deducted
	a := Analyze(punches(wed, ev{Start, "07:00"}, ev{Pause, "10:00"}, ev{Stop, "15:00"}), loc)
	d := a.Day(wed)
	if len(d.Blocking) != 1 || d.Blocking[0].Kind != IssueOpenPause || d.RestTakenMin != 0 {
		t.Errorf("%+v", d)
	}
	r := ResolveDay(DayInput{PunchesEnabled: true, Punches: d})
	if r.OvertimeMin != nil || r.Basis != BasisUnresolved {
		t.Errorf("%+v", r)
	}
	// orphan continue is a warning only
	a = Analyze(punches(wed, ev{Start, "07:00"}, ev{Continue, "08:00"}, ev{Stop, "15:00"}), loc)
	d = a.Day(wed)
	if len(d.Blocking) != 0 || len(d.Warnings) != 1 {
		t.Errorf("%+v", d)
	}
	// pause outside any pair is flagged and not deducted
	a = Analyze(punches(wed, ev{Pause, "06:00"}, ev{Continue, "06:30"}, ev{Start, "07:00"}, ev{Stop, "15:00"}), loc)
	d = a.Day(wed)
	if d.RestTakenMin != 0 || len(d.Warnings) != 1 || d.Warnings[0].Kind != IssuePauseOutside {
		t.Errorf("%+v", d)
	}
	// two pauses sum
	a = Analyze(punches(wed, ev{Start, "07:00"}, ev{Pause, "09:00"}, ev{Continue, "09:10"}, ev{Pause, "12:00"}, ev{Continue, "12:10"}, ev{Stop, "15:20"}), loc)
	d = a.Day(wed)
	if d.RestTakenMin != 20 || d.WorkedMin != 480 {
		t.Errorf("%+v", d)
	}
}

func TestMidnightPairIsFlaggedAndDatedByStart(t *testing.T) {
	ps := []Punch{{ID: 1, Kind: Start, TS: at(wed, "22:00")}, {ID: 2, Kind: Stop, TS: at("2026-12-03", "02:00")}}
	a := Analyze(ps, loc)
	d := a.Day(wed)
	if d.WorkedMin != 240 || len(d.Warnings) != 1 || d.Warnings[0].Kind != IssueCrossMidnight {
		t.Errorf("%+v", d)
	}
	if a.Day("2026-12-03").WorkedMin != 0 {
		t.Error("pair must be dated by its start")
	}
}

func TestHolidays(t *testing.T) {
	for _, d := range []string{"2026-04-03", "2026-04-06", "2026-05-25", "2026-08-20", "2026-10-23", "2026-12-25"} {
		if nw, _ := NonWorkday(d, nil); !nw {
			t.Errorf("%s should be a holiday", d)
		}
	}
	if nw, _ := NonWorkday("2026-12-02", nil); nw {
		t.Error("2026-12-02 is a workday (Wednesday)")
	}
	if nw, _ := NonWorkday("2026-12-24", map[string]string{"2026-12-24": "Szenteste"}); !nw {
		t.Error("custom holiday")
	}
}
