package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lex/internal/store"
)

func TestMain(m *testing.M) {
	store.UseMinPasswordCostForTests()
	if os.Getenv("LEX_TEST_SERVER") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// -reset-password sets a new password for one account from stdin and signs
// out its devices; it refuses a running server, a missing database, an
// unknown account (listing the real ones) and a password that's too short.
func TestResetPassword(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	admin, _ := st.CreateInitialAdmin("admin", "old-password-123")
	bob, _ := st.CreateUser("bob", "bob-password-123", false)
	st.CreateToken(admin.ID, "Phone", "127.0.0.1")
	st.CreateToken(admin.ID, "Laptop", "127.0.0.1")
	bobTok, _ := st.CreateToken(bob.ID, "TV", "127.0.0.1")
	st.Close()

	const stopped = "127.0.0.1:1" // nothing answers there
	run := func(addr, dataDir, name, input string) (int, string, string) {
		t.Helper()
		in := filepath.Join(t.TempDir(), "stdin")
		os.WriteFile(in, []byte(input), 0o600)
		f, err := os.Open(in)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		var out, errOut bytes.Buffer
		code := resetPassword(addr, dataDir, name, f, &out, &errOut)
		return code, out.String(), errOut.String()
	}
	check := func(name, password string, ok bool) {
		t.Helper()
		st, err := store.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		if _, err := st.Authenticate(name, password); (err == nil) != ok {
			t.Fatalf("sign in as %s with %q: %v, want ok=%v", name, password, err, ok)
		}
	}

	running := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer running.Close()
	if code, _, msg := run(running.Listener.Addr().String(), dir, "admin", "new-password-456\n"); code != 1 || !strings.Contains(msg, "stop it first") {
		t.Fatalf("running server: %d %q", code, msg)
	}

	empty := t.TempDir()
	if code, _, msg := run(stopped, empty, "admin", "new-password-456\n"); code != 1 || !strings.Contains(msg, "no Lex database") {
		t.Fatalf("missing database: %d %q", code, msg)
	}
	if _, err := os.Stat(filepath.Join(empty, "lex.db")); err == nil {
		t.Fatal("created a database in the wrong folder")
	}

	if code, _, msg := run(stopped, dir, "carol", "new-password-456\n"); code != 1 || !strings.Contains(msg, "admin (admin), bob") {
		t.Fatalf("unknown account: %d %q, want the accounts listed", code, msg)
	}
	if code, _, msg := run(stopped, dir, "admin", "short\n"); code != 1 || !strings.Contains(msg, "12 and 72") {
		t.Fatalf("short password: %d %q", code, msg)
	}
	if code, _, msg := run(stopped, dir, "admin", ""); code != 1 || !strings.Contains(msg, "no password") {
		t.Fatalf("empty stdin: %d %q", code, msg)
	}
	check("admin", "old-password-123", true)

	// The line ending is dropped; spaces inside are kept.
	code, out, msg := run(stopped, dir, "admin", "new password 456\r\n")
	if code != 0 || out != "password for admin changed; signed out 2 devices\n" {
		t.Fatalf("reset: %d %q %q", code, out, msg)
	}
	check("admin", "old-password-123", false)
	check("admin", "new password 456", true)

	st, _ = store.Open(dir)
	defer st.Close()
	if toks, _ := st.UserTokens(admin.ID); len(toks) != 0 {
		t.Fatalf("admin still signed in on %d devices", len(toks))
	}
	if u, err := st.TokenUser(bobTok); err != nil || u.ID != bob.ID {
		t.Fatal("another account's device was signed out")
	}
}
