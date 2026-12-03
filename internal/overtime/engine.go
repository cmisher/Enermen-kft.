package overtime

import "fmt"

const NormMin = 8 * 60

// RequiredRestMin is the required rest for worked minutes W: 5 min per
// completed 2 h block up to 8 h (20 min), 20 min through 9 h, 45 min above
// 9 h (Mt. 103 §, per product rule).
func RequiredRestMin(workedMin int) int {
	if workedMin > 9*60 {
		return 45
	}
	blocks := workedMin / 120
	if blocks > 4 {
		blocks = 4
	}
	return blocks * 5
}

// Basis names how a day's overtime was reached.
const (
	BasisManualOT    = "manual_overtime"
	BasisManualHours = "manual_hours"
	BasisPunches     = "punches"
	BasisUnresolved  = "unresolved"
	BasisHoursNeeded = "hours_needed"
	BasisNoData      = "no_data"
)

// DayInput is everything the engine needs for one person and one date.
type DayInput struct {
	NonWorkday     bool // weekend or public holiday
	ManualOTMin    *int
	ManualHoursMin *int
	PunchesEnabled bool
	Punches        DayPunches
}

// DayResult is a day's overtime with the reasoning shown in the preview.
type DayResult struct {
	Basis           string   `json:"basis"`
	OvertimeMin     *int     `json:"overtime_min"`
	WorkedMin       *int     `json:"worked_min"`
	RequiredRestMin *int     `json:"required_rest_min"`
	RestTakenMin    *int     `json:"rest_taken_min"`
	MissingRestMin  *int     `json:"missing_rest_min"`
	NonWorkday      bool     `json:"non_workday"`
	Flags           []string `json:"flags"`
	Explain         string   `json:"explain"`
}

func ip(v int) *int { return &v }

// FormatHM renders minutes as "1 ó 55 p".
func FormatHM(min int) string {
	if min%60 == 0 {
		return fmt.Sprintf("%d ó", min/60)
	}
	if min < 60 {
		return fmt.Sprintf("%d p", min)
	}
	return fmt.Sprintf("%d ó %d p", min/60, min%60)
}

// ResolveDay applies the resolution order: manual overtime wins; otherwise
// hours (typed, then punch-measured) give overtime; weekends and holidays count
// all hours; unknown hours stay blank and are never invented.
func ResolveDay(in DayInput) DayResult {
	r := DayResult{NonWorkday: in.NonWorkday, Flags: []string{}}
	day := "munkanap"
	if in.NonWorkday {
		day = "hétvége/ünnepnap"
	}

	if in.ManualOTMin != nil {
		r.Basis = BasisManualOT
		r.OvertimeMin = ip(*in.ManualOTMin)
		r.Explain = "Kézi túlóra: " + FormatHM(*in.ManualOTMin) + " (az automatikus számítás kihagyva)"
		return r
	}

	if in.ManualHoursMin != nil {
		h := *in.ManualHoursMin
		r.Basis = BasisManualHours
		r.WorkedMin = ip(h)
		if in.NonWorkday {
			r.OvertimeMin = ip(h)
			r.Explain = fmt.Sprintf("Kézi óraszám %s, %s: minden óra túlóra, pihenő nem adódik hozzá", FormatHM(h), day)
		} else {
			ot := h - NormMin
			if ot < 0 {
				ot = 0
			}
			r.OvertimeMin = ip(ot)
			r.Explain = fmt.Sprintf("Kézi óraszám %s, %s: a 8 órás normán felül %s, pihenő nem adódik hozzá", FormatHM(h), day, FormatHM(ot))
		}
		return r
	}

	if in.PunchesEnabled && in.Punches.HasPunches {
		p := in.Punches
		if p.Pairs > 0 {
			r.WorkedMin = ip(p.WorkedMin)
		}
		for _, is := range p.Warnings {
			r.Flags = append(r.Flags, is.Message)
		}
		if len(p.Blocking) > 0 {
			for _, is := range p.Blocking {
				r.Flags = append(r.Flags, is.Message)
			}
			r.Basis = BasisUnresolved
			r.Explain = "Lezáratlan időbélyegek miatt a túlóra nem számolható; javítsd a hiányzó időbélyeget vagy add meg kézzel"
			return r
		}
		if p.Pairs == 0 {
			r.Basis = BasisNoData
			r.Explain = "Nincs párosított indítás-befejezés"
			return r
		}
		w := p.WorkedMin
		req := RequiredRestMin(w)
		missing := req - p.RestTakenMin
		if missing < 0 {
			missing = 0
		}
		r.Basis = BasisPunches
		r.RequiredRestMin = ip(req)
		r.RestTakenMin = ip(p.RestTakenMin)
		r.MissingRestMin = ip(missing)
		if in.NonWorkday {
			r.OvertimeMin = ip(w)
			r.Explain = fmt.Sprintf("Időbélyegek: dolgozott %s, %s: minden óra túlóra (hiányzó pihenő: %s, már benne van)", FormatHM(w), day, FormatHM(missing))
		} else {
			over := w - NormMin
			if over < 0 {
				over = 0
			}
			r.OvertimeMin = ip(over + missing)
			r.Explain = fmt.Sprintf("Időbélyegek: dolgozott %s, norm feletti %s, szükséges pihenő %s, kivett %s, hiányzó %s: túlóra %s",
				FormatHM(w), FormatHM(over), FormatHM(req), FormatHM(p.RestTakenMin), FormatHM(missing), FormatHM(over+missing))
		}
		return r
	}

	if in.NonWorkday {
		r.Basis = BasisHoursNeeded
		r.Explain = "Hétvége/ünnepnap: minden óra túlóra, de nincs rögzített munkaidő (add meg az órákat)"
	} else {
		r.Basis = BasisNoData
		r.Explain = "Nincs rögzített munkaidő vagy túlóra"
	}
	return r
}
