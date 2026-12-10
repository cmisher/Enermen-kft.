// Package gsheets pushes the munkalap 5-column layout to a Google Spreadsheet
// using a service-account JSON key (no OAuth browser flow).
package gsheets

import (
	"context"
	"fmt"
	"os"
	"strings"

	"golang.org/x/oauth2/google"
	"google.golang.org/api/option"
	"google.golang.org/api/sheets/v4"
)

// Syncer replaces the values of the configured sheet tab.
type Syncer interface {
	ReplaceValues(ctx context.Context, rows [][]string) error
}

// Config selects the spreadsheet and the tab (by numeric gid from the sheet URL).
type Config struct {
	CredentialsFile string
	SpreadsheetID   string
	SheetGID        int64
}

// Client talks to the Google Sheets API v4.
type Client struct {
	srv           *sheets.Service
	spreadsheetID string
	sheetGID      int64
	title         string // cached tab title for the gid
}

// New builds a Client from a service-account JSON file path.
func New(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.CredentialsFile == "" {
		return nil, fmt.Errorf("üres credentials fájl")
	}
	if cfg.SpreadsheetID == "" {
		return nil, fmt.Errorf("üres spreadsheet ID")
	}
	if cfg.SheetGID == 0 {
		return nil, fmt.Errorf("üres sheet gid")
	}
	key, err := os.ReadFile(cfg.CredentialsFile)
	if err != nil {
		return nil, fmt.Errorf("credentials fájl: %w", err)
	}
	jwt, err := google.JWTConfigFromJSON(key, sheets.SpreadsheetsScope)
	if err != nil {
		return nil, fmt.Errorf("credentials JSON: %w", err)
	}
	srv, err := sheets.NewService(ctx, option.WithHTTPClient(jwt.Client(ctx)))
	if err != nil {
		return nil, fmt.Errorf("Sheets kliens: %w", err)
	}
	return &Client{srv: srv, spreadsheetID: cfg.SpreadsheetID, sheetGID: cfg.SheetGID}, nil
}

// ReplaceValues clears columns A–E of the target tab and writes rows starting at A1.
// Each row is padded or truncated to five cells (historical munkalap layout).
func (c *Client) ReplaceValues(ctx context.Context, rows [][]string) error {
	title, err := c.resolveTitle(ctx)
	if err != nil {
		return err
	}
	quoted := quoteTitle(title)
	clearRange := quoted + "!A:E"
	if _, err := c.srv.Spreadsheets.Values.Clear(c.spreadsheetID, clearRange, &sheets.ClearValuesRequest{}).Context(ctx).Do(); err != nil {
		return fmt.Errorf("táblázat törlése: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	values := make([][]interface{}, len(rows))
	for i, row := range rows {
		cells := make([]interface{}, 5)
		for j := 0; j < 5; j++ {
			if j < len(row) {
				cells[j] = row[j]
			} else {
				cells[j] = ""
			}
		}
		values[i] = cells
	}
	vr := &sheets.ValueRange{Values: values}
	if _, err := c.srv.Spreadsheets.Values.Update(c.spreadsheetID, quoted+"!A1", vr).
		ValueInputOption("RAW").Context(ctx).Do(); err != nil {
		return fmt.Errorf("táblázat írása: %w", err)
	}
	return nil
}

func (c *Client) resolveTitle(ctx context.Context) (string, error) {
	if c.title != "" {
		return c.title, nil
	}
	ss, err := c.srv.Spreadsheets.Get(c.spreadsheetID).Fields("sheets.properties").Context(ctx).Do()
	if err != nil {
		return "", fmt.Errorf("táblázat lekérdezése: %w", err)
	}
	for _, sh := range ss.Sheets {
		if sh.Properties != nil && sh.Properties.SheetId == c.sheetGID {
			c.title = sh.Properties.Title
			return c.title, nil
		}
	}
	return "", fmt.Errorf("nem található lap gid=%d a táblázatban", c.sheetGID)
}

func quoteTitle(title string) string {
	return "'" + strings.ReplaceAll(title, "'", "''") + "'"
}

// MemorySyncer records the last ReplaceValues call (for tests).
type MemorySyncer struct {
	Rows [][]string
	Err  error
}

func (m *MemorySyncer) ReplaceValues(_ context.Context, rows [][]string) error {
	if m.Err != nil {
		return m.Err
	}
	cp := make([][]string, len(rows))
	for i, r := range rows {
		cp[i] = append([]string(nil), r...)
	}
	m.Rows = cp
	return nil
}
