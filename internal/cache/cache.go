// Package cache keeps copies of media files on a fast disk (e.g. an SSD) so
// playback reads from it instead of a slow or sleeping hard drive.
//
// Files are copied whole, in the background, at a limited rate, into a
// temporary name that is renamed once complete. Entries are evicted least
// recently used first to stay under the configured size and to keep a
// minimum of free space on the cache filesystem.
package cache

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"lex/internal/logx"
	"lex/internal/proc"
	"lex/internal/store"
	"lex/internal/sysstats"
)

type Entry struct {
	FileID     int64  `json:"fileId"`
	ItemID     int64  `json:"itemId"`
	Title      string `json:"title"`
	Name       string `json:"name"`
	Path       string `json:"-"`
	Size       int64  `json:"size"`
	AddedAt    int64  `json:"addedAt"`
	LastAccess int64  `json:"lastAccess"`
	Hits       int    `json:"hits"`
	Reason     string `json:"reason"`
}

type Job struct {
	FileID   int64           `json:"fileId"`
	Name     string          `json:"name"`
	Size     int64           `json:"size"`
	Done     int64           `json:"done"`
	Speed    float64         `json:"speed"` // bytes/s
	Reason   string          `json:"reason"`
	Started  int64           `json:"started"`
	preview  <-chan struct{} // sole playback session that requested this copy; nil for shared or explicit requests
	stopping bool            // a cancelled preview can be queued again before the worker exits
	Waiting  bool            `json:"waiting"` // held for playback or load (yield)
	src      string          // the file copied; set when the copy starts
	paused   time.Duration   // spent waiting for playback (yield)
	mtime    int64           // the source's mtime when queued
	state    *copyState      // what's copied (order.go); set when the copy starts
	dur      float64         // the file's duration in seconds, 0 if unknown
}

type Status struct {
	Enabled   bool   `json:"enabled"`
	Dir       string `json:"dir"`
	UsedBytes int64  `json:"usedBytes"`
	MaxBytes  int64  `json:"maxBytes"`
	Files     int    `json:"files"`
	DiskFree  int64  `json:"diskFree"`
	DiskTotal int64  `json:"diskTotal"`
	Current   *Job   `json:"current,omitempty"`
	Queued    []Job  `json:"queued"`
	Hits      int64  `json:"hits"`
	Misses    int64  `json:"misses"`
	LastError string `json:"lastError,omitempty"`
}

type Cache struct {
	st      *store.Store
	log     *logx.Logger
	dataDir string

	mu      sync.Mutex
	queue   []Job
	current *Job
	cancel  context.CancelFunc
	wake    chan struct{}
	touched map[int64]int64 // file id -> last persisted access (unix)
	hits    int64
	misses  int64
	lastErr string
	ready   map[int64]copyInfo // file id -> complete cached copy
	// recheck asks the worker to reconcile before its next job.
	recheck bool
	disk    func(dir string) (free, total int64, ok bool) // diskSpace; tests fake it
	// failed holds files whose copy failed, so playing them again doesn't
	// read the whole file off the hard drive (and write it to the SSD)
	// once more right away; see retryFailedAfter.
	failed map[int64]failure

	settle time.Duration // evictAfter; tests shorten it
	aside  time.Duration // asideAfter; tests shorten it

	// RequireSeparateDisk skips files on the same filesystem as the cache
	// folder: copying them would only read and write the same disk twice.
	// Tests leave it off (their files and cache share a temp disk).
	RequireSeparateDisk bool

	// OnCached, if set, is called (from the copy worker) once a file's
	// copy is complete.
	OnCached func(fileID int64)
	// Contended, if set, reports that playback of another file than fileID
	// is waiting on the disk; copying fileID pauses meanwhile, since it
	// reads from the same slow drive. The copy of the file being played
	// keeps going: it is what moves that playback off the drive.
	Contended func(fileID int64) bool
	// Overloaded, if set, reports that the server or the drive path is on is
	// overloaded; copies that use it pause meanwhile, except of a file being
	// played.
	Overloaded func(path string) bool
	// Playing, if set, reports whether a playback session is open for
	// fileID and, for a remux, transcode or HLS stream (ffmpeg reads the
	// file, so Reading never hears of it), where it plays in seconds (-1
	// otherwise). A copy of a file being played follows that position and
	// reads at normal I/O priority; other copies read at idle priority.
	Playing func(fileID int64) (pos float64, ok bool)
}

// copyInfo is a complete cached copy and the source it was made from: it
// only stands in for a file with the same size and mtime, so a changed file
// or a reused file id never reads an old copy.
type copyInfo struct {
	path  string
	size  int64
	mtime int64
}

func (ci copyInfo) matches(f *store.File) bool { return ci.size == f.Size && ci.mtime == f.Mtime }

// failure is a failed copy of a file at a given size and mtime; a changed
// file is retried at once.
type failure struct {
	size, mtime int64
	until       time.Time
}

const (
	// Entries used within keepRecent are never evicted. last_access only
	// moves when playback starts or seeks, so a film being watched looks
	// idle for hours, and deleting a file ffmpeg still holds open frees no
	// space anyway.
	keepRecent = 4 * time.Hour
	// reconcileEvery re-reads the directory to drop copies whose files left
	// the library behind the cache's back (e.g. a deleted library).
	reconcileEvery = 30 * time.Minute
	// retryFailedAfter is how long a file whose copy failed (a read error
	// on a failing drive, a full SSD) isn't copied again for playback.
	// Every failed attempt can read gigabytes off the hard drive.
	retryFailedAfter = 6 * time.Hour
	// evictAfter is how long a title has to stay open before its copy may
	// evict others. Opening one for a moment on a full SSD would otherwise
	// delete a film to make room for a copy that is then abandoned.
	evictAfter = time.Minute
)

func New(st *store.Store, log *logx.Logger, dataDir string) *Cache {
	c := &Cache{st: st, log: log, dataDir: dataDir, wake: make(chan struct{}, 1), touched: map[int64]int64{}, ready: map[int64]copyInfo{}, failed: map[int64]failure{}, disk: diskSpace, settle: evictAfter, aside: asideAfter}
	c.reconcile()
	go c.worker()
	return c
}

// Dir is the effective cache directory. A configured directory always gets
// a dedicated "lex-cache" subfolder so we never touch unrelated files.
func (c *Cache) Dir() string {
	d := strings.TrimSpace(c.st.Config().CacheDir)
	if d == "" {
		return filepath.Join(c.dataDir, "cache")
	}
	return filepath.Join(d, "lex-cache")
}

var ownName = regexp.MustCompile(`^\d+(\.[a-z0-9]{1,5})?(\.part)?$`)

func (c *Cache) enabled() bool { return c.st.Config().CacheEnabled }

func (c *Cache) db() *sql.DB { return c.st.DB() }

// reconcile rebuilds the in-memory view from the database and drops stale
// temp files, entries whose cached copy vanished and cached files the
// database doesn't know about (their file left the library). It runs on the
// worker goroutine (or before it starts), never alongside a copy.
func (c *Cache) reconcile() {
	dir := c.Dir()
	os.MkdirAll(dir, 0o755)
	known := map[string]bool{}
	ready := map[int64]copyInfo{}
	rows, err := c.db().Query(`SELECT file_id, path, size, src_mtime FROM cache_entries`)
	if err != nil {
		return
	}
	var gone []int64
	for rows.Next() {
		var id int64
		var ci copyInfo
		rows.Scan(&id, &ci.path, &ci.size, &ci.mtime)
		if _, err := os.Stat(ci.path); err != nil {
			gone = append(gone, id)
			continue
		}
		known[ci.path] = true
		ready[id] = ci
	}
	rows.Close()
	for _, id := range gone {
		c.db().Exec(`DELETE FROM cache_entries WHERE file_id=?`, id)
	}
	c.mu.Lock()
	c.ready = ready
	c.mu.Unlock()
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		if !known[p] && !e.IsDir() && ownName.MatchString(e.Name()) {
			os.Remove(p)
		}
	}
}

// Resolve returns the path to read a file from: the cached copy if it's
// complete and still matches the source, otherwise the original. It counts
// as a use of the copy (hit statistics, eviction order), so it's meant for
// playback; background readers use Peek.
func (c *Cache) Resolve(f *store.File) string {
	if !c.enabled() {
		return f.Path
	}
	c.mu.Lock()
	ci, ok := c.ready[f.ID]
	if !ok {
		c.misses++
	}
	c.mu.Unlock()
	if !ok {
		return f.Path
	}
	if !ci.matches(f) {
		// Source replaced (e.g. a quality upgrade): drop the stale copy.
		c.Remove(f.ID)
		return f.Path
	}
	if st, err := os.Stat(ci.path); err != nil || st.Size() != ci.size {
		c.Remove(f.ID)
		return f.Path
	}
	now := time.Now().Unix()
	c.mu.Lock()
	c.hits++
	last := c.touched[f.ID]
	if now-last > 60 {
		c.touched[f.ID] = now
	}
	c.mu.Unlock()
	if now-last > 60 {
		c.db().Exec(`UPDATE cache_entries SET last_access=?, hits=hits+1 WHERE file_id=?`, now, f.ID)
	}
	return ci.path
}

// Peek is Resolve without side effects (no hit counting or LRU touch), for
// background jobs.
func (c *Cache) Peek(f *store.File) string {
	if !c.enabled() {
		return f.Path
	}
	c.mu.Lock()
	ci, ok := c.ready[f.ID]
	c.mu.Unlock()
	if !ok || !ci.matches(f) {
		return f.Path
	}
	if st, err := os.Stat(ci.path); err != nil || st.Size() != f.Size {
		return f.Path
	}
	return ci.path
}

// Pending reports whether a file is being copied or waits in the queue.
func (c *Cache) Pending(fileID int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current != nil && !c.current.stopping && c.current.FileID == fileID {
		return true
	}
	for _, j := range c.queue {
		if j.FileID == fileID {
			return true
		}
	}
	return false
}

// IsCached reports whether a complete copy exists.
func (c *Cache) IsCached(fileID int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.ready[fileID]
	return ok
}

// Request queues a file for caching. It's a no-op if the cache is off, the
// file is cached/queued already, or it is too large.
func (c *Cache) Request(f *store.File, reason string) {
	c.request(f, reason, nil)
}

// RequestPlayback starts copying immediately so the first stream can read
// the partial copy. A re-plan of the same session keeps its identity.
func (c *Cache) RequestPlayback(f *store.File, ended <-chan struct{}) {
	c.request(f, "playing", ended)
}

func (c *Cache) request(f *store.File, reason string, ended <-chan struct{}) {
	cfg := c.st.Config()
	if !cfg.CacheEnabled || f == nil || f.Size <= 0 {
		return
	}
	if f.Size > int64(cfg.CacheMaxFileGB)<<30 || f.Size > int64(cfg.CacheMaxGB)<<30 {
		return
	}
	// Before looking at the original: a file already copied needs nothing
	// from its drive, which may be asleep.
	c.mu.Lock()
	ci, ok := c.ready[f.ID]
	c.mu.Unlock()
	if ok && ci.matches(f) {
		return
	}
	if c.RequireSeparateDisk && sameDisk(f.Path, c.Dir()) {
		c.mu.Lock()
		c.lastErr = fmt.Sprintf("%s: on the same disk as the cache folder, not copied", filepath.Base(f.Path))
		c.mu.Unlock()
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-ended: // A stop can race the plan that queues this request.
		return
	default:
	}
	if ci, ok := c.ready[f.ID]; ok && ci.matches(f) {
		return
	}
	// An admin asking for it ("manual") retries at once.
	if fl, ok := c.failed[f.ID]; ok && reason != "manual" && fl.size == f.Size && fl.mtime == f.Mtime && time.Now().Before(fl.until) {
		return
	}
	// A second viewer, manual request or prefetch also wants this file.
	if j := c.current; j != nil && !j.stopping && j.FileID == f.ID {
		if j.preview != ended {
			j.preview = nil
		}
		return
	}
	for i := range c.queue {
		j := &c.queue[i]
		if j.FileID == f.ID {
			if j.preview != ended {
				j.preview = nil
			}
			return
		}
	}
	job := Job{preview: ended, FileID: f.ID, Name: filepath.Base(f.Path), Size: f.Size, Reason: reason, mtime: f.Mtime}
	// What's being watched right now jumps ahead of prefetches.
	if reason == "playing" {
		c.queue = append([]Job{job}, c.queue...)
	} else {
		c.queue = append(c.queue, job)
	}
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// CancelPreview drops work owned solely by a short-lived session. Keep
// a copy once at least half is written: retrying would cost more than
// finishing it. Never remove a completed entry or penalize a future retry.
func (c *Cache) CancelPreview(fileID int64, ended <-chan struct{}) bool {
	if ended == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if j := c.current; j != nil && j.FileID == fileID && j.preview == ended && !j.stopping && j.Done < j.Size-j.Done {
		j.stopping = true
		c.cancel()
		return true
	}
	for i, j := range c.queue {
		if j.FileID == fileID && j.preview == ended {
			c.queue = append(c.queue[:i], c.queue[i+1:]...)
			return true
		}
	}
	return false
}

// Remove deletes a cached copy (or cancels its copy job). The scanner calls
// it for files that were deleted or changed; their database row may already
// be gone, but the copy on disk and the in-memory entry are not.
func (c *Cache) Remove(fileID int64) {
	c.mu.Lock()
	if c.current != nil && c.current.FileID == fileID && c.cancel != nil {
		c.cancel()
	}
	for i, j := range c.queue {
		if j.FileID == fileID {
			c.queue = append(c.queue[:i], c.queue[i+1:]...)
			break
		}
	}
	ci, ok := c.ready[fileID]
	delete(c.ready, fileID)
	delete(c.touched, fileID)
	delete(c.failed, fileID)
	c.mu.Unlock()
	if ok {
		os.Remove(ci.path)
	}
	c.db().Exec(`DELETE FROM cache_entries WHERE file_id=?`, fileID)
}

// Clear empties the cache.
func (c *Cache) Clear() {
	c.mu.Lock()
	ids := make([]int64, 0, len(c.ready))
	for id := range c.ready {
		ids = append(ids, id)
	}
	c.queue = nil
	c.failed = map[int64]failure{}
	if c.cancel != nil {
		c.cancel()
	}
	c.mu.Unlock()
	for _, id := range ids {
		c.Remove(id)
	}
}

func (c *Cache) used() int64 {
	var n int64
	c.db().QueryRow(`SELECT COALESCE(SUM(size),0) FROM cache_entries`).Scan(&n)
	return n
}

func diskSpace(dir string) (free, total int64, ok bool) {
	t, f, _, _, ok := sysstats.DiskUsage(dir)
	if !ok {
		return 0, 0, false
	}
	return int64(f), int64(t), true
}

func (c *Cache) Status() Status {
	cfg := c.st.Config()
	dir := c.Dir()
	free, total, _ := c.disk(dir)
	st := Status{Enabled: cfg.CacheEnabled, Dir: dir, UsedBytes: c.used(), MaxBytes: int64(cfg.CacheMaxGB) << 30, DiskFree: free, DiskTotal: total, Queued: []Job{}}
	c.mu.Lock()
	st.Files = len(c.ready)
	if c.current != nil {
		j := *c.current
		st.Current = &j
	}
	st.Queued = append(st.Queued, c.queue...)
	st.Hits, st.Misses, st.LastError = c.hits, c.misses, c.lastErr
	c.mu.Unlock()
	return st
}

func (c *Cache) Entries() ([]Entry, error) {
	rows, err := c.db().Query(`SELECT c.file_id, f.item_id, COALESCE(i.title,''), COALESCE(s.title,''), i.kind, i.season, i.episode, f.path, c.size, c.added_at, c.last_access, c.hits, c.reason
		FROM cache_entries c JOIN files f ON f.id=c.file_id LEFT JOIN items i ON i.id=f.item_id LEFT JOIN items s ON s.id=i.show_id
		ORDER BY c.last_access DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		var show, kind string
		var season, episode int
		var src string
		if err := rows.Scan(&e.FileID, &e.ItemID, &e.Title, &show, &kind, &season, &episode, &src, &e.Size, &e.AddedAt, &e.LastAccess, &e.Hits, &e.Reason); err != nil {
			return nil, err
		}
		if kind == "episode" && show != "" {
			e.Title = fmt.Sprintf("%s · S%02dE%02d %s", show, season, episode, e.Title)
		}
		e.Name = filepath.Base(src)
		out = append(out, e)
	}
	return out, rows.Err()
}

// fits reports whether a file of need bytes fits without evicting anything.
func (c *Cache) fits(need int64) bool {
	cfg := c.st.Config()
	free, _, diskOK := c.disk(c.Dir())
	return c.used()+need <= int64(cfg.CacheMaxGB)<<30 && (!diskOK || free-need >= int64(cfg.CacheMinFreeGB)<<30)
}

// settled waits until job's title has been open for c.settle, if its copy
// would evict others and only that playback asked for it. Playback reads the
// original meanwhile. ctx ends when the viewer closes the title.
func (c *Cache) settled(ctx context.Context, job *Job) error {
	c.mu.Lock()
	preview := job.preview != nil
	c.mu.Unlock()
	if !preview || c.fits(job.Size) {
		return nil
	}
	t := time.NewTimer(c.settle)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// makeRoom evicts ordinary copies before recent resumes, LRU within each group. Entries
// used within keepRecent are kept, and nothing is evicted unless evicting
// everything else would make the file fit.
func (c *Cache) makeRoom(need int64) error {
	return c.makeRoomAt(need, time.Now())
}

func (c *Cache) makeRoomAt(need int64, now time.Time) error {
	cfg := c.st.Config()
	max := int64(cfg.CacheMaxGB) << 30
	minFree := int64(cfg.CacheMinFreeGB) << 30
	if need > max {
		return fmt.Errorf("file is larger than the cache")
	}
	var evicted int64 = -1
	for {
		used := c.used()
		free, _, diskOK := c.disk(c.Dir())
		if used+need <= max && (!diskOK || free-need >= minFree) {
			return nil
		}
		cutoff := now.Add(-keepRecent).Unix()
		var evictable int64
		if err := c.db().QueryRow(`SELECT COALESCE(SUM(size),0) FROM cache_entries WHERE last_access < ?`, cutoff).Scan(&evictable); err != nil {
			return err
		}
		if used-evictable+need > max {
			return fmt.Errorf("the cache is full of recently played files")
		}
		if diskOK && free+evictable-need < minFree {
			return fmt.Errorf("not enough free space on the cache disk (keeping %d GB free)", cfg.CacheMinFreeGB)
		}
		var id int64
		// Resume belongs to the item, including rewatches and other editions.
		// Build the qualifying set once per eviction, only under space pressure.
		if err := c.db().QueryRow(`SELECT c.file_id FROM cache_entries c JOIN files f ON f.id=c.file_id
   WHERE c.last_access < ?
   ORDER BY f.item_id IN (SELECT item_id FROM user_data WHERE position>0 AND last_played>=?),
   c.last_access,c.file_id LIMIT 1`, cutoff, now.Add(-7*24*time.Hour).Unix()).Scan(&id); err != nil {
			return err
		}
		if id == evicted {
			// Its row didn't go (a database error): stop rather than spin.
			return fmt.Errorf("could not evict cached file %d", id)
		}
		evicted = id
		c.log.Infof("cache: evicting file %d to make room", id)
		c.Remove(id)
	}
}

func (c *Cache) worker() {
	t := time.NewTicker(reconcileEvery)
	defer t.Stop()
	for {
		c.mu.Lock()
		if c.recheck {
			c.recheck = false
			c.mu.Unlock()
			c.reconcile()
			continue
		}
		if len(c.queue) == 0 {
			c.mu.Unlock()
			select {
			case <-c.wake:
			case <-t.C:
				c.mu.Lock()
				c.recheck = true
				c.mu.Unlock()
			}
			continue
		}
		job := c.queue[0]
		c.queue = c.queue[1:]
		job.Started = time.Now().Unix()
		ctx, cancel := context.WithCancel(context.Background())
		c.current, c.cancel = &job, cancel
		c.mu.Unlock()

		err := c.copy(ctx, &job)
		c.mu.Lock()
		if errors.Is(err, errAside) && ctx.Err() == nil {
			// After the copy it made way for, which playingNext put first.
			job.Started, job.Done, job.Speed, job.state, job.paused = 0, 0, 0, nil, 0
			c.queue = slices.Insert(c.queue, min(1, len(c.queue)), job)
		}
		cancel()
		c.current, c.cancel = nil, nil
		failed := err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, errAside)
		if failed {
			c.lastErr = fmt.Sprintf("%s: %v", job.Name, err)
			c.failed[job.FileID] = failure{size: job.Size, mtime: job.mtime, until: time.Now().Add(retryFailedAfter)}
		} else if err == nil {
			delete(c.failed, job.FileID)
		}
		c.mu.Unlock()
		if failed {
			c.log.Warnf("cache: %s: %v (not retried for %s unless asked)", job.Name, err, retryFailedAfter)
		}
		// Once the job is no longer current, so the hook sees the file as
		// cached and not pending.
		if err == nil && c.OnCached != nil {
			c.OnCached(job.FileID)
		}
	}
}

func (c *Cache) copy(ctx context.Context, job *Job) error {
	if !c.enabled() {
		return context.Canceled
	}
	f, err := c.st.File(job.FileID)
	if err != nil {
		return err
	}
	// A copy of an older version of this file goes first (Remove would
	// cancel this very job).
	c.mu.Lock()
	old, had := c.ready[f.ID]
	delete(c.ready, f.ID)
	c.mu.Unlock()
	if had {
		os.Remove(old.path)
		c.db().Exec(`DELETE FROM cache_entries WHERE file_id=?`, f.ID)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := c.Dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	job.src = f.Path
	dst, tmp := c.copyPaths(f)
	src, err := os.Open(f.Path)
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := os.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	// The part file exists from here on, still empty, so a stream opened
	// while the copy waits moves to it once it fills.
	if err = c.settled(ctx, job); err == nil {
		// Nothing is evicted for a copy that would only wait.
		err = c.yield(ctx, job)
	}
	if err == nil {
		err = c.makeRoom(f.Size)
	}
	if err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	c.mu.Lock()
	job.paused = 0 // the time is counted from here
	c.mu.Unlock()
	start := time.Now()
	c.log.Infof("cache: copying %s (%d MB, %s)", job.Name, f.Size>>20, job.Reason)
	if f.Info != nil {
		job.dur = f.Info.Duration
	}
	err = c.copyLimited(ctx, out, src, job)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		if st, e := os.Stat(tmp); e != nil || st.Size() != f.Size {
			err = fmt.Errorf("size mismatch after copy")
		}
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	now := time.Now().Unix()
	if _, err := c.db().Exec(`INSERT INTO cache_entries(file_id,path,size,src_mtime,added_at,last_access,reason) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(file_id) DO UPDATE SET path=excluded.path,size=excluded.size,src_mtime=excluded.src_mtime,
		added_at=excluded.added_at,last_access=excluded.last_access,
		reason = excluded.reason`,
		f.ID, dst, f.Size, f.Mtime, now, now, job.Reason); err != nil {
		os.Remove(dst)
		return err
	}
	c.mu.Lock()
	c.ready[f.ID] = copyInfo{path: dst, size: f.Size, mtime: f.Mtime}
	c.mu.Unlock()
	secs := time.Since(start).Seconds()
	note := ""
	if job.paused > 0 {
		note = fmt.Sprintf(", paused %.0fs for playback", job.paused.Seconds())
	}
	if job.state != nil && job.state.moves > 0 {
		note += fmt.Sprintf(", moved %d times to follow playback", job.state.moves)
	}
	c.log.Infof("cache: cached %s in %.0fs (%.1f MB/s%s)", job.Name, secs, float64(f.Size)/1e6/max(secs-job.paused.Seconds(), 0.001), note)
	return nil
}

// copyLimited copies the file in the order copyState picks, with a simple
// rate limit so playback from the same disk keeps priority.
func (c *Cache) copyLimited(ctx context.Context, dst, src *os.File, job *Job) error {
	if err := dst.Truncate(job.Size); err != nil {
		return err
	}
	c.mu.Lock()
	job.state = newCopyState()
	c.mu.Unlock()
	buf := make([]byte, chunk)
	start := time.Now()
	// Reads that only fill the SSD for later (prefetching the next
	// episode, a copy asked for by hand) take the idle I/O class, so they
	// never slow down playback reading the same drive; the copy of a file
	// being played is urgent and doesn't.
	prio := proc.PinIO()
	defer prio.Release()
	// The copy passes through the page cache once and is never read back
	// through it: dropping it keeps the memory for everything else (on a
	// 2 GB Pi copies pushed other memory out to swap).
	pages := &pageDropper{src: src, dst: dst}
	defer pages.flush()
	var checked time.Time
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := c.yield(ctx, job); err != nil {
			return err
		}
		if time.Since(checked) >= followEvery {
			checked = time.Now()
			prio.SetIdle(!c.follow(job))
		}
		c.mu.Lock()
		from, to, ok := job.state.next(job.Size)
		c.mu.Unlock()
		if !ok {
			return nil
		}
		n, err := src.ReadAt(buf[:to-from], from)
		if n == 0 {
			if err == nil || err == io.EOF {
				err = fmt.Errorf("file shorter than %d bytes", job.Size)
			}
			return err
		}
		if _, err := dst.WriteAt(buf[:n], from); err != nil {
			return err
		}
		pages.add(from, from+int64(n))
		c.mu.Lock()
		job.state.add(from, from+int64(n))
		job.state.cursor = from + int64(n)
		done := job.state.total()
		elapsed := time.Since(start).Seconds() - job.paused.Seconds()
		job.Done = done
		if elapsed > 0 {
			job.Speed = float64(done) / elapsed
		}
		c.mu.Unlock()
		if limit := c.st.Config().CacheSpeedMBs; limit > 0 {
			want := float64(done) / (float64(limit) * 1e6)
			if d := want - elapsed; d > 0 {
				t := time.NewTimer(time.Duration(d * float64(time.Second)))
				select {
				case <-ctx.Done():
					t.Stop()
					return ctx.Err()
				case <-t.C:
				}
			}
		}
	}
}

// asideAfter is how long a copy is held before it makes way for another:
// what it has copied is lost then, so not for a short pause.
const asideAfter = 10 * time.Second

// errAside ends a copy that makes way for one of a file being played.
var errAside = errors.New("made way for the copy of a file being played")

func (c *Cache) isPlaying(fileID int64) bool {
	if c.Playing == nil {
		return false
	}
	_, ok := c.Playing(fileID)
	return ok
}

// held reports whether a copy should wait: playback of another file is
// waiting on the same drive (Contended), or the server or a drive the copy
// uses is overloaded. That doesn't stop the copy of a file being played: it is what
// moves the playback off the busy drive.
func (c *Cache) held(job *Job) bool {
	return c.Contended != nil && c.Contended(job.FileID) ||
		c.Overloaded != nil && (c.Overloaded(job.src) || c.Overloaded(c.Dir())) && !c.isPlaying(job.FileID)
}

// playingNext reports whether the copy of a file being played waits behind
// the current one, and moves it to the front of the queue.
func (c *Cache) playingNext() bool {
	c.mu.Lock()
	queued := slices.Clone(c.queue)
	c.mu.Unlock()
	for _, q := range queued {
		if !c.isPlaying(q.FileID) {
			continue
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		i := slices.IndexFunc(c.queue, func(j Job) bool { return j.FileID == q.FileID })
		if i < 0 {
			return false
		}
		j := c.queue[i]
		c.queue = slices.Insert(slices.Delete(c.queue, i, i+1), 0, j)
		return true
	}
	return false
}

// yield waits while the copy is held. The first pause of a job is logged;
// the total shows in the "cached" line. Copies run one at a time, so one
// held for c.aside makes way (errAside) if a file being played waits for
// its own copy.
func (c *Cache) yield(ctx context.Context, job *Job) error {
	if !c.held(job) {
		return nil
	}
	from := time.Now()
	if job.paused == 0 {
		c.log.Infof("cache: pausing the copy of %s at %d of %d MB to relieve disk or server load", job.Name, job.Done>>20, job.Size>>20)
	}
	c.mu.Lock()
	job.Waiting = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		job.Waiting = false
		job.paused += time.Since(from)
		c.mu.Unlock()
	}()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for c.held(job) {
		if time.Since(from) >= c.aside && !c.isPlaying(job.FileID) && c.playingNext() {
			c.log.Infof("cache: the copy of %s makes way for a title being played", job.Name)
			return errAside
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return nil
}

// OnDisable drops queued work when the cache is switched off.
func (c *Cache) OnDisable() {
	c.mu.Lock()
	c.queue = nil
	if c.cancel != nil {
		c.cancel()
	}
	c.mu.Unlock()
}

// Reconcile re-reads the directory (e.g. after the cache dir changed). The
// worker does it between copies, so a copy finishing meanwhile isn't lost.
func (c *Cache) Reconcile() {
	c.mu.Lock()
	c.recheck = true
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}
