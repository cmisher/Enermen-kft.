package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"
)

func TestWriteProducesWellFormedWorkbook(t *testing.T) {
	var buf bytes.Buffer
	sheets := []Sheet{
		{Name: "Munkalap", Widths: []float64{12, 40}, FreezeRows: 1, Rows: [][]Cell{
			{S("Dátum", Header), S("Elvégzett munka", Header)},
			{D(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), Date), S("a <b> & \"c\"", Wrap)},
			{},
			{N(1.5, Number), S("=SUM(A1)", Default)},
		}},
		{Name: "Második", Rows: [][]Cell{{S("x", Default)}}},
	}
	if err := Write(&buf, sheets); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
		rc, _ := f.Open()
		data, _ := io.ReadAll(rc)
		rc.Close()
		dec := xml.NewDecoder(bytes.NewReader(data))
		for {
			if _, err := dec.Token(); err != nil {
				if err != io.EOF {
					t.Errorf("%s: malformed XML: %v", f.Name, err)
				}
				break
			}
		}
		if f.Name == "xl/worksheets/sheet1.xml" && !strings.Contains(string(data), "a &lt;b&gt; &amp;") {
			t.Errorf("text not escaped: %s", data)
		}
	}
	for _, n := range []string{"[Content_Types].xml", "xl/workbook.xml", "xl/styles.xml", "xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml"} {
		if !names[n] {
			t.Errorf("missing part %s", n)
		}
	}
}
