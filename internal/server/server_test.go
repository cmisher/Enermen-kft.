package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"enermen-munkalap/internal/store"
)

type client struct {
	t   *testing.T
	ts  *httptest.Server
	jar []*http.Cookie
}

func (c *client) do(method, path string, body any) (int, map[string]any, []byte) {
	c.t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, c.ts.URL+path, rdr)
	req.Header.Set("Content-Type", "application/json")
	for _, ck := range c.jar {
		req.AddCookie(ck)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	if cs := resp.Cookies(); len(cs) > 0 {
		c.jar = cs
	}
	var buf bytes.Buffer
	buf.ReadFrom(resp.Body)
	var m map[string]any
	json.Unmarshal(buf.Bytes(), &m)
	return resp.StatusCode, m, buf.Bytes()
}

func setup(t *testing.T) (*client, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	loc, _ := time.LoadLocation("Europe/Budapest")
	srv := New(st, Config{Location: loc})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &client{t: t, ts: ts}, st
}

const gold = "Somossy Gábor Németh András u.20\n2026.12.02. de. Projekt átadása, végső simítások, kazán nyitószelep beállítása.\n\nTiszaparti Apartman\n2026.12.02. du. Vezérlés állapotának felmérése, hibák keresése, ideiglenes működs stabilizálása\ntúlóra 4\n\nanyag: 3db ds18b20"

func TestAuthRequired(t *testing.T) {
	c, _ := setup(t)
	if code, _, _ := c.do("GET", "/api/me", nil); code != 401 {
		t.Errorf("me without login = %d", code)
	}
	if code, _, _ := c.do("GET", "/api/entries", nil); code != 401 {
		t.Errorf("entries without login = %d", code)
	}
}

func TestLoginLogoutAndWrongPassword(t *testing.T) {
	c, st := setup(t)
	st.CreateUser("pista", "Kiss Pista", "titok1234", false)
	if code, _, _ := c.do("POST", "/api/login", map[string]string{"username": "pista", "password": "rossz"}); code != 401 {
		t.Errorf("wrong password = %d", code)
	}
	if code, m, _ := c.do("POST", "/api/login", map[string]string{"username": "PISTA", "password": "titok1234"}); code != 200 || m["display_name"] != "Kiss Pista" {
		t.Errorf("login = %d %v", code, m)
	}
	if code, _, _ := c.do("GET", "/api/me", nil); code != 200 {
		t.Errorf("me = %d", code)
	}
	c.do("POST", "/api/logout", nil)
	c.jar = []*http.Cookie{{Name: cookieName, Value: "stale"}}
	if code, _, _ := c.do("GET", "/api/me", nil); code != 401 {
		t.Errorf("after logout me = %d", code)
	}
}

func login(c *client, st *store.Store, user string, admin bool) {
	st.CreateUser(user, user, "titok1234", admin)
	c.jar = nil
	if code, _, _ := c.do("POST", "/api/login", map[string]string{"username": user, "password": "titok1234"}); code != 200 {
		c.t.Fatalf("login %s = %d", user, code)
	}
}

func TestFullFlowGoldSample(t *testing.T) {
	c, st := setup(t)
	login(c, st, "pista", false)

	// Order 10 ds18b20 for Tiszaparti Apartman (project created by name first).
	code, p, _ := c.do("POST", "/api/projects", map[string]string{"name": "Tiszaparti Apartman"})
	if code != 201 {
		t.Fatalf("project = %d %v", code, p)
	}
	code, m, _ := c.do("POST", "/api/orders", map[string]any{"text": "rendelés: Tiszaparti Apartman: 10db ds18b20, 5m kábel", "date": "2026-11-30"})
	if code != 201 || m["created"].(float64) != 2 {
		t.Fatalf("order = %d %v", code, m)
	}

	// Preview the gold sample.
	code, pv, _ := c.do("POST", "/api/entries/preview", map[string]any{"text": gold, "date": "2026-12-03"})
	if code != 200 {
		t.Fatalf("preview = %d %v", code, pv)
	}
	blocks := pv["blocks"].([]any)
	if len(blocks) != 2 {
		t.Fatalf("blocks = %d", len(blocks))
	}
	b1, b2 := blocks[0].(map[string]any), blocks[1].(map[string]any)
	if b1["new_project"] != true {
		t.Errorf("Somossy should be a new project: %v", b1)
	}
	if b2["project"].(map[string]any)["name"] != "Tiszaparti Apartman" {
		t.Errorf("block2 project = %v", b2["project"])
	}
	mi := b2["materials_info"].([]any)[0].(map[string]any)
	if mi["ordered"].(float64) != 10 || mi["left"].(float64) != 7 {
		t.Errorf("material info = %v", mi)
	}
	day := b2["day"].(map[string]any)["result"].(map[string]any)
	if day["basis"] != "manual_overtime" || day["overtime_min"].(float64) != 240 {
		t.Errorf("day result = %v", day)
	}

	// Save.
	var save []map[string]any
	for _, b := range blocks {
		bm := b.(map[string]any)
		sb := map[string]any{
			"site_line": bm["site_line"], "date": bm["date"], "day_part": bm["day_part"], "description": bm["description"],
			"overtime_min": bm["overtime_min"], "materials": bm["materials"], "raw": bm["raw"],
		}
		if pr, ok := bm["project"].(map[string]any); ok && pr != nil {
			sb["project_id"] = pr["id"]
		} else {
			sb["new_project"] = bm["site_line"]
		}
		save = append(save, sb)
	}
	code, sv, _ := c.do("POST", "/api/entries", map[string]any{"blocks": save})
	if code != 201 {
		t.Fatalf("save = %d %v", code, sv)
	}
	if len(sv["warnings"].([]any)) != 0 {
		t.Errorf("unexpected warnings %v", sv["warnings"])
	}

	// Balance: 10 - 3 = 7.
	_, _, raw := c.do("GET", "/api/balance", nil)
	var bal []map[string]any
	json.Unmarshal(raw, &bal)
	found := false
	for _, r := range bal {
		if r["material"] == "ds18b20" {
			found = true
			if r["left"].(float64) != 7 || r["ordered"].(float64) != 10 || r["used"].(float64) != 3 {
				t.Errorf("balance = %v", r)
			}
		}
	}
	if !found {
		t.Fatalf("no ds18b20 balance: %v", bal)
	}

	// Month view: 4 h manual overtime on 2026-12-02 (Wednesday).
	_, mv, _ := c.do("GET", "/api/month?month=2026-12&user=me", nil)
	totals := mv["totals"].([]any)[0].(map[string]any)
	if totals["overtime_min"].(float64) != 240 {
		t.Errorf("totals = %v", totals)
	}

	// Deleting the entry restores the balance.
	_, _, raw = c.do("GET", "/api/entries?from=2026-12-02&to=2026-12-02", nil)
	var es []map[string]any
	json.Unmarshal(raw, &es)
	if len(es) != 2 {
		t.Fatalf("entries = %d", len(es))
	}
	for _, e := range es {
		if len(e["materials"].([]any)) > 0 {
			id := int(e["id"].(float64))
			if code, _, _ := c.do("DELETE", "/api/entries/"+itoa(int64(id)), nil); code != 200 {
				t.Fatalf("delete = %d", code)
			}
		}
	}
	_, _, raw = c.do("GET", "/api/balance", nil)
	json.Unmarshal(raw, &bal)
	for _, r := range bal {
		if r["material"] == "ds18b20" && r["left"].(float64) != 10 {
			t.Errorf("balance after delete = %v", r)
		}
	}

	// Export.
	code, _, csv := c.do("GET", "/api/export.csv?month=2026-12&user=all", nil)
	if code != 200 || !strings.Contains(string(csv), "Somossy") || !strings.HasPrefix(string(csv), "\xEF\xBB\xBF") {
		t.Errorf("csv = %d %q", code, csv)
	}
}

func TestExportMatchesRealSheetLayout(t *testing.T) {
	c, st := setup(t)
	login(c, st, "pista", false)
	_, p, _ := c.do("POST", "/api/projects", map[string]string{"name": "Karakás Csaba"})
	pid := int(p["id"].(float64))
	if code, _, _ := c.do("POST", "/api/projects", map[string]string{"name": "karakas  csaba"}); code != 400 {
		t.Errorf("duplicate project accepted: %d", code)
	}
	c.do("PUT", "/api/projects/"+itoa(int64(pid)), map[string]any{"name": "Karakás Csaba", "status": "kész", "aliases": []string{}})
	c.do("POST", "/api/orders", map[string]any{"project_id": pid, "text": "40 wago, 4db kötődoboz", "date": "2026-01-10"})
	paste := "Karakás Csaba\n2026.01.14. Padló körök bekötése\n\n2026.01.15. Hőszív. bekötése\nanyag: 8db wago, 1db slim relé\ntúlóra 1,5"
	_, pv, _ := c.do("POST", "/api/entries/preview", map[string]any{"text": paste, "date": "2026-01-20"})
	var save []map[string]any
	for _, b := range pv["blocks"].([]any) {
		bm := b.(map[string]any)
		save = append(save, map[string]any{"project_id": pid, "site_line": bm["site_line"], "date": bm["date"], "day_part": bm["day_part"],
			"description": bm["description"], "overtime_min": bm["overtime_min"], "materials": bm["materials"], "raw": bm["raw"]})
	}
	save[1]["tools"] = "akkus fúró"
	if code, m, _ := c.do("POST", "/api/entries", map[string]any{"blocks": save}); code != 201 {
		t.Fatalf("save %d %v", code, m)
	}
	code, _, csv := c.do("GET", "/api/export.csv?month=2026-01", nil)
	if code != 200 {
		t.Fatal(code)
	}
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(string(csv), "\xEF\xBB\xBF")), "\n")
	want := []string{
		"Dátum;Elvégzett munka;Anyagok;Túlóra;ESZKÖZLISTA",
		"Karakás Csaba;kész;4db kötődoboz, 40db wago;;",
		"2026.01.14.;Padló körök bekötése;;;",
		"2026.01.15.;Hőszív. bekötése;8db wago, 1db slim relé;1,5 óra;akkus fúró",
	}
	for i, w := range want {
		if i >= len(lines) || strings.TrimSpace(lines[i]) != w {
			t.Errorf("line %d = %q, want %q\nfull:\n%s", i, lines[i], w, csv)
		}
	}
	code, _, x := c.do("GET", "/api/export.xlsx?month=2026-01", nil)
	if code != 200 || len(x) < 100 || string(x[:2]) != "PK" {
		t.Errorf("xlsx = %d len %d", code, len(x))
	}
	names := xlsxSheetNames(t, x)
	if len(names) < 3 || names[0] != "Munkalap" || names[len(names)-2] != "Napi összesítő" || names[len(names)-1] != "Anyagmérleg" {
		t.Errorf("xlsx sheets = %v", names)
	}
}

func TestExportXLSXOneSheetPerPerson(t *testing.T) {
	c, st := setup(t)
	login(c, st, "anna", false)
	c.do("POST", "/api/entries", map[string]any{"blocks": []map[string]any{{
		"new_project": "Anna projekt", "date": "2026-03-01", "description": "anna munka", "tools": "létra",
	}}})
	login(c, st, "bela", false)
	c.do("POST", "/api/entries", map[string]any{"blocks": []map[string]any{{
		"new_project": "Béla projekt", "date": "2026-03-02", "description": "bela munka",
	}}})
	code, _, x := c.do("GET", "/api/export.xlsx?month=2026-03&user=all", nil)
	if code != 200 || string(x[:2]) != "PK" {
		t.Fatalf("xlsx = %d", code)
	}
	names := xlsxSheetNames(t, x)
	if len(names) < 4 || names[0] != "anna" || names[1] != "bela" {
		t.Fatalf("want person sheets first, got %v", names)
	}
	if names[len(names)-2] != "Napi összesítő" || names[len(names)-1] != "Anyagmérleg" {
		t.Errorf("helper sheets = %v", names)
	}
	// No sixth Munkatárs column on a person sheet.
	code, _, csv := c.do("GET", "/api/export.csv?month=2026-03&user=all", nil)
	if code != 200 || !strings.Contains(string(csv), "Munkatárs") {
		t.Errorf("CSV all-users still keeps Munkatárs column; got %q", csv[:min(120, len(csv))])
	}
	code, _, csv = c.do("GET", "/api/export.csv?month=2026-03&user=me", nil)
	if code != 200 || strings.Contains(string(csv), "Munkatárs") {
		t.Errorf("single-user CSV must stay 5 columns: %q", csv)
	}
}

func TestUseWithoutOrderIsSavedButFlagged(t *testing.T) {
	c, st := setup(t)
	login(c, st, "pista", false)
	code, sv, _ := c.do("POST", "/api/entries", map[string]any{"blocks": []map[string]any{{
		"site_line": "Új telep", "new_project": "Új telep", "date": "2026-12-02", "description": "munka",
		"materials": []map[string]any{{"name": "ds18b20", "qty": 3, "unit": "db"}},
	}}})
	if code != 201 || len(sv["warnings"].([]any)) != 1 {
		t.Fatalf("save = %d %v", code, sv)
	}
}

func TestPunchFlowAndRules(t *testing.T) {
	c, st := setup(t)
	login(c, st, "pista", false)
	if code, _, _ := c.do("POST", "/api/punches", map[string]any{"kind": "start"}); code != 403 {
		t.Errorf("punches disabled by default, got %d", code)
	}
	if code, _, _ := c.do("PUT", "/api/me", map[string]any{"punches_enabled": true}); code != 200 {
		t.Fatal("enable punches")
	}
	if code, _, _ := c.do("POST", "/api/punches", map[string]any{"kind": "pause"}); code != 409 {
		t.Errorf("pause before start = %d", code)
	}
	for _, p := range []map[string]any{
		{"kind": "start", "ts": "2026-12-02T07:00"},
		{"kind": "pause", "ts": "2026-12-02T11:00"},
		{"kind": "continue", "ts": "2026-12-02T11:20"},
		{"kind": "stop", "ts": "2026-12-02T15:20"},
	} {
		if code, _, _ := c.do("POST", "/api/punches", p); code != 200 {
			t.Fatalf("punch %v = %d", p, code)
		}
	}
	_, d, _ := c.do("GET", "/api/day?date=2026-12-02", nil)
	res := d["result"].(map[string]any)
	if res["basis"] != "punches" || res["overtime_min"].(float64) != 0 || res["worked_min"].(float64) != 480 {
		t.Errorf("day = %v", res)
	}
	// A manual UI override always wins.
	c.do("PUT", "/api/day-overrides", map[string]any{"date": "2026-12-02", "overtime_min": 90})
	_, d, _ = c.do("GET", "/api/day?date=2026-12-02", nil)
	res = d["result"].(map[string]any)
	if res["basis"] != "manual_overtime" || res["overtime_min"].(float64) != 90 {
		t.Errorf("override day = %v", res)
	}
	// Open start leaves the day unresolved.
	c.do("PUT", "/api/day-overrides", map[string]any{"date": "2026-12-02"})
	c.do("POST", "/api/punches", map[string]any{"kind": "start", "ts": "2026-12-02T18:00"})
	_, d, _ = c.do("GET", "/api/day?date=2026-12-02", nil)
	res = d["result"].(map[string]any)
	if res["basis"] != "unresolved" || res["overtime_min"] != nil {
		t.Errorf("open start day = %v", res)
	}
}

func TestOtherUsersCannotEditEntries(t *testing.T) {
	c, st := setup(t)
	login(c, st, "anna", false)
	_, sv, _ := c.do("POST", "/api/entries", map[string]any{"blocks": []map[string]any{{
		"new_project": "P", "date": "2026-12-02", "description": "x"}}})
	id := int(sv["entries"].([]any)[0].(map[string]any)["id"].(float64))
	login(c, st, "bela", false)
	if code, _, _ := c.do("DELETE", "/api/entries/"+itoa(int64(id)), nil); code != 403 {
		t.Errorf("foreign delete = %d", code)
	}
	if code, _, _ := c.do("PUT", "/api/entries/"+itoa(int64(id)), map[string]any{"date": "2026-12-02", "description": "y"}); code != 403 {
		t.Errorf("foreign edit = %d", code)
	}
	// but the shared view shows it
	_, _, raw := c.do("GET", "/api/entries?user=all&from=2026-12-01&to=2026-12-31", nil)
	if !strings.Contains(string(raw), `"author":"anna"`) {
		t.Errorf("shared view: %s", raw)
	}
}

func TestOriginCheck(t *testing.T) {
	c, st := setup(t)
	login(c, st, "pista", false)
	req, _ := http.NewRequest("POST", c.ts.URL+"/api/logout", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != 403 {
		t.Errorf("cross-origin post = %d", resp.StatusCode)
	}
}

func TestImportHistoricalSheet(t *testing.T) {
	c, st := setup(t)
	login(c, st, "pista", false)
	sheet := "Dátum\tElvégzett munka\tAnyagok\tTúlóra\tESZKÖZLISTA\n" +
		"Karakás Csaba\tkész\t40 wago\t\tprojekt fúró\n" +
		"2026.01.14.\tKarakás Csaba - Padló körök\t6m 5x1, 5*5 Wago\t1,5 óra\tlétra\n" +
		"2026.01.15.\tHőszív. bekötése\t1 slim relé\t--1 óra\t\n" +
		"\t\t\t\twürth fogó\n"

	code, rep, _ := c.do("POST", "/api/import", map[string]any{"text": sheet, "dry_run": true})
	if code != 200 || rep["stats"].(map[string]any)["entries"].(float64) != 2 {
		t.Fatalf("dry run = %d %v", code, rep)
	}
	_, _, raw := c.do("GET", "/api/entries?from=2026-01-01&to=2026-01-31", nil)
	if strings.Contains(string(raw), "Padló") {
		t.Fatalf("dry run saved data: %s", raw)
	}

	if code, rep, _ = c.do("POST", "/api/import", map[string]any{"text": sheet}); code != 200 {
		t.Fatalf("import = %d %v", code, rep)
	}
	_, _, raw = c.do("GET", "/api/entries?from=2026-01-01&to=2026-01-31", nil)
	for _, w := range []string{"Padló körök", "6m 5x1, 5*5 Wago", "würth fogó", `"overtime_min":-60`} {
		if !strings.Contains(string(raw), w) {
			t.Errorf("entries missing %q: %s", w, raw)
		}
	}
	if strings.Contains(string(raw), `"description":"Karakás Csaba - Padló`) {
		t.Errorf("project prefix not stripped: %s", raw)
	}

	_, rep, _ = c.do("POST", "/api/import", map[string]any{"text": sheet})
	if rep["stats"].(map[string]any)["duplicates"].(float64) != 2 || rep["stats"].(map[string]any)["entries"].(float64) != 0 {
		t.Errorf("re-import not idempotent: %v", rep["stats"])
	}

	_, _, csv := c.do("GET", "/api/export.csv?month=2026-01", nil)
	for _, w := range []string{"Karakás Csaba;kész;40 wago;;projekt fúró", "2026.01.14.;Padló körök;6m 5x1, 5*5 Wago;1,5 óra;létra", "2026.01.15.;Hőszív. bekötése;1 slim relé;-1 óra;würth fogó"} {
		if !strings.Contains(string(csv), w) {
			t.Errorf("export missing %q:\n%s", w, csv)
		}
	}
	code, rep, _ = c.do("POST", "/api/import", map[string]any{"text": string(csv)})
	if code != 200 || rep["stats"].(map[string]any)["duplicates"].(float64) != 2 {
		t.Errorf("own export did not re-import cleanly: %d %v", code, rep)
	}
}

func TestWarehouseStockAndIssueToProject(t *testing.T) {
	c, st := setup(t)
	login(c, st, "pista", false)
	_, p, _ := c.do("POST", "/api/projects", map[string]any{"name": "Telephely", "status": "Tervben"})
	pid := int64(p["id"].(float64))
	if p["status"] != "Tervben" {
		t.Fatalf("create status = %v", p["status"])
	}

	code, m, _ := c.do("POST", "/api/warehouse", map[string]any{"text": "10db ds18b20, 5m kábel", "date": "2026-12-01", "note": "beszerzés"})
	if code != 201 || m["created"].(float64) != 2 {
		t.Fatalf("warehouse in = %d %v", code, m)
	}
	_, _, raw := c.do("GET", "/api/warehouse", nil)
	var bal []map[string]any
	json.Unmarshal(raw, &bal)
	if len(bal) != 2 {
		t.Fatalf("balance rows = %d %s", len(bal), raw)
	}

	code, m, _ = c.do("POST", "/api/warehouse", map[string]any{
		"text": "3db ds18b20", "date": "2026-12-02", "project_id": pid, "note": "kiadás projektre",
	})
	if code != 201 {
		t.Fatalf("issue = %d %v", code, m)
	}
	_, _, raw = c.do("GET", "/api/warehouse", nil)
	json.Unmarshal(raw, &bal)
	found := false
	for _, r := range bal {
		if r["material"] == "ds18b20" {
			found = true
			if r["qty"].(float64) != 7 {
				t.Errorf("warehouse left = %v", r)
			}
		}
	}
	if !found {
		t.Fatal("ds18b20 missing from warehouse")
	}
	_, _, raw = c.do("GET", "/api/balance?project="+itoa(pid), nil)
	json.Unmarshal(raw, &bal)
	found = false
	for _, r := range bal {
		if r["material"] == "ds18b20" && r["ordered"].(float64) == 3 {
			found = true
		}
	}
	if !found {
		t.Fatalf("project order not created: %s", raw)
	}

	_, _, raw = c.do("GET", "/api/warehouse/movements", nil)
	var mvs []map[string]any
	json.Unmarshal(raw, &mvs)
	if len(mvs) < 3 {
		t.Fatalf("movements = %d", len(mvs))
	}
}

var xlsxSheetNameRE = regexp.MustCompile(`<sheet name="([^"]+)"`)

func xlsxSheetNames(t *testing.T, data []byte) []string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if f.Name != "xl/workbook.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		buf.ReadFrom(rc)
		rc.Close()
		var names []string
		for _, m := range xlsxSheetNameRE.FindAllSubmatch(buf.Bytes(), -1) {
			names = append(names, string(m[1]))
		}
		return names
	}
	t.Fatal("workbook.xml missing")
	return nil
}
