package overtime

import "time"

// easter returns Easter Sunday (Gregorian, anonymous algorithm).
func easter(year int) time.Time {
	a := year % 19
	b := year / 100
	c := year % 100
	d := b / 4
	e := b % 4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i := c / 4
	k := c % 4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := (h+l-7*m+114)%31 + 1
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

// HungarianHolidays returns the statutory fixed and Easter-based public
// holidays of a year, keyed by YYYY-MM-DD. Moved working days and bridge days
// are not computed; admins add those as custom holidays.
func HungarianHolidays(year int) map[string]string {
	h := map[string]string{}
	fixed := []struct {
		m, d int
		name string
	}{
		{1, 1, "Újév"}, {3, 15, "Nemzeti ünnep"}, {5, 1, "A munka ünnepe"},
		{8, 20, "Államalapítás ünnepe"}, {10, 23, "Nemzeti ünnep"}, {11, 1, "Mindenszentek"},
		{12, 25, "Karácsony"}, {12, 26, "Karácsony másnapja"},
	}
	for _, f := range fixed {
		h[time.Date(year, time.Month(f.m), f.d, 0, 0, 0, 0, time.UTC).Format("2006-01-02")] = f.name
	}
	e := easter(year)
	h[e.AddDate(0, 0, -2).Format("2006-01-02")] = "Nagypéntek"
	h[e.AddDate(0, 0, 1).Format("2006-01-02")] = "Húsvéthétfő"
	h[e.AddDate(0, 0, 50).Format("2006-01-02")] = "Pünkösdhétfő"
	return h
}

// NonWorkday reports weekend or public holiday (holidays are assumed to behave
// like a weekend). custom holds admin-managed extra holidays.
func NonWorkday(date string, custom map[string]string) (bool, string) {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return false, ""
	}
	if name, ok := custom[date]; ok {
		return true, name
	}
	if name, ok := HungarianHolidays(t.Year())[date]; ok {
		return true, name
	}
	switch t.Weekday() {
	case time.Saturday:
		return true, "Szombat"
	case time.Sunday:
		return true, "Vasárnap"
	}
	return false, ""
}
