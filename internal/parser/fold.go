package parser

import (
	"strings"
	"unicode"
)

var accentMap = map[rune]rune{
	'á': 'a', 'à': 'a', 'ä': 'a', 'â': 'a',
	'é': 'e', 'è': 'e', 'ë': 'e', 'ê': 'e',
	'í': 'i', 'ì': 'i', 'î': 'i', 'ï': 'i',
	'ó': 'o', 'ö': 'o', 'ő': 'o', 'ô': 'o', 'ò': 'o',
	'ú': 'u', 'ü': 'u', 'ű': 'u', 'û': 'u', 'ù': 'u',
}

// Fold lower-cases, strips Hungarian accents and reduces everything that is
// not a letter or digit to single spaces.
func Fold(s string) string {
	var b strings.Builder
	space := true
	for _, r := range strings.ToLower(s) {
		if m, ok := accentMap[r]; ok {
			r = m
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

// Key is Fold without any separators: "DS-18B20" and "ds18b20" share a key.
func Key(s string) string {
	return strings.ReplaceAll(Fold(s), " ", "")
}

// TokenScore returns how similar two folded strings are in [0,1]: Jaccard of
// the token sets, boosted to 0.9 when the smaller set (>= 2 tokens) is fully
// contained in the larger one.
func TokenScore(a, b string) float64 {
	ta, tb := tokenSet(Fold(a)), tokenSet(Fold(b))
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	inter := 0
	for t := range ta {
		if tb[t] {
			inter++
		}
	}
	union := len(ta) + len(tb) - inter
	score := float64(inter) / float64(union)
	small := len(ta)
	if len(tb) < small {
		small = len(tb)
	}
	if small >= 2 && inter == small && score < 0.9 {
		score = 0.9
	}
	return score
}

func tokenSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, t := range strings.Fields(s) {
		m[t] = true
	}
	return m
}
