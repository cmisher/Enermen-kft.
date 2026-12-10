package server

import (
	"context"
	"fmt"
	"net/http"

	"enermen-munkalap/internal/gsheets"
)

const defaultSheetGID int64 = 1515227055

// sheetsRows builds the historical 5-column munkalap layout for the same
// filters as the Excel/CSV export (always without the Munkatárs column).
func (s *Server) sheetsRows(r *http.Request) ([][]string, string, int, error) {
	p, status, err := s.exportData(r)
	if err != nil {
		return nil, "", status, err
	}
	sh, err := s.layoutSheet(p.days, false, p.project)
	if err != nil {
		return nil, "", http.StatusInternalServerError, err
	}
	rows := sheetText(sh)
	for i, row := range rows {
		if len(row) > 5 {
			rows[i] = row[:5]
		}
	}
	return rows, p.label, 0, nil
}

func (s *Server) sheetsConfigured() bool {
	return s.cfg.GoogleCredentialsFile != "" && s.cfg.GoogleSheetID != ""
}

func (s *Server) getSheetSync(ctx context.Context) (gsheets.Syncer, error) {
	if s.cfg.SheetSync != nil {
		return s.cfg.SheetSync, nil
	}
	if !s.sheetsConfigured() {
		return nil, fmt.Errorf("Google Táblázat nincs beállítva (ENERMEN_GOOGLE_CREDENTIALS_FILE / ENERMEN_GOOGLE_SHEET_ID)")
	}
	s.sheetMu.Lock()
	defer s.sheetMu.Unlock()
	if s.sheetSync != nil {
		return s.sheetSync, nil
	}
	gid := s.cfg.GoogleSheetGID
	if gid == 0 {
		gid = defaultSheetGID
	}
	cli, err := gsheets.New(ctx, gsheets.Config{
		CredentialsFile: s.cfg.GoogleCredentialsFile,
		SpreadsheetID:   s.cfg.GoogleSheetID,
		SheetGID:        gid,
	})
	if err != nil {
		return nil, err
	}
	s.sheetSync = cli
	return cli, nil
}

func (s *Server) handleSheetsStatus(w http.ResponseWriter, r *http.Request) {
	gid := int64(0)
	configured := s.sheetsConfigured() || s.cfg.SheetSync != nil
	if configured {
		gid = s.cfg.GoogleSheetGID
		if gid == 0 {
			gid = defaultSheetGID
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured": configured,
		"sheet_id":   s.cfg.GoogleSheetID,
		"sheet_gid":  gid,
	})
}

func (s *Server) handleSheetsPush(w http.ResponseWriter, r *http.Request) {
	syncer, err := s.getSheetSync(r.Context())
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	rows, label, status, err := s.sheetsRows(r)
	if err != nil {
		writeErr(w, status, err.Error())
		return
	}
	if err := syncer.ReplaceValues(r.Context(), rows); err != nil {
		writeErr(w, http.StatusBadGateway, "Google Táblázat frissítése sikertelen: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"rows":  len(rows),
		"label": label,
	})
}
