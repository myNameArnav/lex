// Package store owns the SQLite database: schema, migrations and typed queries.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	db *sql.DB
	// cfgMu guards the cached config document.
	cfgMu sync.RWMutex
	// cfgSaveMu orders config saves, so UpdateConfig's read and write
	// aren't split by another save.
	cfgSaveMu sync.Mutex
	cfg       Config
	screenMu  sync.Mutex // guards the read and write in SetScreenLimits
}

const schema = `
CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY, value TEXT NOT NULL);

CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL UNIQUE COLLATE NOCASE,
	pass_hash TEXT NOT NULL,
	is_admin INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	prefs TEXT NOT NULL DEFAULT '{}'
);

CREATE TABLE IF NOT EXISTS tokens (
	token TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	last_seen INTEGER NOT NULL,
	client TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS libraries (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	kind TEXT NOT NULL,
	paths TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	last_scan INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS items (
	id INTEGER PRIMARY KEY,
	library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
	kind TEXT NOT NULL,
	parent_id INTEGER REFERENCES items(id) ON DELETE CASCADE,
	show_id INTEGER NOT NULL DEFAULT 0,
	title TEXT NOT NULL,
	sort_title TEXT NOT NULL,
	original_title TEXT NOT NULL DEFAULT '',
	year INTEGER NOT NULL DEFAULT 0,
	season INTEGER NOT NULL DEFAULT 0,
	episode INTEGER NOT NULL DEFAULT 0,
	episode_end INTEGER NOT NULL DEFAULT 0,
	overview TEXT NOT NULL DEFAULT '',
	tagline TEXT NOT NULL DEFAULT '',
	rating REAL NOT NULL DEFAULT 0,
	content_rating TEXT NOT NULL DEFAULT '',
	genres TEXT NOT NULL DEFAULT '[]',
	cast_json TEXT NOT NULL DEFAULT '[]',
	studios TEXT NOT NULL DEFAULT '[]',
	runtime INTEGER NOT NULL DEFAULT 0,
	premiere TEXT NOT NULL DEFAULT '',
	poster TEXT NOT NULL DEFAULT '',
	backdrop TEXT NOT NULL DEFAULT '',
	thumb TEXT NOT NULL DEFAULT '',
	provider_ids TEXT NOT NULL DEFAULT '{}',
	path TEXT NOT NULL DEFAULT '',
	added_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	meta_status INTEGER NOT NULL DEFAULT 0,
	meta_locked INTEGER NOT NULL DEFAULT 0,
	hint TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS items_parent ON items(parent_id);
-- A show's episodes in order (episodeOrder): next up and previous/next
-- episode read one row from it. It replaced items_show(show_id, kind)
-- (dropped by migration 2).
CREATE INDEX IF NOT EXISTS items_show_order ON items(show_id, kind, season, episode);
CREATE INDEX IF NOT EXISTS items_lib_kind ON items(library_id, kind);
CREATE INDEX IF NOT EXISTS items_path ON items(library_id, kind, path);
CREATE INDEX IF NOT EXISTS items_added ON items(added_at);
-- Top-level titles per library (Libraries' counts: parent_id IS NULL).
CREATE INDEX IF NOT EXISTS items_lib_parent ON items(library_id, parent_id);
-- A show's newest episode (sort=latest on Home).
CREATE INDEX IF NOT EXISTS items_show_added ON items(show_id, added_at);

CREATE TABLE IF NOT EXISTS files (
	id INTEGER PRIMARY KEY,
	item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
	library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
	path TEXT NOT NULL UNIQUE,
	size INTEGER NOT NULL,
	mtime INTEGER NOT NULL,
	container TEXT NOT NULL DEFAULT '',
	duration REAL NOT NULL DEFAULT 0,
	bitrate INTEGER NOT NULL DEFAULT 0,
	width INTEGER NOT NULL DEFAULT 0,
	height INTEGER NOT NULL DEFAULT 0,
	vcodec TEXT NOT NULL DEFAULT '',
	acodec TEXT NOT NULL DEFAULT '',
	hdr TEXT NOT NULL DEFAULT '',
	info TEXT NOT NULL DEFAULT '',
	probed_at INTEGER NOT NULL DEFAULT 0,
	probe_error TEXT NOT NULL DEFAULT '',
	added_at INTEGER NOT NULL,
	probe_attempts INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS files_item ON files(item_id);

CREATE TABLE IF NOT EXISTS user_data (
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
	position REAL NOT NULL DEFAULT 0,
	played INTEGER NOT NULL DEFAULT 0,
	play_count INTEGER NOT NULL DEFAULT 0,
	last_played INTEGER NOT NULL DEFAULT 0,
	favorite INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (user_id, item_id)
);
CREATE INDEX IF NOT EXISTS user_data_recent ON user_data(user_id, last_played);

CREATE TABLE IF NOT EXISTS history (
	id INTEGER PRIMARY KEY,
	user_id INTEGER NOT NULL,
	user_name TEXT NOT NULL DEFAULT '',
	item_id INTEGER NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	file_id INTEGER NOT NULL DEFAULT 0,
	started_at INTEGER NOT NULL,
	ended_at INTEGER NOT NULL,
	watched REAL NOT NULL DEFAULT 0,
	method TEXT NOT NULL DEFAULT '',
	reasons TEXT NOT NULL DEFAULT '',
	client TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL DEFAULT '',
	remote INTEGER NOT NULL DEFAULT 0,
	bytes INTEGER NOT NULL DEFAULT 0,
	video_out TEXT NOT NULL DEFAULT '',
	audio_out TEXT NOT NULL DEFAULT '',
	buffer_events INTEGER NOT NULL DEFAULT 0,
	buffer_seconds REAL NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS history_started ON history(started_at);

CREATE TABLE IF NOT EXISTS cache_entries (
	file_id INTEGER PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
	path TEXT NOT NULL,
	size INTEGER NOT NULL,
	src_mtime INTEGER NOT NULL,
	added_at INTEGER NOT NULL,
	last_access INTEGER NOT NULL,
	hits INTEGER NOT NULL DEFAULT 0,
	reason TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS segments (
	item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
	kind TEXT NOT NULL,
	start REAL NOT NULL,
	end REAL NOT NULL,
	source TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (item_id, kind)
);

-- A matched show's episode guide: every regular episode its metadata
-- provider lists, on disk or not (guide.go). source is the match it came
-- from ("tmdb:1399"), so a guide from an older match is never shown.
CREATE TABLE IF NOT EXISTS show_guides (
	show_id INTEGER PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
	source TEXT NOT NULL,
	fetched_at INTEGER NOT NULL,
	last_air TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS show_episodes (
	show_id INTEGER NOT NULL REFERENCES show_guides(show_id) ON DELETE CASCADE,
	season INTEGER NOT NULL,
	episode INTEGER NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	air_date TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (show_id, season, episode)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS downloaded_subs (
	id INTEGER PRIMARY KEY,
	file_id INTEGER NOT NULL REFERENCES files(id) ON DELETE CASCADE,
	language TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL,
	provider TEXT NOT NULL DEFAULT '',
	hearing_impaired INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	user_id INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS intro_scans (
	file_id INTEGER PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
	scanned_at INTEGER NOT NULL,
	result TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS credits_scans (
	file_id INTEGER PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
	scanned_at INTEGER NOT NULL,
	result TEXT NOT NULL DEFAULT ''
);

-- The libraries a user restricted to some (users.all_libraries=0) may see.
CREATE TABLE IF NOT EXISTS user_libraries (
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
	PRIMARY KEY (user_id, library_id)
);

-- A user's playlists (playlists.go): movies and episodes in an order.
CREATE TABLE IF NOT EXISTS playlists (
	id INTEGER PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS playlists_user ON playlists(user_id);
CREATE TABLE IF NOT EXISTS playlist_items (
	playlist_id INTEGER NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
	item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
	pos INTEGER NOT NULL,
	PRIMARY KEY (playlist_id, item_id)
);
CREATE INDEX IF NOT EXISTS playlist_items_item ON playlist_items(item_id);
`

func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dataDir, "lex.db")
	f, err := os.OpenFile(dbPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	if err := os.Chmod(dbPath, 0o600); err != nil {
		return nil, err
	}
	dsn := (&url.URL{Scheme: "file", Path: dbPath}).String() +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-4000)" +
		// Every transaction here writes, most after reading first. A
		// deferred one that read under WAL can't upgrade to a writer
		// if another wrote meanwhile (SQLITE_BUSY, no retry); taking
		// the write lock at BEGIN waits on busy_timeout instead.
		"&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite serialises writers anyway; a small pool keeps memory low.
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	// A failed or unwanted upgrade must be recoverable, so a database that
	// has migrations to apply is backed up first. If that fails, Lex stops
	// rather than migrate without a way back.
	if _, err := backupBeforeMigrating(context.Background(), db, dataDir); err != nil {
		db.Close()
		return nil, fmt.Errorf("back up before migrating (free some space or fix the backup folder, then start again): %w", err)
	}
	if err := migrate(context.Background(), db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := migrateTokens(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate tokens: %w", err)
	}
	if err := migrateSearch(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate search index: %w", err)
	}
	s := &Store{db: db}
	if err := s.loadConfig(); err != nil {
		db.Close()
		return nil, err
	}
	// Gather planner statistics where they're missing or stale (cheap:
	// limited sampling). Optimize repeats it daily and Close on the way out.
	s.optimize(0x10002)
	return s, nil
}

// Optimize lets SQLite refresh the query planner's statistics for tables
// whose contents changed a lot since they were last gathered. Run daily.
func (s *Store) Optimize() { s.optimize(0) }

func (s *Store) optimize(mask int) {
	conn, err := s.db.Conn(context.Background())
	if err != nil {
		return
	}
	defer conn.Close()
	// Bounds ANALYZE to a sample per index, so it stays quick on a Pi.
	conn.ExecContext(context.Background(), `PRAGMA analysis_limit=400`)
	if mask != 0 {
		conn.ExecContext(context.Background(), fmt.Sprintf(`PRAGMA optimize=%#x`, mask))
	} else {
		conn.ExecContext(context.Background(), `PRAGMA optimize`)
	}
}

// lateColumns were added after their table first shipped. CREATE TABLE IF
// NOT EXISTS leaves existing tables alone, so they're added here when missing.
// Additions only; see the comment on migrations in migrate.go.
var lateColumns = []struct{ table, column, def string }{
	{"history", "startup", "TEXT NOT NULL DEFAULT ''"},
	{"files", "probe_attempts", "INTEGER NOT NULL DEFAULT 0"},
	// 1: the user sees every library (existing users keep that); 0: only
	// those in user_libraries. Admins always see every library.
	{"users", "all_libraries", "INTEGER NOT NULL DEFAULT 1"},
	// When the item was last made a favorite (0 for favorites from before
	// this column), so the Favorites row lists the newest first.
	{"user_data", "favorited_at", "INTEGER NOT NULL DEFAULT 0"},
	// When someone last set a title back by hand (not watched, or removed
	// from Continue Watching), which last_played doesn't say. What a phone
	// watched offline before that no longer counts (SaveOffline).
	{"user_data", "reset_at", "INTEGER NOT NULL DEFAULT 0"},
	// Bit depth of the first video stream, for Library stats (filefacts.go).
	{"files", "vdepth", "INTEGER NOT NULL DEFAULT 0"},
	// A local extra's type ("" for a title's own files); see File.Extra.
	{"files", "extra", "TEXT NOT NULL DEFAULT ''"},
	// Details edited by hand, with their values from before (edits.go).
	{"items", "locked_fields", "TEXT NOT NULL DEFAULT '{}'"},
}

func addLateColumns(db dbtx) error {
	for _, c := range lateColumns {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?`, c.table, c.column).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if _, err := db.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, c.table, c.column, c.def)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Close() error {
	s.optimize(0)
	return s.db.Close()
}

func (s *Store) DB() *sql.DB { return s.db }

func now() int64 { return time.Now().Unix() }

func (s *Store) getKV(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM kv WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

// ServerID tells this server from any other, whatever its address or name.
// It is made once and stays with the database. Apps file what they downloaded
// under it. It proves nothing, as anyone can copy it: don't decide by it
// whether an address may be sent a sign-in.
func (s *Store) ServerID() string {
	id, err := s.getKV("server_id")
	if !errors.Is(err, ErrNotFound) {
		return id
	}
	// The first one saved counts, should two ask at once.
	s.db.Exec(`INSERT INTO kv(key,value) VALUES('server_id',?) ON CONFLICT(key) DO NOTHING`, RandomToken(8))
	id, _ = s.getKV("server_id")
	return id
}

func (s *Store) setKV(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO kv(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// KVOrAdd is the value saved under key. Without one it saves what create
// returns, unless someone else was faster, whose value then counts.
func (s *Store) KVOrAdd(key string, create func() (string, error)) (string, error) {
	v, err := s.getKV(key)
	if !errors.Is(err, ErrNotFound) {
		return v, err
	}
	if v, err = create(); err != nil {
		return "", err
	}
	if _, err := s.db.Exec(`INSERT INTO kv(key,value) VALUES(?,?) ON CONFLICT(key) DO NOTHING`, key, v); err != nil {
		return "", err
	}
	return s.getKV(key)
}

// ---- JSON helpers ----

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func jsonInto(s string, v any) {
	if s == "" {
		return
	}
	_ = json.Unmarshal([]byte(s), v)
}

// Tx runs fn inside a transaction.
func (s *Store) Tx(ctx context.Context, fn func(*sql.Tx) error) error {
	return inTx(ctx, s.db, fn)
}

// inTx runs fn inside a transaction on db (a *sql.DB or *sql.Conn),
// committing if it returns nil and rolling back otherwise.
func inTx(ctx context.Context, db interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// mustAffect turns an Exec result that changed no rows into ErrNotFound.
func mustAffect(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// queryEach runs q and calls fn for each row.
func queryEach(db dbtx, q string, args []any, fn func(*sql.Rows) error) error {
	rows, err := db.Query(q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// queryAll runs q and returns each row as scan reads it (nil if none).
func queryAll[T any](db dbtx, scan func(scanner) (T, error), q string, args ...any) ([]T, error) {
	var out []T
	err := queryEach(db, q, args, func(r *sql.Rows) error {
		v, err := scan(r)
		if err != nil {
			return err
		}
		out = append(out, v)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// scanOne reads a single-column row.
func scanOne[T any](r scanner) (T, error) {
	var v T
	err := r.Scan(&v)
	return v, err
}

// nonNil returns v, or an empty slice for nil, so it encodes as [] not null.
func nonNil[S ~[]E, E any](v S) S {
	if v == nil {
		return S{}
	}
	return v
}

// SortTitle strips leading articles for natural sorting.
func SortTitle(t string) string {
	l := strings.ToLower(strings.TrimSpace(t))
	for _, a := range []string{"the ", "a ", "an "} {
		if strings.HasPrefix(l, a) && len(l) > len(a) {
			return strings.TrimSpace(l[len(a):])
		}
	}
	return l
}
