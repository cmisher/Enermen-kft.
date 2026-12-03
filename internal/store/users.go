package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID             int64  `json:"id"`
	Username       string `json:"username"`
	DisplayName    string `json:"display_name"`
	IsAdmin        bool   `json:"is_admin"`
	PunchesEnabled bool   `json:"punches_enabled"`
	Active         bool   `json:"active"`
	passwordHash   string
}

const userCols = "id, username, display_name, is_admin, punches_enabled, active, password_hash"

func scanUser(sc interface{ Scan(...any) error }) (*User, error) {
	var u User
	var admin, punches, active int
	if err := sc.Scan(&u.ID, &u.Username, &u.DisplayName, &admin, &punches, &active, &u.passwordHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	u.IsAdmin, u.PunchesEnabled, u.Active = admin == 1, punches == 1, active == 1
	return &u, nil
}

func (s *Store) CountUsers() (int, error) {
	var n int
	err := s.DB.QueryRow("SELECT COUNT(*) FROM users").Scan(&n)
	return n, err
}

var ErrUsernameTaken = errors.New("a felhasználónév már foglalt")

// CreateUser stores a user with a bcrypt-hashed password.
func (s *Store) CreateUser(username, displayName, password string, admin bool) (*User, error) {
	username = strings.TrimSpace(username)
	displayName = strings.TrimSpace(displayName)
	if username == "" {
		return nil, errors.New("a felhasználónév kötelező")
	}
	if displayName == "" {
		displayName = username
	}
	if len(password) < 8 {
		return nil, errors.New("a jelszó legalább 8 karakter legyen")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	res, err := s.DB.Exec(`INSERT INTO users(username, display_name, password_hash, is_admin, created_at) VALUES(?,?,?,?,?)`,
		username, displayName, string(hash), b2i(admin), now())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrUsernameTaken
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.UserByID(id)
}

func (s *Store) SetPassword(username, password string) error {
	if len(password) < 8 {
		return errors.New("a jelszó legalább 8 karakter legyen")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	res, err := s.DB.Exec("UPDATE users SET password_hash=? WHERE username=?", string(hash), username)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.DB.Exec("DELETE FROM sessions WHERE user_id=(SELECT id FROM users WHERE username=?)", username)
	return nil
}

func (s *Store) UserByID(id int64) (*User, error) {
	return scanUser(s.DB.QueryRow("SELECT "+userCols+" FROM users WHERE id=?", id))
}

func (s *Store) ListUsers() ([]User, error) {
	rows, err := s.DB.Query("SELECT " + userCols + " FROM users ORDER BY display_name COLLATE NOCASE")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// dummyHash keeps login timing similar for unknown usernames.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("nincs-ilyen-felhasznalo"), bcrypt.DefaultCost)

// Authenticate verifies credentials; it returns ErrNotFound for any failure.
func (s *Store) Authenticate(username, password string) (*User, error) {
	u, err := scanUser(s.DB.QueryRow("SELECT "+userCols+" FROM users WHERE username=?", strings.TrimSpace(username)))
	if err != nil {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return nil, ErrNotFound
	}
	if bcrypt.CompareHashAndPassword([]byte(u.passwordHash), []byte(password)) != nil || !u.Active {
		return nil, ErrNotFound
	}
	return u, nil
}

func (s *Store) UpdateUser(id int64, displayName *string, punches *bool, admin *bool, active *bool) error {
	if displayName != nil {
		if strings.TrimSpace(*displayName) == "" {
			return errors.New("a név nem lehet üres")
		}
		if _, err := s.DB.Exec("UPDATE users SET display_name=? WHERE id=?", strings.TrimSpace(*displayName), id); err != nil {
			return err
		}
	}
	if punches != nil {
		if _, err := s.DB.Exec("UPDATE users SET punches_enabled=? WHERE id=?", b2i(*punches), id); err != nil {
			return err
		}
	}
	if admin != nil {
		if _, err := s.DB.Exec("UPDATE users SET is_admin=? WHERE id=?", b2i(*admin), id); err != nil {
			return err
		}
	}
	if active != nil {
		if _, err := s.DB.Exec("UPDATE users SET active=? WHERE id=?", b2i(*active), id); err != nil {
			return err
		}
		if !*active {
			s.DB.Exec("DELETE FROM sessions WHERE user_id=?", id)
		}
	}
	return nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

const SessionTTL = 30 * 24 * time.Hour

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// CreateSession returns a new random session token (only its hash is stored).
func (s *Store) CreateSession(userID int64) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := base64.RawURLEncoding.EncodeToString(b)
	t := time.Now()
	s.DB.Exec("DELETE FROM sessions WHERE expires_at < ?", t.Unix())
	_, err := s.DB.Exec("INSERT INTO sessions(token_hash, user_id, created_at, expires_at) VALUES(?,?,?,?)",
		hashToken(tok), userID, t.Unix(), t.Add(SessionTTL).Unix())
	return tok, err
}

func (s *Store) UserBySession(token string) (*User, error) {
	if token == "" {
		return nil, ErrNotFound
	}
	u, err := scanUser(s.DB.QueryRow(`SELECT u.id, u.username, u.display_name, u.is_admin, u.punches_enabled, u.active, u.password_hash
		FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=? AND s.expires_at>?`, hashToken(token), now()))
	if err != nil {
		return nil, err
	}
	if !u.Active {
		return nil, ErrNotFound
	}
	return u, nil
}

func (s *Store) DeleteSession(token string) {
	s.DB.Exec("DELETE FROM sessions WHERE token_hash=?", hashToken(token))
}
