package server

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"enermen-munkalap/internal/overtime"
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// hoursHU renders minutes as decimal hours with a decimal comma ("1,5").
func hoursHU(min int) string {
	h := float64(min) / 60
	s := strconv.FormatFloat(h, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return strings.ReplaceAll(s, ".", ",")
}

func hoursPtr(p *int) string {
	if p == nil {
		return ""
	}
	return hoursHU(*p)
}

var basisHU = map[string]string{
	overtime.BasisManualOT:    "kézi túlóra",
	overtime.BasisManualHours: "kézi óraszám",
	overtime.BasisPunches:     "időbélyegek",
	overtime.BasisUnresolved:  "lezáratlan időbélyeg",
	overtime.BasisHoursNeeded: "óraszám szükséges",
	overtime.BasisNoData:      "nincs adat",
}

// csvSafe neutralises spreadsheet formula injection in text cells.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// handleExportCSV exports a month. kind=entries (default): one row per block,
// with the person's daily overtime on the first row of each person-day;
// kind=days: one row per person-day. UTF-8 with BOM and semicolons for Excel.
func (s *Server) handleExportCSV(w http.ResponseWriter, r *http.Request) {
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
	kind := r.URL.Query().Get("kind")
	projectFilter := parseInt64(r.URL.Query().Get("project"))

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="munkalap-%s-%s.csv"`, month, map[bool]string{true: "napok", false: "bejegyzesek"}[kind == "days"]))
	w.Write([]byte("\xEF\xBB\xBF"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'

	if kind == "days" {
		cw.Write([]string{"Dátum", "Nap", "Munkatárs", "Bejegyzések", "Munkaidő (óra)", "Túlóra (óra)", "Szükséges pihenő (perc)", "Kivett pihenő (perc)", "Hiányzó pihenő (perc)", "Számítás módja", "Megjegyzés"})
		for _, d := range days {
			if uid == 0 && len(d.Entries) == 0 && d.Result.OvertimeMin == nil && d.Result.WorkedMin == nil {
				continue
			}
			res := d.Result
			note := res.Explain
			cw.Write([]string{d.Date, d.Weekday, csvSafe(d.User), strconv.Itoa(len(d.Entries)), hoursPtr(res.WorkedMin), hoursPtr(res.OvertimeMin),
				intPtr(res.RequiredRestMin), intPtr(res.RestTakenMin), intPtr(res.MissingRestMin), basisHU[res.Basis], csvSafe(note)})
		}
		cw.Write([]string{})
		for _, t := range totals {
			cw.Write([]string{"Összesen", "", csvSafe(t.User), "", hoursHU(t.WorkedMin), hoursHU(t.OvertimeMin)})
		}
	} else {
		cw.Write([]string{"Dátum", "Nap", "Munkatárs", "Nap része", "Projekt", "Leírás", "Anyag", "Bejegyzés túlóra (óra)", "Napi túlóra (óra)", "Napi munkaidő (óra)", "Számítás módja"})
		for _, d := range days {
			first := true
			for _, e := range d.Entries {
				if projectFilter != 0 && e.ProjectID != projectFilter {
					continue
				}
				var mats []string
				for _, m := range e.Materials {
					mats = append(mats, fmt.Sprintf("%s %s %s", strconv.FormatFloat(m.Qty, 'f', -1, 64), m.Unit, m.Name))
				}
				dayOT, dayWork, basis := "", "", ""
				if first {
					dayOT, dayWork, basis = hoursPtr(d.Result.OvertimeMin), hoursPtr(d.Result.WorkedMin), basisHU[d.Result.Basis]
					first = false
				}
				cw.Write([]string{d.Date, d.Weekday, csvSafe(d.User), e.DayPart, csvSafe(e.Project), csvSafe(e.Description),
					csvSafe(strings.Join(mats, ", ")), hoursPtr(e.OvertimeMin), dayOT, dayWork, basis})
			}
		}
	}
	cw.Flush()
}

func intPtr(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}
