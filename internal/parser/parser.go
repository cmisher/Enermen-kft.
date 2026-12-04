// Package parser turns a pasted Hungarian work-log day into blocks.
//
// A day is one or more blocks. A block is an optional site line, a dated work
// line ("YYYY.MM.DD." + optional "de."/"du." + description) and optional
// "túlóra N" / "anyag: ..." lines, which may follow a blank line and still
// belong to the preceding block.
package parser

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
)

// Block is one parsed site/project block.
type Block struct {
	Index         int        `json:"index"`
	SiteLine      string     `json:"site_line"`
	SiteInherited bool       `json:"site_inherited"`
	Date          string     `json:"date"`
	DateExplicit  bool       `json:"date_explicit"`
	DayPart       string     `json:"day_part"`
	Description   string     `json:"description"`
	OvertimeMin   *int       `json:"overtime_min"`
	Materials     []Material `json:"materials"`
	Tools         string     `json:"tools"`
	Raw           string     `json:"raw"`
	Warnings      []string   `json:"warnings"`
	start, end    int
	hasDate       bool
	hasSite       bool
}

// Result is the outcome of parsing a paste.
type Result struct {
	Blocks   []Block  `json:"blocks"`
	Warnings []string `json:"warnings"`
}

var (
	dateRe    = regexp.MustCompile(`(?i)^\s*(\d{4})[.\-/]\s*(\d{1,2})[.\-/]\s*(\d{1,2})\.?\s*(?:(de|du)(?:\.|\s+|$))?\s*(.*)$`)
	overtimeR = regexp.MustCompile(`(?i)^\s*t[uú]l[oó]ra\s*[:=]?\s*(\d+(?:[.,]\d+)?)\s*(?:[óo]ra|[óo]|h)?\.?\s*$`)
	overtimeP = regexp.MustCompile(`(?i)^\s*t[uú]l[oó]ra\b`)
	materialR = regexp.MustCompile(`(?i)^\s*anyag(?:ok)?\s*[:=]\s*(.*)$`)
	toolsR    = regexp.MustCompile(`(?i)^\s*eszk[öo]z(?:[öo]k|lista)?\s*[:=]\s*(.*)$`)
)

type kind int

const (
	kBlank kind = iota
	kDate
	kOvertime
	kMaterial
	kTools
	kText
)

// isExcelHeader recognises the pasted header row of the real sheet
// ("Dátum, Elvégzett munka, Anyagok, Túlóra").
func isExcelHeader(line string) bool {
	f := Fold(line)
	return strings.HasPrefix(f, "datum ") && strings.Contains(f, "elvegzett munka")
}

func classify(line string) kind {
	switch {
	case strings.TrimSpace(line) == "" || isExcelHeader(line):
		return kBlank
	case dateRe.MatchString(line):
		return kDate
	case overtimeP.MatchString(line):
		return kOvertime
	case materialR.MatchString(line):
		return kMaterial
	case toolsR.MatchString(line):
		return kTools
	default:
		return kText
	}
}

// Parse parses text. defaultDate (YYYY-MM-DD) is used for blocks without a date.
func Parse(text, defaultDate string) Result {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	kinds := make([]kind, len(lines))
	anyDate := false
	for i, l := range lines {
		kinds[i] = classify(l)
		if kinds[i] == kDate {
			anyDate = true
		}
	}
	var res Result
	if anyDate {
		res = parseDated(lines, kinds, defaultDate)
	} else {
		res = parseUndated(lines, kinds, defaultDate)
	}
	for i := range res.Blocks {
		b := &res.Blocks[i]
		b.Index = i
		if b.start <= b.end && b.start >= 0 {
			b.Raw = strings.TrimSpace(strings.Join(lines[b.start:b.end+1], "\n"))
		}
		if b.Materials == nil {
			b.Materials = []Material{}
		}
		if b.Warnings == nil {
			b.Warnings = []string{}
		}
	}
	if res.Blocks == nil {
		res.Blocks = []Block{}
	}
	if res.Warnings == nil {
		res.Warnings = []string{}
	}
	return res
}

func nextNonBlank(kinds []kind, i int) int {
	for j := i + 1; j < len(kinds); j++ {
		if kinds[j] != kBlank {
			return j
		}
	}
	return -1
}

func parseDated(lines []string, kinds []kind, defaultDate string) Result {
	var res Result
	cur := -1
	prevSite := ""
	newBlock := func(start int) {
		res.Blocks = append(res.Blocks, Block{start: start, end: start})
		cur = len(res.Blocks) - 1
	}
	for i, l := range lines {
		switch kinds[i] {
		case kBlank:
		case kText:
			n := nextNonBlank(kinds, i)
			if n >= 0 && kinds[n] == kDate {
				newBlock(i)
				b := &res.Blocks[cur]
				// Excel project header rows carry status and materials in more columns.
				b.SiteLine = strings.TrimSpace(strings.SplitN(l, "\t", 2)[0])
				b.hasSite = true
				prevSite = b.SiteLine
				continue
			}
			if cur < 0 {
				res.Warnings = append(res.Warnings, fmt.Sprintf("Dátum nélküli sor a blokkok előtt, kihagyva: %q", strings.TrimSpace(l)))
				continue
			}
			b := &res.Blocks[cur]
			if !b.hasDate {
				b.Warnings = append(b.Warnings, "Extra sor a dátum előtt: "+strings.TrimSpace(l))
				continue
			}
			if i > 0 && kinds[i-1] == kBlank {
				b.Warnings = append(b.Warnings, "Üres sor után álló szöveg az előző blokk leírásához csatolva")
			}
			b.Description = strings.TrimSpace(b.Description + "\n" + strings.TrimSpace(l))
			b.end = i
		case kDate:
			if cur < 0 || res.Blocks[cur].hasDate {
				newBlock(i)
				b := &res.Blocks[cur]
				b.SiteLine = prevSite
				b.SiteInherited = prevSite != ""
				if prevSite == "" {
					b.Warnings = append(b.Warnings, "Hiányzó helyszín sor")
				}
			}
			b := &res.Blocks[cur]
			applyDate(b, l, defaultDate)
			b.end = i
		case kOvertime:
			if cur < 0 {
				res.Warnings = append(res.Warnings, "Túlóra sor blokk nélkül, kihagyva")
				continue
			}
			attachOvertime(&res.Blocks[cur], l)
			res.Blocks[cur].end = i
		case kMaterial:
			if cur < 0 {
				res.Warnings = append(res.Warnings, "Anyag sor blokk nélkül, kihagyva")
				continue
			}
			attachMaterials(&res.Blocks[cur], l)
			res.Blocks[cur].end = i
		case kTools:
			if cur < 0 {
				res.Warnings = append(res.Warnings, "Eszköz sor blokk nélkül, kihagyva")
				continue
			}
			addTools(&res.Blocks[cur], toolsR.FindStringSubmatch(l)[1])
			res.Blocks[cur].end = i
		}
	}
	return res
}

// parseUndated handles pastes with no dated line at all: blank-line separated
// groups, first line is the site, the rest the description; the entry date is
// used. A one-line group is a description with no site.
func parseUndated(lines []string, kinds []kind, defaultDate string) Result {
	var res Result
	i := 0
	for i < len(lines) {
		if kinds[i] == kBlank {
			i++
			continue
		}
		j := i
		for j < len(lines) && kinds[j] != kBlank {
			j++
		}
		var plain []int
		var trailing []int
		for k := i; k < j; k++ {
			if kinds[k] == kText {
				plain = append(plain, k)
			} else {
				trailing = append(trailing, k)
			}
		}
		if len(plain) == 0 && len(res.Blocks) > 0 {
			b := &res.Blocks[len(res.Blocks)-1]
			attachTrailing(b, lines, kinds, trailing)
			b.end = j - 1
			i = j
			continue
		}
		b := Block{start: i, end: j - 1, Date: defaultDate}
		switch {
		case len(plain) >= 2:
			b.SiteLine = strings.TrimSpace(lines[plain[0]])
			b.hasSite = true
			var parts []string
			for _, k := range plain[1:] {
				parts = append(parts, strings.TrimSpace(lines[k]))
			}
			b.Description = strings.Join(parts, "\n")
		case len(plain) == 1:
			b.Description = strings.TrimSpace(lines[plain[0]])
			b.Warnings = append(b.Warnings, "Hiányzó helyszín sor")
		}
		attachTrailing(&b, lines, kinds, trailing)
		b.Warnings = append(b.Warnings, "Nincs dátum, a bejegyzés dátuma lesz használva")
		res.Blocks = append(res.Blocks, b)
		i = j
	}
	return res
}

func attachTrailing(b *Block, lines []string, kinds []kind, idx []int) {
	for _, k := range idx {
		switch kinds[k] {
		case kOvertime:
			attachOvertime(b, lines[k])
		case kMaterial:
			attachMaterials(b, lines[k])
		case kTools:
			addTools(b, toolsR.FindStringSubmatch(lines[k])[1])
		case kDate:
		}
	}
}

// applyDate fills date, day part and description. A line with tabs is a pasted
// row of the real Excel sheet: date, work, materials, overtime ("1,5 óra").
func applyDate(b *Block, line, defaultDate string) {
	if strings.Contains(line, "\t") {
		cols := strings.Split(line, "\t")
		applyDate(b, cols[0], defaultDate)
		if len(cols) > 1 && strings.TrimSpace(cols[1]) != "" {
			b.Description = strings.TrimSpace(strings.TrimSpace(b.Description + " " + cols[1]))
		}
		if len(cols) > 2 && strings.TrimSpace(cols[2]) != "" {
			addMaterials(b, cols[2])
		}
		if len(cols) > 3 && strings.TrimSpace(cols[3]) != "" {
			addOvertime(b, cols[3], line)
		}
		if len(cols) > 4 && strings.TrimSpace(cols[4]) != "" {
			addTools(b, cols[4])
		}
		return
	}
	m := dateRe.FindStringSubmatch(line)
	b.hasDate = true
	ds := fmt.Sprintf("%s-%s-%s", m[1], pad2(m[2]), pad2(m[3]))
	if _, err := time.Parse("2006-01-02", ds); err != nil {
		b.Warnings = append(b.Warnings, fmt.Sprintf("Érvénytelen dátum (%s), a bejegyzés dátuma lesz használva", strings.TrimSpace(line)))
		b.Date = defaultDate
	} else {
		b.Date = ds
		b.DateExplicit = true
	}
	b.DayPart = strings.ToLower(m[4])
	b.Description = strings.TrimSpace(m[5])
}

func pad2(s string) string {
	if len(s) == 1 {
		return "0" + s
	}
	return s
}

func attachOvertime(b *Block, line string) {
	m := overtimeR.FindStringSubmatch(line)
	if m == nil {
		b.Warnings = append(b.Warnings, fmt.Sprintf("Értelmezhetetlen túlóra sor: %q", strings.TrimSpace(line)))
		return
	}
	addOvertimeHours(b, m[1], line)
}

// addOvertime reads an overtime cell: "1,5 óra", "2", or "túlóra 2".
func addOvertime(b *Block, cell, whole string) {
	if min, ok, _ := ParseHoursCell(cell); ok {
		if b.OvertimeMin != nil {
			min += *b.OvertimeMin
		}
		b.OvertimeMin = &min
		return
	}
	if overtimeR.MatchString(cell) {
		attachOvertime(b, cell)
		return
	}
	b.Warnings = append(b.Warnings, fmt.Sprintf("Értelmezhetetlen túlóra cella: %q", strings.TrimSpace(cell)))
}

func addOvertimeHours(b *Block, num, src string) {
	h, err := ParseQty(num)
	if err != nil {
		b.Warnings = append(b.Warnings, fmt.Sprintf("Értelmezhetetlen túlóra sor: %q", strings.TrimSpace(src)))
		return
	}
	min := int(math.Round(h * 60))
	if b.OvertimeMin != nil {
		min += *b.OvertimeMin
	}
	b.OvertimeMin = &min
}

func attachMaterials(b *Block, line string) {
	m := materialR.FindStringSubmatch(line)
	addMaterials(b, m[1])
}

func addMaterials(b *Block, text string) {
	items, warns := ParseMaterials(text)
	b.Materials = append(b.Materials, items...)
	b.Warnings = append(b.Warnings, warns...)
	if len(items) == 0 && len(warns) == 0 {
		b.Warnings = append(b.Warnings, "Üres anyag sor")
	}
}

// addTools appends free-text tools (ESZKÖZLISTA cell or "eszköz:" line).
func addTools(b *Block, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if b.Tools != "" {
		b.Tools += "; "
	}
	b.Tools += text
}
