package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/crypto/bcrypt"
)

var ErrSetupCompleted = errors.New("this server is already set up")

// passwordCost is the bcrypt cost for new hashes and for the dummy hash
// Authenticate compares against, so both paths cost the same.
var passwordCost = bcrypt.DefaultCost

// UseMinPasswordCostForTests drops the bcrypt cost to bcrypt.MinCost. Only
// tests call it (from TestMain): at DefaultCost every user created or login
// attempted costs tens of milliseconds, ten times that under -race. Call it
// before any hashing happens.
func UseMinPasswordCostForTests() { passwordCost = bcrypt.MinCost }

func passwordHash(password string) (string, error) {
	if len(password) < 12 || len(password) > 72 {
		return "", errors.New("password must be between 12 and 72 bytes")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), passwordCost)
	return string(h), err
}

type User struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	IsAdmin   bool   `json:"isAdmin"`
	CreatedAt int64  `json:"createdAt"`
	Prefs     string `json:"-"`
	// AllLibraries: the user sees every library, including ones added
	// later; otherwise only Libraries. Admins always see every library.
	AllLibraries bool    `json:"allLibraries"`
	Libraries    []int64 `json:"libraries"`
}

// CanAccess reports whether u may see library lib and everything in it.
func (u *User) CanAccess(lib int64) bool {
	if u == nil {
		return false
	}
	if u.IsAdmin || u.AllLibraries {
		return true
	}
	for _, id := range u.Libraries {
		if id == lib {
			return true
		}
	}
	return false
}

func (s *Store) UserCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(name, password string, admin bool) (*User, error) {
	return s.createUser(name, password, admin, false)
}

// CreateInitialAdmin uses a single conditional write so simultaneous setup
// requests cannot create multiple administrators.
func (s *Store) CreateInitialAdmin(name, password string) (*User, error) {
	return s.createUser(name, password, true, true)
}

func (s *Store) createUser(name, password string, admin, initial bool) (*User, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 {
		return nil, errors.New("name must be between 1 and 64 bytes")
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return nil, errors.New("the name has characters that can't be used, such as line breaks")
	}
	h, err := passwordHash(password)
	if err != nil {
		return nil, err
	}
	query := `INSERT INTO users(name,pass_hash,is_admin,created_at) VALUES(?,?,?,?)`
	if initial {
		query = `INSERT INTO users(name,pass_hash,is_admin,created_at) SELECT ?,?,?,? WHERE NOT EXISTS(SELECT 1 FROM users)`
	}
	res, err := s.db.Exec(query, name, h, admin, now())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, errors.New("a user with that name already exists")
		}
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, ErrSetupCompleted
	}
	id, _ := res.LastInsertId()
	return s.User(id)
}

func (s *Store) User(id int64) (*User, error) {
	u := &User{}
	err := s.db.QueryRow(`SELECT id,name,is_admin,created_at,prefs,all_libraries FROM users WHERE id=?`, id).
		Scan(&u.ID, &u.Name, &u.IsAdmin, &u.CreatedAt, &u.Prefs, &u.AllLibraries)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	libs, err := s.userLibraries(u.ID)
	if err != nil {
		return nil, err
	}
	u.Libraries = nonNil(libs[u.ID])
	return u, nil
}

func (s *Store) Users() ([]User, error) {
	out, err := queryAll(s.db, func(r scanner) (u User, err error) {
		err = r.Scan(&u.ID, &u.Name, &u.IsAdmin, &u.CreatedAt, &u.Prefs, &u.AllLibraries)
		return u, err
	}, `SELECT id,name,is_admin,created_at,prefs,all_libraries FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	libs, err := s.userLibraries(0)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Libraries = nonNil(libs[out[i].ID])
	}
	return out, nil
}

// userLibraries maps restricted users (uid, or everyone for 0) to the
// libraries they may see.
func (s *Store) userLibraries(uid int64) (map[int64][]int64, error) {
	out := map[int64][]int64{}
	err := queryEach(s.db, `SELECT user_id,library_id FROM user_libraries WHERE ?=0 OR user_id=? ORDER BY user_id,library_id`, []any{uid, uid}, func(r *sql.Rows) error {
		var uid, lib int64
		if err := r.Scan(&uid, &lib); err != nil {
			return err
		}
		out[uid] = append(out[uid], lib)
		return nil
	})
	return out, err
}

// SetLibraryAccess lets a user see every library (all), or only libs. Ids
// of libraries that don't exist are ignored. It has no effect on what an
// admin sees, but is kept should they become a regular user.
func (s *Store) SetLibraryAccess(id int64, all bool, libs []int64) error {
	return s.Tx(context.Background(), func(tx *sql.Tx) error {
		if err := mustAffect(tx.Exec(`UPDATE users SET all_libraries=? WHERE id=?`, all, id)); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM user_libraries WHERE user_id=?`, id); err != nil {
			return err
		}
		if !all {
			for _, lib := range libs {
				if _, err := tx.Exec(`INSERT OR IGNORE INTO user_libraries(user_id,library_id) SELECT ?,id FROM libraries WHERE id=?`, id, lib); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

var (
	dummyOnce sync.Once
	dummyHash string
)

// Authenticate checks credentials. It always runs bcrypt to keep timing uniform.
func (s *Store) Authenticate(name, password string) (*User, error) {
	var id int64
	var hash string
	err := s.db.QueryRow(`SELECT id,pass_hash FROM users WHERE name=?`, strings.TrimSpace(name)).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		dummyOnce.Do(func() {
			h, _ := bcrypt.GenerateFromPassword([]byte("dummy-password"), passwordCost)
			dummyHash = string(h)
		})
		hash = dummyHash
		id = 0
	} else if err != nil {
		return nil, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil || id == 0 {
		return nil, errors.New("invalid username or password")
	}
	return s.User(id)
}

func (s *Store) SetPassword(id int64, password string) error {
	h, err := passwordHash(password)
	if err != nil {
		return err
	}
	return s.Tx(context.Background(), func(tx *sql.Tx) error {
		if err := mustAffect(tx.Exec(`UPDATE users SET pass_hash=? WHERE id=?`, h, id)); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM tokens WHERE user_id=?`, id)
		return err
	})
}

func (s *Store) SetAdmin(id int64, admin bool) error {
	res, err := s.db.Exec(`UPDATE users SET is_admin=? WHERE id=? AND (? OR is_admin=0 OR (SELECT COUNT(*) FROM users WHERE is_admin=1)>1)`, admin, id, admin)
	return s.checkAdminChange(id, res, err)
}

func (s *Store) SetPrefs(id int64, prefs string) error {
	_, err := s.db.Exec(`UPDATE users SET prefs=? WHERE id=?`, prefs, id)
	return err
}

// PatchPrefs merges edits atomically so stale devices cannot overwrite
// unrelated choices. Apply the same byte limit as the full PUT.
func (s *Store) PatchPrefs(id int64, changes string) (bool, error) {
	res, err := s.db.Exec(`UPDATE users SET prefs=json_patch(prefs,?1)
		WHERE id=?2 AND length(CAST(json_patch(prefs,?1) AS BLOB))<=65536`, changes, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *Store) DeleteUser(id int64) error {
	res, err := s.db.Exec(`DELETE FROM users WHERE id=? AND (is_admin=0 OR (SELECT COUNT(*) FROM users WHERE is_admin=1)>1)`, id)
	return s.checkAdminChange(id, res, err)
}

func (s *Store) checkAdminChange(id int64, res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n > 0 {
		return err
	}
	if _, err := s.User(id); err != nil {
		return err
	}
	return errors.New("can't remove the last admin")
}

// ---- tokens ----

// Session tokens are bearer secrets, so only their SHA-256 is stored: a
// leaked database or backup can't be replayed as a session. The raw token is
// handed to the client once, by CreateToken. Devices are named by the first
// DeviceIDLen hex characters of the hash, which reveal nothing usable.

// DeviceIDLen is the length of a device id (a prefix of the token hash).
const DeviceIDLen = 16

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// DeviceID is the id the devices list shows for a session token.
func DeviceID(token string) string { return hashToken(token)[:DeviceIDLen] }

// TokenKey is the stored hash of a session token, which only the server
// knows: it keys the session's signed play links (see api.playSig), so
// signing the device out revokes them.
func TokenKey(token string) string { return hashToken(token) }

// DeviceKeys returns the token hash and user of each session whose device id
// is deviceID (normally one).
func (s *Store) DeviceKeys(deviceID string) (keys []string, users []int64, err error) {
	if !validDeviceID(deviceID) {
		return nil, nil, errBadDeviceID
	}
	err = queryEach(s.db, `SELECT token,user_id,created_at,last_seen FROM tokens WHERE substr(token,1,?)=?`, []any{DeviceIDLen, deviceID}, func(r *sql.Rows) error {
		var k string
		var uid, created, seen int64
		if err := r.Scan(&k, &uid, &created, &seen); err != nil {
			return err
		}
		if !sessionExpired(created, seen, now()) {
			keys, users = append(keys, k), append(users, uid)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return keys, users, nil
}

// Sessions expire when unused for a while: 90 days for a device in regular
// use, 30 for one that was never used again after the day it signed in (a
// one-off sign-in, or a script's).
const (
	sessionIdle       = 90 * 86400
	sessionIdleOneDay = 30 * 86400
)

// sessionExpired says whether a session created at created and last used at
// seen has expired by t.
func sessionExpired(created, seen, t int64) bool {
	if seen-created < 86400 {
		return t-seen > sessionIdleOneDay
	}
	return t-seen > sessionIdle
}

// expiredSQL matches the rows of tokens that sessionExpired says have
// expired by the time bound to ?.
var expiredSQL = fmt.Sprintf(`(? - last_seen > %d OR (last_seen - created_at < 86400 AND ? - last_seen > %d))`, sessionIdle, sessionIdleOneDay)

// PruneSessions deletes expired sessions and returns how many went. They
// are refused when used anyway; this keeps them off the devices lists and
// out of the database.
func (s *Store) PruneSessions() (int64, error) {
	t := now()
	res, err := s.db.Exec(`DELETE FROM tokens WHERE `+expiredSQL, t, t)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) CreateToken(userID int64, client, ip string) (string, error) {
	t := RandomToken(24)
	_, err := s.db.Exec(`INSERT INTO tokens(token,user_id,created_at,last_seen,client,ip) VALUES(?,?,?,?,?,?)`,
		hashToken(t), userID, now(), now(), client, ip)
	return t, err
}

// TokenUser resolves a token. last_seen is refreshed at most every 10 minutes
// to avoid a write on every request.
func (s *Store) TokenUser(token string) (*User, error) {
	if token == "" {
		return nil, ErrNotFound
	}
	h := hashToken(token)
	var uid, created, seen int64
	err := s.db.QueryRow(`SELECT user_id,created_at,last_seen FROM tokens WHERE token=?`, h).Scan(&uid, &created, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if sessionExpired(created, seen, now()) {
		s.db.Exec(`DELETE FROM tokens WHERE token=?`, h)
		return nil, ErrNotFound
	}
	if now()-seen > 600 {
		s.db.Exec(`UPDATE tokens SET last_seen=? WHERE token=?`, now(), h)
	}
	return s.User(uid)
}

func (s *Store) DeleteToken(token string) error {
	_, err := s.db.Exec(`DELETE FROM tokens WHERE token=?`, hashToken(token))
	return err
}

type TokenInfo struct {
	Prefix   string `json:"prefix"` // device id: a prefix of the token hash, not of the token
	UserID   int64  `json:"userId"`
	UserName string `json:"userName"`
	Created  int64  `json:"created"`
	LastSeen int64  `json:"lastSeen"`
	Client   string `json:"client"`
	IP       string `json:"ip"`
	Current  bool   `json:"current"` // the requesting session (set by the API)
}

// Tokens lists every signed-in device, most recently used first.
func (s *Store) Tokens() ([]TokenInfo, error) { return s.tokens(0) }

// UserTokens lists one user's signed-in devices.
func (s *Store) UserTokens(userID int64) ([]TokenInfo, error) { return s.tokens(userID) }

func (s *Store) tokens(userID int64) ([]TokenInfo, error) {
	q := `SELECT substr(t.token,1,?),t.user_id,u.name,t.created_at,t.last_seen,t.client,t.ip FROM tokens t JOIN users u ON u.id=t.user_id`
	args := []any{DeviceIDLen}
	if userID != 0 {
		q += ` WHERE t.user_id=?`
		args = append(args, userID)
	}
	var out []TokenInfo
	n := now()
	err := queryEach(s.db, q+` ORDER BY t.last_seen DESC`, args, func(r *sql.Rows) error {
		var t TokenInfo
		if err := r.Scan(&t.Prefix, &t.UserID, &t.UserName, &t.Created, &t.LastSeen, &t.Client, &t.IP); err != nil {
			return err
		}
		// Expired ones are refused when used and pruned within the hour.
		if !sessionExpired(t.Created, t.LastSeen, n) {
			out = append(out, t)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

var errBadDeviceID = errors.New("bad device id")

func validDeviceID(id string) bool {
	return len(id) == DeviceIDLen && strings.Trim(id, "0123456789abcdef") == ""
}

// DeleteTokenPrefix signs out the device with the given id (see DeviceID).
func (s *Store) DeleteTokenPrefix(prefix string) error {
	if !validDeviceID(prefix) {
		return errBadDeviceID
	}
	_, err := s.db.Exec(`DELETE FROM tokens WHERE substr(token,1,?)=?`, DeviceIDLen, prefix)
	return err
}

// DeleteUserToken signs out one of userID's own devices. It returns
// ErrNotFound when no device with that id belongs to the user, so one user
// can't sign out another (or learn whether an id exists).
func (s *Store) DeleteUserToken(userID int64, prefix string) error {
	if !validDeviceID(prefix) {
		return errBadDeviceID
	}
	return mustAffect(s.db.Exec(`DELETE FROM tokens WHERE user_id=? AND substr(token,1,?)=?`, userID, DeviceIDLen, prefix))
}

// DeleteOtherTokens signs userID out everywhere except the session keep.
func (s *Store) DeleteOtherTokens(userID int64, keep string) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM tokens WHERE user_id=? AND token<>?`, userID, hashToken(keep))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// migrateTokens replaces plaintext tokens left by older versions with their
// hashes, once, so upgrading signs nobody out. A kv marker records that it
// ran, since a raw token and a hash are both hex strings.
func migrateTokens(db *sql.DB) error {
	return inTx(context.Background(), db, func(tx *sql.Tx) error {
		var done int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM kv WHERE key='tokens_hashed'`).Scan(&done); err != nil || done > 0 {
			return err
		}
		raw, err := queryAll(tx, scanOne[string], `SELECT token FROM tokens`)
		if err != nil {
			return err
		}
		for _, t := range raw {
			if _, err := tx.Exec(`UPDATE tokens SET token=? WHERE token=?`, hashToken(t), t); err != nil {
				return err
			}
		}
		_, err = tx.Exec(`INSERT INTO kv(key,value) VALUES('tokens_hashed','1')`)
		return err
	})
}
