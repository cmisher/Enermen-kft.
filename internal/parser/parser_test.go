package parser

import "testing"

const gold = `Somossy Gábor Németh András u.20
2026.12.02. de. Projekt átadása, végső simítások, kazán nyitószelep beállítása.

Tiszaparti Apartman
2026.12.02. du. Vezérlés állapotának felmérése, hibák keresése, ideiglenes működs stabilizálása
túlóra 4

anyag: 3db ds18b20`

func TestGoldSample(t *testing.T) {
	r := Parse(gold, "2026-12-03")
	if len(r.Blocks) != 2 {
		t.Fatalf("blocks = %d, want 2: %+v", len(r.Blocks), r)
	}
	b1, b2 := r.Blocks[0], r.Blocks[1]
	if b1.SiteLine != "Somossy Gábor Németh András u.20" || b1.Date != "2026-12-02" || b1.DayPart != "de" {
		t.Errorf("block1 = %+v", b1)
	}
	if b1.Description != "Projekt átadása, végső simítások, kazán nyitószelep beállítása." {
		t.Errorf("desc1 = %q", b1.Description)
	}
	if b1.OvertimeMin != nil || len(b1.Materials) != 0 {
		t.Errorf("block1 should have no overtime/materials: %+v", b1)
	}
	if b2.SiteLine != "Tiszaparti Apartman" || b2.DayPart != "du" || b2.Date != "2026-12-02" {
		t.Errorf("block2 = %+v", b2)
	}
	if b2.OvertimeMin == nil || *b2.OvertimeMin != 240 {
		t.Errorf("overtime = %v, want 240", b2.OvertimeMin)
	}
	if len(b2.Materials) != 1 || b2.Materials[0].Qty != 3 || b2.Materials[0].Unit != "db" || b2.Materials[0].Name != "ds18b20" {
		t.Errorf("materials = %+v", b2.Materials)
	}
	if len(r.Warnings) != 0 || len(b1.Warnings)+len(b2.Warnings) != 0 {
		t.Errorf("unexpected warnings: %+v", r)
	}
}

func TestManyBlocksNoLabels(t *testing.T) {
	in := `A projekt
2026.12.01. délelőtt nélkül, címke nélkül

B projekt
2026.12.01. du. egy

B projekt
2026.12.01. du. kettő

C projekt
2026.12.01. du. három
anyag: 2m kábel, 1,5 kg ón`
	r := Parse(in, "2026-12-01")
	if len(r.Blocks) != 4 {
		t.Fatalf("blocks = %d", len(r.Blocks))
	}
	if r.Blocks[0].DayPart != "" || r.Blocks[0].Description != "délelőtt nélkül, címke nélkül" {
		t.Errorf("block0 = %+v", r.Blocks[0])
	}
	m := r.Blocks[3].Materials
	if len(m) != 2 || m[0].Unit != "m" || m[1].Qty != 1.5 || m[1].Unit != "kg" || m[1].Name != "ón" {
		t.Errorf("materials = %+v", m)
	}
}

func TestDateLineWithoutSiteInheritsPrevious(t *testing.T) {
	in := "Alfa u.1\n2026.12.01. de. egy\n2026.12.01. du. kettő\ntúlóra 1,5"
	r := Parse(in, "2026-12-01")
	if len(r.Blocks) != 2 {
		t.Fatalf("blocks = %d", len(r.Blocks))
	}
	if !r.Blocks[1].SiteInherited || r.Blocks[1].SiteLine != "Alfa u.1" {
		t.Errorf("block1 = %+v", r.Blocks[1])
	}
	if r.Blocks[1].OvertimeMin == nil || *r.Blocks[1].OvertimeMin != 90 {
		t.Errorf("overtime = %v", r.Blocks[1].OvertimeMin)
	}
}

func TestTrailingLinesAfterBlankAttachToPreviousBlock(t *testing.T) {
	in := "X\n2026.12.01. a\n\ntúlóra 2\n\nanyag: 1db y\n\nZ\n2026.12.01. b"
	r := Parse(in, "2026-12-01")
	if len(r.Blocks) != 2 {
		t.Fatalf("blocks = %d", len(r.Blocks))
	}
	if r.Blocks[0].OvertimeMin == nil || *r.Blocks[0].OvertimeMin != 120 || len(r.Blocks[0].Materials) != 1 {
		t.Errorf("block0 = %+v", r.Blocks[0])
	}
	if r.Blocks[1].OvertimeMin != nil {
		t.Errorf("block1 must not get overtime")
	}
}

func TestAddressIsNotDateOrQuantity(t *testing.T) {
	in := "Fő u. 20\n2026.12.01. munka"
	r := Parse(in, "2026-12-01")
	if len(r.Blocks) != 1 || r.Blocks[0].SiteLine != "Fő u. 20" || len(r.Blocks[0].Materials) != 0 {
		t.Errorf("%+v", r.Blocks)
	}
}

func TestMaterialVariants(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		qty  float64
		unit string
		name string
	}{
		{"3db ds18b20", 1, 3, "db", "ds18b20"},
		{"3 db ds18b20", 1, 3, "db", "ds18b20"},
		{"2,5m kábel 3x1,5", 1, 2.5, "m", "kábel 3x1,5"},
		{"10 ds18b20", 1, 10, "db", "ds18b20"},
		{"3db ds18b20,2db relé", 2, 3, "db", "ds18b20"},
		{"5 darab csavar", 1, 5, "db", "csavar"},
	}
	for _, c := range cases {
		items, _ := ParseMaterials(c.in)
		if len(items) != c.n || items[0].Qty != c.qty || items[0].Unit != c.unit || items[0].Name != c.name {
			t.Errorf("%q -> %+v", c.in, items)
		}
	}
	items, w := ParseMaterials("kábel")
	if len(items) != 0 || len(w) != 1 {
		t.Errorf("no-qty item must be skipped with warning: %+v %v", items, w)
	}
}

func TestMissingDateUsesEntryDate(t *testing.T) {
	r := Parse("Tiszaparti Apartman\nvezérlés javítás\nanyag: 1db relé", "2026-12-03")
	if len(r.Blocks) != 1 {
		t.Fatalf("blocks = %d", len(r.Blocks))
	}
	b := r.Blocks[0]
	if b.Date != "2026-12-03" || b.DateExplicit || b.SiteLine != "Tiszaparti Apartman" || b.Description != "vezérlés javítás" || len(b.Materials) != 1 {
		t.Errorf("%+v", b)
	}
}

func TestInvalidDateWarns(t *testing.T) {
	r := Parse("X\n2026.13.45. valami", "2026-12-03")
	if len(r.Blocks) != 1 || r.Blocks[0].Date != "2026-12-03" || len(r.Blocks[0].Warnings) == 0 {
		t.Errorf("%+v", r.Blocks)
	}
}

func TestFoldAndScore(t *testing.T) {
	if Key("DS-18B20") != Key("ds18b20") {
		t.Error("key mismatch")
	}
	if Fold("Tiszaparti Apartmán") != "tiszaparti apartman" {
		t.Error(Fold("Tiszaparti Apartmán"))
	}
	if TokenScore("Somossy Gábor Németh András u.20", "Somossy Gábor") < 0.8 {
		t.Error("expected containment match")
	}
}

func TestPastedExcelRows(t *testing.T) {
	in := "Dátum\tElvégzett munka\tAnyagok\tTúlóra\n" +
		"Karakás Csaba\tkész, mágneszárnak előkészülve\t40 wago, 4 db kötődoboz\t\n" +
		"2026.01.14.\tKarakás Csaba - Padló körök bekötése, h/c relés átalakítása\t6m kábel\t\n" +
		"2026.01.15.\tKarakás Csaba - Hőszív. bekötése\t8 wago, 1 slim relé\t1,5 óra\n" +
		"\n" +
		"Hátsókerti ház\t\t\t\n" +
		"2026.01.21.\tHátsókerti ház - hőmérők\t17db thermo motor\t\n"
	r := Parse(in, "2026-02-01")
	if len(r.Blocks) != 3 {
		t.Fatalf("blocks = %d: %+v", len(r.Blocks), r)
	}
	b0, b1, b2 := r.Blocks[0], r.Blocks[1], r.Blocks[2]
	if b0.SiteLine != "Karakás Csaba" || b0.Date != "2026-01-14" || b0.Description != "Karakás Csaba - Padló körök bekötése, h/c relés átalakítása" {
		t.Errorf("b0 = %+v", b0)
	}
	if len(b0.Materials) != 1 || b0.Materials[0].Name != "kábel" || b0.Materials[0].Unit != "m" {
		t.Errorf("b0 materials = %+v", b0.Materials)
	}
	if !b1.SiteInherited || b1.SiteLine != "Karakás Csaba" || b1.OvertimeMin == nil || *b1.OvertimeMin != 90 || len(b1.Materials) != 2 {
		t.Errorf("b1 = %+v", b1)
	}
	if b2.SiteLine != "Hátsókerti ház" || b2.Date != "2026-01-21" || b2.Materials[0].Qty != 17 {
		t.Errorf("b2 = %+v", b2)
	}
}

func TestOvertimeWithOraSuffix(t *testing.T) {
	r := Parse("X\n2026.01.15. munka\ntúlóra 0,5 óra", "2026-01-15")
	if r.Blocks[0].OvertimeMin == nil || *r.Blocks[0].OvertimeMin != 30 {
		t.Errorf("%+v", r.Blocks[0])
	}
}
