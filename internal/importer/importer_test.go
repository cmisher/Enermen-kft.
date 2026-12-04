package importer

import (
	"os"
	"strings"
	"testing"
)

const sample = "Dátum\tElvégzett munka\tAnyagok\tTúlóra\tESZKÖZLISTA\n" +
	"Karakás Csaba\tkész\t40 wago, 4 kötődoboz\t\t2db aprógép\n" +
	"2025.12.15.\tKarakás Csaba - termomotorok\t\t\tfejlámpa\n" +
	"2026.12.16.\tKarakás Csaba - elírt dátum\t\t\t\n" +
	"2026.01.14.\tKarakás Csaba - Padló körök\t6m 5x1, 5*5 Wago\t\t\n" +
	"\t\t\t\twürth fogó\n" +
	"2026.01.15\tHőszív. bekötése\t1 slim relé\t1 óra 15 perc\t4-es elosztó\n" +
	"\t\t\t\t\n" +
	"Hátsókerti ház\t\t\t-4 óra\tdewalt láda\n" +
	"2026.09.02\t\t\t\t\n" +
	"2026.10\tmonth only\t\t\t\n" +
	"2026.10.03\tszekrény\t4ó\t\t\n" +
	"2026.10.04\tszombat munka\t-\t--1 óra\t\n" +
	"\tCsaba u + szaladgálás\t\t\t\n"

func TestParseSampleSheet(t *testing.T) {
	plan, err := Parse(sample, Options{StructuredMaterials: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Projects) != 2 {
		t.Fatalf("projects = %+v", plan.Projects)
	}
	k := plan.Projects[0]
	if k.Name != "Karakás Csaba" || k.Status != "kész" || k.MaterialsNote != "40 wago, 4 kötődoboz" || k.Tools != "2db aprógép" {
		t.Errorf("header = %+v", k)
	}
	if len(k.Entries) != 4 {
		t.Fatalf("entries = %+v", k.Entries)
	}
	e := k.Entries
	if e[0].Date != "2025-12-15" || e[0].Description != "termomotorok" || e[0].Tools != "fejlámpa" {
		t.Errorf("e0 = %+v", e[0])
	}
	if len(e[1].Warnings) == 0 || !strings.Contains(e[1].Warnings[0], "sorrenden kívüli") {
		t.Errorf("out-of-order not flagged: %+v", e[1])
	}
	if len(e[2].Materials) != 0 || e[2].MaterialsText != "6m 5x1, 5*5 Wago" || e[2].Tools != "würth fogó" {
		t.Errorf("e2 = %+v", e[2])
	}
	if e[3].Date != "2026-01-15" || e[3].OvertimeMin == nil || *e[3].OvertimeMin != 75 || len(e[3].Materials) != 1 || e[3].Description != "Hőszív. bekötése" {
		t.Errorf("e3 = %+v", e[3])
	}
	h := plan.Projects[1]
	if h.Tools != "dewalt láda" || len(h.Entries) != 2 {
		t.Fatalf("h = %+v", h)
	}
	if h.Entries[0].OvertimeMin == nil || *h.Entries[0].OvertimeMin != 240 || h.Entries[0].MaterialsText != "" {
		t.Errorf("hours in Anyagok: %+v", h.Entries[0])
	}
	if h.Entries[1].OvertimeMin == nil || *h.Entries[1].OvertimeMin != -60 {
		t.Errorf("negative: %+v", h.Entries[1])
	}
	reasons := ""
	for _, s := range plan.Skipped {
		reasons += s.Reason + "|"
	}
	for _, w := range []string{"projekt-fejléc túlóra", "üres dátumsor", "hónap-szintű", "dátum és projekt nélküli"} {
		if !strings.Contains(reasons, w) {
			t.Errorf("missing skip %q in %s", w, reasons)
		}
	}
}

func TestSemicolonCSVRoundTrip(t *testing.T) {
	csv := "\xEF\xBB\xBFDátum;Elvégzett munka;Anyagok;Túlóra;ESZKÖZLISTA\nKarakás Csaba;kész;;;\n2026.01.15.;Hőszív.;8db wago;1,5 óra;fúró\n"
	plan, err := Parse(csv, Options{})
	if err != nil || len(plan.Projects) != 1 || len(plan.Projects[0].Entries) != 1 {
		t.Fatalf("%v %+v", err, plan)
	}
	e := plan.Projects[0].Entries[0]
	if e.Date != "2026-01-15" || *e.OvertimeMin != 90 || e.Tools != "fúró" || e.MaterialsText != "8db wago" {
		t.Errorf("%+v", e)
	}
}

// ENERMEN_REAL_TSV points at the user's real sheet; it is not part of the repo.
func TestRealSheet(t *testing.T) {
	path := os.Getenv("ENERMEN_REAL_TSV")
	if path == "" {
		t.Skip("ENERMEN_REAL_TSV not set")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Parse(string(b), Options{})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, p := range plan.Projects {
		n += len(p.Entries)
	}
	t.Logf("projects=%d entries=%d skipped=%d warnings=%d", len(plan.Projects), n, len(plan.Skipped), len(plan.Warnings))
	for _, s := range plan.Skipped {
		t.Logf("SKIP row %d: %s | %.70q", s.Row, s.Reason, s.Raw)
	}
	for _, p := range plan.Projects {
		for _, e := range p.Entries {
			for _, w := range e.Warnings {
				t.Logf("WARN row %d [%s %s]: %s", e.Row, p.Name, e.Date, w)
			}
		}
	}
}
