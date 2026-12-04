// Package importer reads the real Excel sheet (project blocks with the columns
// Dátum | Elvégzett munka | Anyagok | Túlóra | ESZKÖZLISTA, pasted as TSV or
// exported as CSV) into a plan of projects and dated entries. It is purely
// deterministic and never invents data: whatever it cannot place is reported
// as skipped with the raw row, and every assumption is a warning.
package importer

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"enermen-munkalap/internal/parser"
)

type Options struct {
	// StructuredMaterials also stores cleanly readable Anyagok cells as material
	// uses (they then count against the project's ordered stock). Off by default:
	// historical sheets have no matching orders and would flood the balance.
	StructuredMaterials bool
}

type Entry struct {
	Row           int               `json:"row"`
	Date          string            `json:"date"`
	Description   string            `json:"description"`
	MaterialsText string            `json:"materials_text"`
	Materials     []parser.Material `json:"materials"`
	OvertimeMin   *int              `json:"overtime_min"`
	Tools         string            `json:"tools"`
	Raw           string            `json:"raw"`
	Warnings      []string          `json:"warnings"`
}

type Project struct {
	Row           int     `json:"row"`
	Name          string  `json:"name"`
	Status        string  `json:"status"`
	MaterialsNote string  `json:"materials_note"`
	Tools         string  `json:"tools"`
	Entries       []Entry `json:"entries"`
}

type Skipped struct {
	Row    int    `json:"row"`
	Reason string `json:"reason"`
	Raw    string `json:"raw"`
}

type Plan struct {
	Projects []Project `json:"projects"`
	Skipped  []Skipped `json:"skipped"`
	Warnings []string  `json:"warnings"`
}

type cols struct{ date, work, mat, ot, tools int }

var (
	dateFull  = regexp.MustCompile(`^(\d{4})[.\-/]\s?(\d{1,2})[.\-/]\s?(\d{1,2})\.?$`)
	dateMonth = regexp.MustCompile(`^\d{4}[.\-/]\s?\d{1,2}\.?$`)
	hoursUnit = regexp.MustCompile(`(?i)\d\s*(ó|óra|perc|h)(?:$|[^\p{L}])|^(szombat|vasárnap)`)
)

func isDash(s string) bool { return s == "-" || s == "–" || s == "—" }

func clean(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "'"))
	if strings.ContainsAny(s, "\r\n") {
		s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' }), "; ")
	}
	if isDash(s) {
		return ""
	}
	return s
}

func parseDate(s string) (string, bool) {
	m := dateFull.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", false
	}
	y, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	d, _ := strconv.Atoi(m[3])
	t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
	if t.Year() != y || int(t.Month()) != mo || t.Day() != d {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

func detectComma(text string) rune {
	if strings.Contains(text, "\t") {
		return '\t'
	}
	if strings.Contains(text, ";") {
		return ';'
	}
	return '\t'
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + "; " + b
}

// Parse reads the sheet text.
func Parse(text string, opts Options) (Plan, error) {
	text = strings.TrimPrefix(text, "\xEF\xBB\xBF")
	if strings.TrimSpace(text) == "" {
		return Plan{}, errors.New("üres bemenet")
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = detectComma(text)
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	r.ReuseRecord = false

	c := cols{0, 1, 2, 3, 4}
	plan := Plan{Projects: []Project{}, Skipped: []Skipped{}, Warnings: []string{}}
	byKey := map[string]int{}
	cur := -1
	headerSeen := false

	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("%d. sor: olvasási hiba (%v), kihagyva", pe.Line, pe.Err))
				continue
			}
			return plan, err
		}
		line, _ := r.FieldPos(0)
		raw := strings.Join(rec, "\t")
		cell := func(i int) string {
			if i < 0 || i >= len(rec) {
				return ""
			}
			return clean(rec[i])
		}
		a := cell(c.date)

		if parser.Fold(a) == "datum" && !isDash(a) {
			if !headerSeen {
				c = mapColumns(rec)
				headerSeen = true
			}
			continue
		}
		b, mat, ot, tl := cell(c.work), cell(c.mat), cell(c.ot), cell(c.tools)
		if a == "" && b == "" && mat == "" && ot == "" && tl == "" {
			continue
		}

		switch {
		case a == "":
			if b == "" && mat == "" && ot == "" {
				if cur < 0 {
					plan.Skipped = append(plan.Skipped, Skipped{line, "eszköz sor projekt előtt", raw})
					continue
				}
				appendTools(&plan.Projects[cur], tl)
				continue
			}
			plan.Skipped = append(plan.Skipped, Skipped{line, "dátum és projekt nélküli sor, nem helyezhető el", raw})
			if cur >= 0 && tl != "" {
				appendTools(&plan.Projects[cur], tl)
			}

		case dateMonth.MatchString(a) && !dateFull.MatchString(a):
			plan.Skipped = append(plan.Skipped, Skipped{line, "hónap-szintű dátum nap nélkül (" + a + ")", raw})

		default:
			if d, ok := parseDate(a); ok {
				if cur < 0 {
					plan.Skipped = append(plan.Skipped, Skipped{line, "dátumos sor projekt nélkül", raw})
					continue
				}
				e, skip := buildEntry(&plan.Projects[cur], line, d, b, mat, ot, tl, raw, opts)
				if skip != "" {
					plan.Skipped = append(plan.Skipped, Skipped{line, skip, raw})
					continue
				}
				plan.Projects[cur].Entries = append(plan.Projects[cur].Entries, e)
				continue
			}
			if dateFull.MatchString(a) {
				plan.Skipped = append(plan.Skipped, Skipped{line, "érvénytelen dátum (" + a + ")", raw})
				continue
			}
			key := parser.Key(a)
			idx, ok := byKey[key]
			if !ok {
				plan.Projects = append(plan.Projects, Project{Row: line, Name: a, Entries: []Entry{}})
				idx = len(plan.Projects) - 1
				byKey[key] = idx
			}
			cur = idx
			p := &plan.Projects[idx]
			if p.Status == "" {
				p.Status = b
			} else if b != "" && b != p.Status {
				p.Status = join(p.Status, b)
			}
			if p.MaterialsNote == "" {
				p.MaterialsNote = mat
			} else if mat != "" && mat != p.MaterialsNote {
				p.MaterialsNote = join(p.MaterialsNote, mat)
			}
			appendTools(p, tl)
			if ot != "" {
				plan.Skipped = append(plan.Skipped, Skipped{line, "projekt-fejléc túlóra dátum nélkül, nincs naphoz rendelve (" + ot + ")", raw})
			}
		}
	}

	for i := range plan.Projects {
		flagOutOfOrder(&plan.Projects[i])
	}
	return plan, nil
}

func mapColumns(rec []string) cols {
	c := cols{-1, -1, -1, -1, -1}
	for i, h := range rec {
		switch parser.Fold(h) {
		case "datum":
			c.date = i
		case "elvegzett munka", "munka", "leiras":
			c.work = i
		case "anyagok", "anyag":
			c.mat = i
		case "tulora":
			c.ot = i
		case "eszkozlista", "eszkoz", "eszkozok":
			c.tools = i
		}
	}
	if c.date < 0 {
		c.date = 0
	}
	return c
}

func appendTools(p *Project, tl string) {
	if tl == "" {
		return
	}
	if n := len(p.Entries); n > 0 {
		p.Entries[n-1].Tools = join(p.Entries[n-1].Tools, tl)
		return
	}
	p.Tools = join(p.Tools, tl)
}

func stripProjectPrefix(desc, project string) string {
	if i := strings.Index(desc, " - "); i > 0 && parser.Key(desc[:i]) == parser.Key(project) {
		return strings.TrimSpace(desc[i+3:])
	}
	return desc
}

func buildEntry(p *Project, line int, date, desc, mat, ot, tools, raw string, opts Options) (Entry, string) {
	e := Entry{Row: line, Date: date, Raw: raw, Warnings: []string{}, Materials: []parser.Material{}}
	desc = stripProjectPrefix(desc, p.Name)

	if ot == "" && mat != "" {
		if _, ok, notes := parser.ParseHoursCell(mat); ok && hoursUnit.MatchString(mat) && !hasNote(notes, "mértékegység nélkül") {
			e.Warnings = append(e.Warnings, "az Anyagok oszlopban órák álltak ("+mat+"), túlórának véve")
			ot, mat = mat, ""
		}
	}
	if ot != "" {
		min, ok, notes := parser.ParseHoursCell(ot)
		switch {
		case !ok:
			e.Warnings = append(e.Warnings, fmt.Sprintf("értelmezhetetlen túlóra cella (%q), a leírás végére másolva", ot))
			desc = strings.TrimSpace(desc + " [túlóra: " + ot + "]")
		case min > 24*60 || min < -24*60:
			e.Warnings = append(e.Warnings, fmt.Sprintf("túlóra 24 óránál több (%q), kihagyva", ot))
		default:
			e.OvertimeMin = &min
			for _, n := range notes {
				e.Warnings = append(e.Warnings, "túlóra: "+n)
			}
		}
	}
	if desc == "" {
		if mat == "" && e.OvertimeMin == nil && tools == "" {
			return e, "üres dátumsor, nincs mit importálni"
		}
		desc = "(leírás nélkül)"
		e.Warnings = append(e.Warnings, "nincs leírás")
	}
	e.Description = desc
	e.MaterialsText = mat
	e.Tools = tools
	if mat != "" && opts.StructuredMaterials {
		if items, ok := parser.ParseMaterialsStrict(mat); ok {
			e.Materials = items
		}
	}
	return e, ""
}

func hasNote(notes []string, sub string) bool {
	for _, n := range notes {
		if strings.Contains(n, sub) {
			return true
		}
	}
	return false
}

// flagOutOfOrder warns about a single date that breaks the ascending order of
// its neighbours (typically a typo such as 2026 for 2025). Nothing is changed.
func flagOutOfOrder(p *Project) {
	es := p.Entries
	for i := 0; i+1 < len(es); i++ {
		if es[i].Date > es[i+1].Date && (i == 0 || es[i-1].Date <= es[i+1].Date) {
			es[i].Warnings = append(es[i].Warnings, fmt.Sprintf("sorrenden kívüli dátum (%s a %s és %s között): elírás?", es[i].Date, prevDate(es, i), es[i+1].Date))
		}
	}
}

func prevDate(es []Entry, i int) string {
	if i == 0 {
		return "-"
	}
	return es[i-1].Date
}
