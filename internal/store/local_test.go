package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalAdminToken(t *testing.T) {
	empty := t.TempDir()
	if _, err := LocalAdminToken(empty); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("no database: %v", err)
	}
	if _, err := os.Stat(filepath.Join(empty, "lex.db")); !os.IsNotExist(err) {
		t.Fatal("created a database")
	}
	dir := t.TempDir()
	st, err := Open(dir) // stays open, like a running server
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := LocalAdminToken(dir); !errors.Is(err, ErrNoAdmin) {
		t.Fatalf("no users: %v", err)
	}
	if _, err := st.CreateInitialAdmin("admin", "a-long-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser("viewer", "a-long-password", false); err != nil {
		t.Fatal(err)
	}
	token, err := LocalAdminToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	u, err := st.TokenUser(token)
	if err != nil || u.Name != "admin" || !u.IsAdmin {
		t.Fatalf("signed in as %+v, %v", u, err)
	}
	if err := st.DeleteToken(token); err != nil {
		t.Fatal(err)
	}
	if _, err := st.TokenUser(token); err == nil {
		t.Fatal("token still works after sign-out")
	}
}
