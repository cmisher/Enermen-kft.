package store

import (
	"database/sql"
	"errors"
	"strings"

	"enermen-munkalap/internal/parser"
)

type Project struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Client  string `json:"client"`
	Address string `json:"address"`
	Status  string `json:"status"`
	// MaterialsNote and Tools are free text from the project header row of the sheet.
	MaterialsNote string   `json:"materials_note"`
	Tools         string   `json:"tools"`
	Aliases       []string `json:"aliases"`
}

// CreateProject creates a project and registers its name as an alias.
func CreateProject(q Querier, name, client, address, status string) (*Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("a projekt neve kötelező")
	}
	var exists int
	if err := q.QueryRow("SELECT COUNT(*) FROM project_aliases WHERE alias_key=?", parser.Key(name)).Scan(&exists); err == nil && exists > 0 {
		return nil, errors.New("már van ilyen nevű vagy aliasú projekt")
	}
	status = strings.TrimSpace(status)
	res, err := q.Exec("INSERT INTO projects(name, client, address, status, created_at) VALUES(?,?,?,?,?)", name, strings.TrimSpace(client), strings.TrimSpace(address), status, now())
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	AddAlias(q, id, name)
	return &Project{ID: id, Name: name, Client: client, Address: address, Status: status, Aliases: []string{name}}, nil
}

// AddAlias registers an alias; an alias already used by any project is ignored.
func AddAlias(q Querier, projectID int64, alias string) {
	alias = strings.TrimSpace(alias)
	key := parser.Key(alias)
	if key == "" {
		return
	}
	q.Exec("INSERT OR IGNORE INTO project_aliases(project_id, alias, alias_key) VALUES(?,?,?)", projectID, alias, key)
}

func (s *Store) ListProjects() ([]Project, error) {
	rows, err := s.DB.Query("SELECT id, name, client, address, status, materials_note, tools FROM projects ORDER BY name COLLATE NOCASE")
	if err != nil {
		return nil, err
	}
	out := []Project{}
	idx := map[int64]int{}
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Name, &p.Client, &p.Address, &p.Status, &p.MaterialsNote, &p.Tools); err != nil {
			rows.Close()
			return nil, err
		}
		p.Aliases = []string{}
		idx[p.ID] = len(out)
		out = append(out, p)
	}
	rows.Close()
	ar, err := s.DB.Query("SELECT project_id, alias FROM project_aliases ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer ar.Close()
	for ar.Next() {
		var pid int64
		var a string
		if err := ar.Scan(&pid, &a); err != nil {
			return nil, err
		}
		if i, ok := idx[pid]; ok {
			out[i].Aliases = append(out[i].Aliases, a)
		}
	}
	return out, ar.Err()
}

func (s *Store) ProjectByID(id int64) (*Project, error) {
	var p Project
	err := s.DB.QueryRow("SELECT id, name, client, address, status, materials_note, tools FROM projects WHERE id=?", id).Scan(&p.ID, &p.Name, &p.Client, &p.Address, &p.Status, &p.MaterialsNote, &p.Tools)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &p, err
}

// UpdateProject replaces name, client, address, status, the free-text header fields and the alias list.
func (s *Store) UpdateProject(id int64, name, client, address, status, materialsNote, tools string, aliases []string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("a projekt neve kötelező")
	}
	if _, err := s.ProjectByID(id); err != nil {
		return err
	}
	res, err := s.DB.Exec("UPDATE projects SET name=?, client=?, address=?, status=?, materials_note=?, tools=? WHERE id=?", name, strings.TrimSpace(client), strings.TrimSpace(address), strings.TrimSpace(status), strings.TrimSpace(materialsNote), strings.TrimSpace(tools), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := s.DB.Exec("DELETE FROM project_aliases WHERE project_id=?", id); err != nil {
		return err
	}
	AddAlias(s.DB, id, name)
	for _, a := range aliases {
		AddAlias(s.DB, id, a)
	}
	return nil
}

// ProjectMatch is the result of resolving a site line to a project.
type ProjectMatch struct {
	ProjectID int64   `json:"project_id"`
	Name      string  `json:"name"`
	Score     float64 `json:"score"`
	Exact     bool    `json:"exact"`
}

// MatchProject resolves a site line via aliases: exact alias first, then the
// best fuzzy alias at or above 0.6. It returns nil when nothing fits.
func (s *Store) MatchProject(q Querier, site string) (*ProjectMatch, error) {
	key := parser.Key(site)
	if key == "" {
		return nil, nil
	}
	var m ProjectMatch
	err := q.QueryRow(`SELECT p.id, p.name FROM project_aliases a JOIN projects p ON p.id=a.project_id WHERE a.alias_key=?`, key).Scan(&m.ProjectID, &m.Name)
	if err == nil {
		m.Score, m.Exact = 1, true
		return &m, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	rows, err := q.Query(`SELECT p.id, p.name, a.alias FROM project_aliases a JOIN projects p ON p.id=a.project_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var best *ProjectMatch
	for rows.Next() {
		var id int64
		var name, alias string
		if err := rows.Scan(&id, &name, &alias); err != nil {
			return nil, err
		}
		sc := parser.TokenScore(site, alias)
		if sc >= 0.6 && (best == nil || sc > best.Score) {
			best = &ProjectMatch{ProjectID: id, Name: name, Score: sc}
		}
	}
	return best, rows.Err()
}
