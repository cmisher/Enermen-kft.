package parser

import "testing"

func TestParseHoursCell(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"1,5 óra", 90, true},
		{"2 óra", 120, true},
		{"0,5 óra", 30, true},
		{"30 perc", 30, true},
		{"1 óra 15 perc", 75, true},
		{"-4 óra", -240, true},
		{"--1 óra", -60, true},
		{"-1,5", -90, true},
		{"4ó", 240, true},
		{"2,5ó", 150, true},
		{"szombat 2,5ó", 150, true},
		{"2", 120, true},
		{"", 0, false},
		{"valami", 0, false},
		{"2 db kábel", 0, false},
	}
	for _, c := range cases {
		got, ok, _ := ParseHoursCell(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("%q: got %d,%v want %d,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestParseMaterialsStrict(t *testing.T) {
	good := map[string]int{"1 slim relé": 1, "40 wago, 2db kötődoboz": 2, "3m kábel": 1}
	for in, n := range good {
		items, ok := ParseMaterialsStrict(in)
		if !ok || len(items) != n {
			t.Errorf("%q: %v %v", in, items, ok)
		}
	}
	for _, in := range []string{"5*5 Wago", "csavarok", "2 db", "10 8\" cső"} {
		if _, ok := ParseMaterialsStrict(in); ok {
			t.Errorf("%q should stay text", in)
		}
	}
}

func TestToolsLine(t *testing.T) {
	res := Parse("Kovács u. 4\nszerelés\neszköz: akkus fúró, létra\nEszközök: lézeres távolságmérő\n", "2026-12-01")
	if len(res.Blocks) != 1 || res.Blocks[0].Tools != "akkus fúró, létra; lézeres távolságmérő" {
		t.Fatalf("%+v", res.Blocks)
	}
}
