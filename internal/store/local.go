package store

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
)

// ErrNoAdmin means the database has no administrator yet.
var ErrNoAdmin = errors.New("no administrator yet")

// LocalAdminToken signs the command line in as the first administrator by
// adding a session straight to the database in dataDir. Being able to write
// that file already means full control (see -reset-password), so it asks for
// nothing else. Lex may be running: unlike Open, this never creates or
// migrates anything. Delete the token (sign out) when done.
func LocalAdminToken(dataDir string) (string, error) {
	path := filepath.Join(dataDir, "lex.db")
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String()+"?mode=rw&_pragma=busy_timeout(10000)&_pragma=foreign_keys(ON)")
	if err != nil {
		return "", err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var id int64
	err = db.QueryRow(`SELECT id FROM users WHERE is_admin<>0 ORDER BY id LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoAdmin
	}
	if err != nil {
		return "", err
	}
	return (&Store{db: db}).CreateToken(id, "Lex command line", "127.0.0.1")
}
