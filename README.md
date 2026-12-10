# Enermen munkalap

Browser-based work log for Enermen Kft.: paste a day of work in Hungarian, get it parsed into project blocks, track materials per project, compute overtime, and export to Excel in the layout of the real work sheet.

Single Go binary, SQLite file, no external services. The UI is Hungarian only. Documentation is in English.

## Run

Requirements: Go 1.22+ (nothing else, the SQLite driver is pure Go, no CGO).

```bash
go build -o bin/enermen-munkalap .

# first start: create the first admin through env vars (only used while there are no users)
ENERMEN_ADMIN_USER=pista ENERMEN_ADMIN_PASSWORD='change-me-please' ./bin/enermen-munkalap serve
# open http://127.0.0.1:8080
```

More users: log in as admin, Beállítások, Felhasználók. Or from the command line:

```bash
ENERMEN_PASSWORD='secret123' ./bin/enermen-munkalap adduser -user geza -name "Kis Géza"     # add -admin for admins
./bin/enermen-munkalap passwd -user geza            # reads the password from stdin
./bin/enermen-munkalap backup -to /var/backups/munkalap-$(date +%F).db
```

| Env var | Default | Meaning |
|---|---|---|
| `ENERMEN_DB` | `data/munkalap.db` | SQLite file (WAL mode) |
| `ENERMEN_ADDR` | `127.0.0.1:8080` | listen address |
| `ENERMEN_TZ` | `Europe/Budapest` | time zone for dates, weekends, punches |
| `ENERMEN_SECURE_COOKIE` | off | set to `1` behind HTTPS so the session cookie is `Secure` |
| `ENERMEN_ADMIN_USER`, `ENERMEN_ADMIN_PASSWORD` | unset | bootstrap admin, used only when the user table is empty |
| `ENERMEN_GOOGLE_CREDENTIALS_FILE` | unset | path to Google service-account JSON (Sheets push); never commit the file |
| `ENERMEN_GOOGLE_SHEET_ID` | unset | target spreadsheet ID |
| `ENERMEN_GOOGLE_SHEET_GID` | `1515227055` | tab gid inside the spreadsheet |

Tests: `go vet ./... && go test ./...`

### Deploy on a small VPS

1. Build on the server or cross-compile: `GOOS=linux GOARCH=amd64 go build -o enermen-munkalap .`
2. Run it as a systemd service bound to `127.0.0.1:8080` with `ENERMEN_SECURE_COOKIE=1`, a dedicated user, and `ENERMEN_DB=/var/lib/enermen/munkalap.db`.
3. Put a TLS reverse proxy in front, e.g. Caddy: `munkalap.example.hu { reverse_proxy 127.0.0.1:8080 }`.
4. Schedule `backup -to ...` (it uses `VACUUM INTO`, safe while running) and copy the file off the machine.

The app sets `HttpOnly` + `SameSite=Lax` session cookies (only a SHA-256 of the token is stored, 30 day lifetime), checks the `Origin` header on all mutating requests, throttles logins (5 failures lock the IP+user pair for a minute), and ships a strict CSP (no inline scripts).

## Entering a day

Paste any number of site blocks. `de.` / `du.` are optional labels.

```
Somossy Gábor Németh András u.20
2026.12.02. de. Projekt átadása, végső simítások, kazán nyitószelep beállítása.

Tiszaparti Apartman
2026.12.02. du. Vezérlés állapotának felmérése, hibák keresése
túlóra 4

anyag: 3db ds18b20
```

Rules (deterministic, no LLM involved):

- A **site line** is a text line directly followed (blank lines skipped) by a **date line** `yyyy.mm.dd.` (also `-`, `/`; optional `de.`/`du.`; then the description). A date line without a site line inherits the previous block's site.
- `túlóra N` or `túlóra N óra` attaches to the block above, also after a blank line. Decimal comma is fine.
- `eszköz: akkus fúró, létra` (also `eszközök:`, `eszközlista:`) attaches free-text tools to the block above. It is not material stock.
- `anyag: 3db ds18b20, 5m kábel` attaches to the block above. Units are normalised (`db`, `m`, `kg`, ...). A missing unit means `db` with a warning, a missing quantity skips the item with a warning.
- No dates at all: blank-line separated groups, first line is the site, the date picker value is used.
- Rows pasted from Excel (tab separated: date, work, materials, `1,5 óra`, tools) and the pasted header row are understood.
- The preview shows every block before saving: project match (exact alias, fuzzy match flagged for confirmation, or "new project"), editable fields, material balance after this use, and the day's overtime result. Ctrl+Enter saves. Saving teaches the site line as an alias of the chosen project.

## Materials

Per project the app derives `balance = ordered − used` per (material, unit). Orders are entered on the Anyag tab (`10db ds18b20, 5m kábel`, or the quick form `rendelés: Projekt: 10db x`). An `anyag:` use is always saved, but flagged when it has no order (`nincs rendelés`), exceeds stock (`nincs fedezet`) or uses another unit (`mértékegység eltérés`).

## Overtime

Resolved per person and day, first match wins:

1. Manual overtime (UI day override, else the sum of `túlóra` in the entries). Always wins, fully trusted.
2. Manual daily hours (UI). Fully trusted; overtime is computed from the hours as typed, no rest is added.
3. Punches (Munkaidő tab; per-user setting): start / pause / continue / stop timestamps. Open punches never invent a duration; the day is flagged as unresolved.
4. Otherwise a weekend or holiday says "hours needed" and a workday says "no data".

Rules: a normal day is 8 hours. Weekends and public holidays count entirely as overtime (holidays treated like weekends, still an open assumption). Required rest: 5 minutes per completed 2 hours, up to 20 minutes at 8 hours; 20 minutes through 9 hours; 45 minutes above 9 hours. Pause/continue pairs count as rest taken. Missing rest becomes overtime on workdays only when punches measured the day. Fixed Hungarian holidays and Easter-based ones are built in; admins add moved working days and bridge days by hand.

## Export

Month tab: Excel (`/api/export.xlsx`) and CSV (`/api/export.csv`), filtered by `month=YYYY-MM` or `from`/`to`, `user=me|all|<id>`, `project=<id>`.

The first sheet follows the real work sheet: columns **Dátum | Elvégzett munka | Anyagok | Túlóra | ESZKÖZLISTA**. Each project starts with a header row (project name, status, ordered materials or the imported materials note, project tools), followed by its dated rows, and a blank row. Overtime sits on the first row of the person-day (`1,5 óra`), or on the entry itself when it was typed per block. With `user=all` a sixth column **Munkatárs** is added. Extra sheets: *Napi összesítő* (per-day hours, overtime, rest, calculation basis and explanation) and *Anyagmérleg*.

CSV: UTF-8 with BOM, `;` separated. `kind=days` gives the day summary, `kind=flat` a flat entry table.

### Google Sheets push

When `ENERMEN_GOOGLE_CREDENTIALS_FILE` and `ENERMEN_GOOGLE_SHEET_ID` are set, the **Hónap** tab shows **Frissítés Google Táblázatba**. It replaces columns A–E of the configured tab (default gid `1515227055`) with the same five-column historical layout as the CSV munkalap export (no Munkatárs column). After saving a Napló entry you can optionally confirm a push for that month. Share the spreadsheet with the service-account email as Editor. Droplet setup: see the project doc `docs/work-log/google-sheets-sync.md`. The JSON key must never be committed.

## Import of the old Excel

Import tab (or `POST /api/import` with `{text, dry_run, structured_materials}`). Paste the sheet or upload a TSV/CSV file; the export of this app (`;` CSV with BOM) re-imports too. A dry run shows what would happen and saves nothing; only then confirm.

Reading rules (deterministic, nothing is guessed silently):

- A row whose first cell is not a date is a **project header**: project name, status (free text, e.g. `kész`), project-level materials text, tools. Projects are matched by exact alias, otherwise created (a similar existing project is only mentioned).
- A row with a date (`2026.04.01`, `2026.04.01.`) is an **entry**: description, materials text, overtime, tools. A `Projektnév - ` prefix of the description is stripped when it matches the current project.
- A row with only the ESZKÖZLISTA cell filled extends the previous entry's tools (or the project's tools if no entry exists yet).
- Overtime cells: `1,5 óra`, `2 óra`, `30 perc`, `1 óra 15 perc`, `4ó`, `szombat 2,5ó`, a bare `1,5` (hours, with a note). A leading `-` or `--` means time taken off (negative overtime is kept as typed). Hours-only cells found in the **Anyagok** column (`4ó`) are read as overtime when the Túlóra cell is empty, with a warning. `-` means empty.
- The Anyagok text is stored **verbatim** and exported back unchanged. With the option "structured materials" cells that read fully as `qty [unit] name` (no further numbers in the name, e.g. `1 slim relé`) are also stored as material uses, all-or-nothing per cell; default is off because historical sheets have no orders and would flood the balance with `nincs rendelés` flags.
- Skipped with the raw row shown: month-only dates (`2026.10`), dated rows with nothing in them, rows with no date and no project (`Csaba u + szaladgálás`), invalid dates, and overtime written on a project header row (no day to attach it to).
- A date that breaks the ascending order of its neighbours is flagged (typically a typo like 2026 for 2025); it is imported as typed.
- Re-importing is safe: an entry with the same person, project, date and description is counted as a duplicate and skipped. Admins can import for another user with `?user_id=`.

The user's real sheet is not part of the repo. `ENERMEN_REAL_TSV=/path/sheet.tsv go test -v -run TestRealSheet ./internal/importer` prints the plan summary for it.

## LLM fallback

Parsing and import are deterministic and need no LLM. A Cursor-routed LLM is **not** available as an API for a self-hosted server, so a server-side fallback would need either (a) nothing: keep the warnings and fix by hand, optionally with a Cursor Agent run by the user on a pasted text, or (b) an external LLM API with a key stored on the VPS (for example OpenAI). Option (b) is deferred as an optional later add-on; it would only propose a structured block for the preview, never save by itself.

## Napló and Projektek UI

**Napló** is a simple day form: today's date, project search/add, shared project status
(`Tervben` | `Megrendelve` | `Kivitelezés alatt` | `Kész` plus free text), work-type chips
(`Beszerelés` / `Beüzemelés` / `Javítás` / `Egyéb`) that fill an empty description, and
**Elvégzett munka** with optional Web Speech API dictation (`hu-HU`). Multi-block paste stays
under an advanced disclosure.

**Projektek** merges the old Anyag, Projektek and Import tabs, and adds **Raktár** (company
warehouse stock). Issuing stock to a project subtracts from the warehouse and creates a
project material order. Project status is the same field edited from Napló.

## Layout

```
main.go                    commands: serve, adduser, passwd, backup
internal/parser            Hungarian block parser, materials, duration cells, folding/matching helpers
internal/importer          real-sheet (TSV/CSV) import plan
internal/overtime          rest rules, punch pairing, holidays, day resolution
internal/store             SQLite schema and queries (incl. warehouse_movements)
internal/server            HTTP API, auth, export, warehouse, Google Sheets push
internal/gsheets           Google Sheets service-account client
internal/xlsx              minimal dependency-free .xlsx writer
web/static                 UI (index.html, app.js, style.css, logo), embedded in the binary
```

## Not done yet

- LLM fallback for blocks the parser cannot read (see above; the parser is deterministic and warns instead).
- Confirmation of the open assumptions: holidays as weekends, bridge/moved days, Dec 24.
- Brand-template styling beyond the built-in colours. Reading `.xlsx` files directly (paste or save as TSV/CSV for now).
- Password reset by e-mail; admin recovery is via `passwd` on the server.
