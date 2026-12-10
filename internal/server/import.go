package server

import (
	"errors"
	"net/http"

	"enermen-munkalap/internal/importer"
	"enermen-munkalap/internal/store"
)

var errDryRun = errors.New("dry run")

type importProject struct {
	Name       string   `json:"name"`
	Status     string   `json:"status"`
	New        bool     `json:"new"`
	Similar    string   `json:"similar"`
	Rows       int      `json:"rows"`
	Imported   int      `json:"imported"`
	Duplicates int      `json:"duplicates"`
	Warnings   []string `json:"warnings"`
}

type importStats struct {
	Projects     int `json:"projects"`
	NewProjects  int `json:"new_projects"`
	Entries      int `json:"entries"`
	Duplicates   int `json:"duplicates"`
	WithOvertime int `json:"with_overtime"`
	WithTools    int `json:"with_tools"`
	WithMaterial int `json:"with_materials_text"`
	Structured   int `json:"structured_materials"`
	Skipped      int `json:"skipped"`
	Warnings     int `json:"warnings"`
}

type importReport struct {
	DryRun   bool               `json:"dry_run"`
	Stats    importStats        `json:"stats"`
	Projects []importProject    `json:"projects"`
	Skipped  []importer.Skipped `json:"skipped"`
	Warnings []string           `json:"warnings"`
}

// handleImport reads the historical sheet (TSV or the app's own CSV export).
// It is idempotent: an entry with the same project, date and description for
// the same person is reported as a duplicate and not inserted again.
func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text                string `json:"text"`
		DryRun              bool   `json:"dry_run"`
		StructuredMaterials bool   `json:"structured_materials"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	if !decodeNoLimit(w, r, &in) {
		return
	}
	u, err := s.targetUser(r)
	if err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	plan, err := importer.Parse(in.Text, importer.Options{StructuredMaterials: in.StructuredMaterials})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	rep := importReport{DryRun: in.DryRun, Projects: []importProject{}, Skipped: plan.Skipped, Warnings: plan.Warnings}
	rep.Stats.Skipped = len(plan.Skipped)

	err = s.st.Tx(r.Context(), func(tx *storeTx) error {
		for _, p := range plan.Projects {
			ip := importProject{Name: p.Name, Status: p.Status, Rows: len(p.Entries), Warnings: []string{}}
			var pid int64
			m, err := s.st.MatchProject(tx, p.Name)
			if err != nil {
				return err
			}
			switch {
			case m != nil && m.Exact:
				pid = m.ProjectID
				if _, err := tx.Exec(`UPDATE projects SET
					status = CASE WHEN status='' THEN ? ELSE status END,
					materials_note = CASE WHEN materials_note='' THEN ? ELSE materials_note END,
					tools = CASE WHEN tools='' THEN ? ELSE tools END WHERE id=?`, p.Status, p.MaterialsNote, p.Tools, pid); err != nil {
					return err
				}
			default:
				if m != nil {
					ip.Similar = m.Name
				}
				np, err := store.CreateProject(tx, p.Name, "", "", p.Status)
				if err != nil {
					return err
				}
				pid = np.ID
				ip.New = true
				rep.Stats.NewProjects++
				if _, err := tx.Exec("UPDATE projects SET status=?, materials_note=?, tools=? WHERE id=?", p.Status, p.MaterialsNote, p.Tools, pid); err != nil {
					return err
				}
			}
			for _, e := range p.Entries {
				for _, wmsg := range e.Warnings {
					ip.Warnings = append(ip.Warnings, e.Date+" ("+itoa(int64(e.Row))+". sor): "+wmsg)
				}
				var n int
				if err := tx.QueryRow("SELECT COUNT(*) FROM entries WHERE author_id=? AND project_id=? AND date=? AND description=?",
					u.ID, pid, e.Date, e.Description).Scan(&n); err != nil {
					return err
				}
				if n > 0 {
					ip.Duplicates++
					rep.Stats.Duplicates++
					continue
				}
				uses := make([]store.MaterialUse, 0, len(e.Materials))
				for _, m := range e.Materials {
					uses = append(uses, store.MaterialUse{Name: m.Name, Qty: m.Qty, Unit: m.Unit})
				}
				if _, err := store.InsertEntry(tx, store.EntryInput{
					AuthorID: u.ID, ProjectID: pid, Date: e.Date, Description: e.Description, OvertimeMin: e.OvertimeMin,
					SiteLine: p.Name, RawBlock: e.Raw, Materials: uses, MaterialsText: e.MaterialsText, Tools: e.Tools,
				}); err != nil {
					return err
				}
				ip.Imported++
				rep.Stats.Entries++
				if e.OvertimeMin != nil {
					rep.Stats.WithOvertime++
				}
				if e.Tools != "" {
					rep.Stats.WithTools++
				}
				if e.MaterialsText != "" {
					rep.Stats.WithMaterial++
				}
				if len(uses) > 0 {
					rep.Stats.Structured++
				}
			}
			rep.Stats.Warnings += len(ip.Warnings)
			rep.Projects = append(rep.Projects, ip)
		}
		rep.Stats.Projects = len(rep.Projects)
		if in.DryRun {
			return errDryRun
		}
		return nil
	})
	if err != nil && !errors.Is(err, errDryRun) {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}
