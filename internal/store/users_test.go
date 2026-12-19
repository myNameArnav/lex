package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func testStore(t testing.TB) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "data ? #"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestInitialAdminIsAtomic(t *testing.T) {
	st := testStore(t)
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Go(func() { _, err := st.CreateInitialAdmin("admin", "test-password-123"); results <- err })
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, ErrSetupCompleted) {
			t.Errorf("unexpected setup error: %v", err)
		}
	}
	if n, err := st.UserCount(); err != nil || n != 1 || successes != 1 {
		t.Fatalf("users=%d successes=%d err=%v", n, successes, err)
	}
}

func TestPasswordPolicyAndRevocation(t *testing.T) {
	st := testStore(t)
	for _, password := range []string{"short", strings.Repeat("a", 73)} {
		if _, err := st.CreateUser("test", password, true); err == nil {
			t.Error("accepted invalid password")
		}
	}
	u, err := st.CreateUser("admin", "test-password-123", true)
	if err != nil {
		t.Fatal(err)
	}
	token, err := st.CreateToken(u.ID, "Test client", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetPassword(u.ID, "new-password-123"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.TokenUser(token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old session survived: %v", err)
	}
	if _, err := st.Authenticate("admin", "new-password-123"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPassword(999, "new-password-123"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user: %v", err)
	}
}

func TestLastAdminCannotBeRemovedConcurrently(t *testing.T) {
	st := testStore(t)
	for _, remove := range []bool{false, true} {
		t.Run(map[bool]string{false: "demote", true: "delete"}[remove], func(t *testing.T) {
			st.DB().Exec("DELETE FROM users")
			a, err := st.CreateUser("admin-a", "test-password-123", true)
			if err != nil {
				t.Fatal(err)
			}
			b, err := st.CreateUser("admin-b", "test-password-123", true)
			if err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			for _, id := range []int64{a.ID, b.ID} {
				wg.Go(func() {
					if remove {
						_ = st.DeleteUser(id)
					} else {
						_ = st.SetAdmin(id, false)
					}
				})
			}
			wg.Wait()
			if n, err := st.CountAdmins(); err != nil || n != 1 {
				t.Fatalf("admins=%d err=%v", n, err)
			}
		})
	}
}

func TestDatabasePermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, path := range []string{dir, filepath.Join(dir, "lex.db"), filepath.Join(dir, "lex.db-wal"), filepath.Join(dir, "lex.db-shm")} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0077 != 0 {
			t.Errorf("%s permissions=%o", filepath.Base(path), info.Mode().Perm())
		}
	}
}

// Sessions expire after 90 days unused, or 30 for one never used after the
// day it signed in. Expired ones are refused, left off the devices list and
// pruned; live ones, the requesting one included, are kept.
func TestSessionExpiryAndPrune(t *testing.T) {
	st := testStore(t)
	u, err := st.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	day := int64(86400)
	n := now()
	cases := []struct {
		name          string
		created, seen int64 // days ago
		live          bool
	}{
		{"fresh", 0, 0, true},
		{"regular, idle 89 days", 200, 89, true},
		{"regular, idle 91 days", 200, 91, false},
		{"one-day, idle 29 days", 29, 29, true},
		{"one-day, idle 31 days", 31, 31, false},
		{"used the next day, idle 60 days", 62, 60, true},
	}
	toks := make([]string, len(cases))
	for i, c := range cases {
		tok, err := st.CreateToken(u.ID, c.name, "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		toks[i] = tok
		// Within the day of signing in: seen a few hours after created.
		created, seen := n-c.created*day, n-c.seen*day
		if c.created == c.seen {
			seen = created + 3600
			if c.seen == 0 {
				created, seen = n-3600, n
			}
		}
		if _, err := st.DB().Exec(`UPDATE tokens SET created_at=?, last_seen=? WHERE token=?`, created, seen, hashToken(tok)); err != nil {
			t.Fatal(err)
		}
	}
	list, err := st.UserTokens(u.ID)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, d := range list {
		listed[d.Client] = true
	}
	live := 0
	for _, c := range cases {
		if listed[c.name] != c.live {
			t.Errorf("%s: listed = %v, want %v", c.name, listed[c.name], c.live)
		}
		if c.live {
			live++
		}
	}
	pruned, err := st.PruneSessions()
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(len(cases) - live); pruned != want {
		t.Fatalf("pruned %d sessions, want %d", pruned, want)
	}
	var left int
	st.DB().QueryRow(`SELECT COUNT(*) FROM tokens`).Scan(&left)
	if left != live {
		t.Fatalf("%d sessions left, want %d", left, live)
	}
	for i, c := range cases {
		_, err := st.TokenUser(toks[i])
		if (err == nil) != c.live {
			t.Errorf("%s: TokenUser err = %v, want live %v", c.name, err, c.live)
		}
	}
	if n, _ := st.PruneSessions(); n != 0 {
		t.Fatalf("second prune removed %d", n)
	}
}

// TokenUser refuses an expired session before the hourly prune gets to it.
func TestExpiredSessionRefusedBeforePrune(t *testing.T) {
	st := testStore(t)
	u, _ := st.CreateInitialAdmin("admin", "test-password-123")
	tok, _ := st.CreateToken(u.ID, "Old phone", "127.0.0.1")
	st.DB().Exec(`UPDATE tokens SET created_at=?, last_seen=? WHERE token=?`, now()-40*86400, now()-40*86400+60, hashToken(tok))
	if _, err := st.TokenUser(tok); !errors.Is(err, ErrNotFound) {
		t.Fatalf("TokenUser = %v, want ErrNotFound", err)
	}
	if keys, _, _ := st.DeviceKeys(DeviceID(tok)); len(keys) != 0 {
		t.Fatalf("device keys of an expired session = %v", keys)
	}
}

func (s *Store) CountAdmins() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE is_admin=1`).Scan(&n)
	return n, err
}
