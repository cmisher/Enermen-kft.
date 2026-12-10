package gsheets

import (
	"context"
	"testing"
)

func TestQuoteTitle(t *testing.T) {
	if got := quoteTitle("Munkalap"); got != "'Munkalap'" {
		t.Errorf("got %q", got)
	}
	if got := quoteTitle("O'Brien"); got != "'O''Brien'" {
		t.Errorf("got %q", got)
	}
}

func TestMemorySyncer(t *testing.T) {
	m := &MemorySyncer{}
	rows := [][]string{{"Dátum", "Elvégzett munka", "Anyagok", "Túlóra", "ESZKÖZLISTA"}, {"2026.01.14.", "munka", "", "", ""}}
	if err := m.ReplaceValues(context.Background(), rows); err != nil {
		t.Fatal(err)
	}
	if len(m.Rows) != 2 || m.Rows[0][0] != "Dátum" {
		t.Fatalf("%v", m.Rows)
	}
	rows[0][0] = "changed"
	if m.Rows[0][0] != "Dátum" {
		t.Fatal("did not copy rows")
	}
}
