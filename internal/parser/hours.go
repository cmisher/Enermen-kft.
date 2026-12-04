package parser

import (
	"math"
	"regexp"
	"strings"
)

var (
	hoursWeekday = regexp.MustCompile(`(?i)^\s*(hétfő|kedd|szerda|csütörtök|péntek|szombat|vasárnap)\b\.?\s*`)
	hoursPart    = regexp.MustCompile(`(?i)^\s*(\d+(?:[.,]\d+)?)\s*(órá?a?|ó|h|perc|p)?\.?(?:\s|$)`)
	hoursUnit    = regexp.MustCompile(`(?i)^(óra|órá|ó|h)$`)
)

// ParseHoursCell reads a duration cell of the real sheet: "1,5 óra", "2 óra",
// "30 perc", "1 óra 15 perc", "4ó", "szombat 2,5ó", "-4 óra", "--1 óra" and a
// bare "-1,5". A leading minus (one or more dashes) makes the value negative
// (time taken off). A number without a unit counts as hours. notes explain
// every assumption. ok is false when the cell is not a duration.
func ParseHoursCell(s string) (min int, ok bool, notes []string) {
	rest := strings.TrimSpace(s)
	if rest == "" {
		return 0, false, nil
	}
	if m := hoursWeekday.FindStringSubmatch(rest); m != nil {
		notes = append(notes, "napnév az órák előtt ("+strings.ToLower(m[1])+"), figyelmen kívül hagyva")
		rest = rest[len(m[0]):]
	}
	neg := false
	dashes := 0
	for rest != "" && strings.ContainsRune("-–−", []rune(rest)[0]) {
		neg = true
		dashes++
		rest = strings.TrimLeft(rest[len(string([]rune(rest)[0])):], " ")
	}
	if dashes > 1 {
		notes = append(notes, "több mínusz jel, negatív értéknek véve")
	}
	rest = strings.TrimLeft(rest, "+ ")
	total := 0.0
	parts := 0
	for strings.TrimSpace(rest) != "" {
		m := hoursPart.FindStringSubmatch(rest)
		if m == nil {
			return 0, false, nil
		}
		v, err := ParseQty(m[1])
		if err != nil {
			return 0, false, nil
		}
		unit := strings.ToLower(m[2])
		switch {
		case unit == "":
			if parts == 0 {
				notes = append(notes, "mértékegység nélkül, órának véve")
			} else {
				notes = append(notes, "mértékegység nélküli rész, percnek véve")
				total += v
				parts++
				rest = rest[len(m[0]):]
				continue
			}
			total += v * 60
		case hoursUnit.MatchString(unit) || strings.HasPrefix(unit, "ór"):
			total += v * 60
		default:
			total += v
		}
		parts++
		rest = rest[len(m[0]):]
	}
	if parts == 0 {
		return 0, false, nil
	}
	min = int(math.Round(total))
	if neg {
		min = -min
		notes = append(notes, "negatív érték (kivett szabadidő?)")
	}
	return min, true, notes
}
