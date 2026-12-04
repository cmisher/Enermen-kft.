package parser

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Material is one "<qty><unit> <name>" item.
type Material struct {
	Name string  `json:"name"`
	Qty  float64 `json:"qty"`
	Unit string  `json:"unit"`
}

var unitAliases = map[string]string{
	"db": "db", "darab": "db", "drb": "db", "pcs": "db",
	"m": "m", "fm": "fm", "cm": "cm", "mm": "mm", "km": "km", "méter": "m", "meter": "m",
	"kg": "kg", "g": "g", "dkg": "dkg",
	"l": "l", "liter": "l", "dl": "dl", "ml": "ml",
	"csomag": "csomag", "csom": "csomag", "doboz": "doboz", "tekercs": "tekercs", "tek": "tekercs",
	"szál": "szál", "szal": "szál", "pár": "pár", "par": "pár",
	"készlet": "készlet", "klt": "készlet", "m2": "m2", "m3": "m3", "zsák": "zsák",
}

// NormalizeUnit maps unit spellings to one canonical form.
func NormalizeUnit(u string) string {
	u = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(u), ".")))
	if n, ok := unitAliases[u]; ok {
		return n
	}
	return u
}

func isUnit(u string) bool {
	_, ok := unitAliases[strings.ToLower(strings.TrimSuffix(u, "."))]
	return ok
}

var itemRe = regexp.MustCompile(`^(\d+(?:[.,]\d+)?)\s*(.*)$`)

// ParseQty parses "2,5" or "2.5".
func ParseQty(s string) (float64, error) {
	return strconv.ParseFloat(strings.Replace(strings.TrimSpace(s), ",", ".", 1), 64)
}

// SplitItems splits on commas and semicolons, except decimal commas ("2,5m kábel").
func SplitItems(s string) []string {
	rs := []rune(s)
	var parts []string
	start := 0
	for i, r := range rs {
		split := false
		switch r {
		case ';':
			split = true
		case ',':
			split = true
			if i > 0 && i+1 < len(rs) && unicode.IsDigit(rs[i-1]) && unicode.IsDigit(rs[i+1]) {
				j := i - 1
				for j >= 0 && unicode.IsDigit(rs[j]) {
					j--
				}
				// "ds18b20,2db x": name ending in digits, then a new item: split.
				k := i + 1
				for k < len(rs) && unicode.IsDigit(rs[k]) {
					k++
				}
				split = j >= 0 && unicode.IsLetter(rs[j]) && k < len(rs) && unicode.IsLetter(rs[k])
			}
		}
		if split {
			parts = append(parts, string(rs[start:i]))
			start = i + 1
		}
	}
	parts = append(parts, string(rs[start:]))
	return parts
}

// ParseMaterials parses a comma separated item list. Items it cannot read are
// reported in warnings and skipped; nothing is invented silently.
func ParseMaterials(s string) (items []Material, warnings []string) {
	for _, raw := range SplitItems(s) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		m := itemRe.FindStringSubmatch(raw)
		if m == nil {
			warnings = append(warnings, fmt.Sprintf("Anyag mennyiség nélkül, kihagyva: %q", raw))
			continue
		}
		qty, err := ParseQty(m[1])
		if err != nil || qty <= 0 {
			warnings = append(warnings, fmt.Sprintf("Érvénytelen mennyiség: %q", raw))
			continue
		}
		rest := strings.TrimSpace(m[2])
		if rest == "" {
			warnings = append(warnings, fmt.Sprintf("Anyag név nélkül, kihagyva: %q", raw))
			continue
		}
		unit := ""
		name := rest
		fields := strings.Fields(rest)
		if len(fields) >= 2 && isUnit(fields[0]) {
			unit = NormalizeUnit(fields[0])
			name = strings.TrimSpace(strings.TrimPrefix(rest, fields[0]))
		} else if len(fields) == 1 && isUnit(fields[0]) {
			warnings = append(warnings, fmt.Sprintf("Anyag név nélkül, kihagyva: %q", raw))
			continue
		} else {
			unit = "db"
			warnings = append(warnings, fmt.Sprintf("Mértékegység hiányzik (db feltételezve): %q", raw))
		}
		items = append(items, Material{Name: name, Qty: qty, Unit: unit})
	}
	return items, warnings
}

var tokenHasDigit = regexp.MustCompile(`\d`)

// ParseMaterialsStrict structures a free-text Anyagok cell only when every
// item reads as "<qty> [unit] <clean name>" and no name contains a further
// number (so "5*5 Wago" or "43db Pierre thermomotor" stay text). It is
// all-or-nothing: the stock balance must never rest on a guess.
func ParseMaterialsStrict(s string) ([]Material, bool) {
	var out []Material
	for _, raw := range SplitItems(s) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		m := itemRe.FindStringSubmatch(raw)
		if m == nil {
			return nil, false
		}
		qty, err := ParseQty(m[1])
		if err != nil || qty <= 0 {
			return nil, false
		}
		rest := strings.TrimSpace(m[2])
		unit := "db"
		if f := strings.Fields(rest); len(f) >= 1 && isUnit(f[0]) {
			if len(f) == 1 {
				return nil, false
			}
			unit = NormalizeUnit(f[0])
			rest = strings.TrimSpace(strings.TrimPrefix(rest, f[0]))
		}
		if rest == "" || tokenHasDigit.MatchString(rest) || strings.ContainsAny(rest[:1], "*×/+-") {
			return nil, false
		}
		out = append(out, Material{Name: rest, Qty: qty, Unit: unit})
	}
	return out, len(out) > 0
}
