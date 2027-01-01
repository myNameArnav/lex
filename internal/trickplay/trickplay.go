// Package trickplay generates seek-bar preview thumbnails ("trickplay"):
// sprite sheets of small frames taken every few seconds.
package trickplay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"lex/internal/fsx"
	"lex/internal/logx"
	"lex/internal/proc"
	"lex/internal/quiet"
	"lex/internal/store"
	"lex/internal/stream"
)

const (
	cols = 10
	rows = 10
)

type Meta struct {
	Interval int `json:"interval"` // seconds per thumbnail
	Width    int `json:"width"`
	Height   int `json:"height"`
	Cols     int `json:"cols"`
	Rows     int `json:"rows"`
	Count    int `json:"count"`
	Sheets   int `json:"sheets"`
	// Version names this generation of the sheets (the file's mtime). The
	// sheet URLs carry it because they're cached as immutable and SQLite
	// reuses a deleted file's id: without it a new file would show the old
	// file's thumbnails from the browser cache.
	Version int64 `json:"version"`
}

type Status struct {
	Enabled bool   `json:"enabled"`
	Running bool   `json:"running"`
	Paused  bool   `json:"paused"`  // waiting for playback to finish, or
	Loaded  bool   `json:"loaded"`  // while paused: for the drive or server to be less busy
	Waiting bool   `json:"waiting"` // waiting for quiet hours
	Current string `json:"current"`
	Done    int    `json:"done"`
	Pending int    `json:"pending"`
	Failed  int    `json:"failed"`
}

type Generator struct {
	st     *store.Store
	log    *logx.Logger
	ffmpeg string
	dir    string

	// Source resolves the path to read; while it's Busy (playback), only
	// files read from the SSD cache are worked on.
	store.Source
	HWDecode func() bool
	Gate     *quiet.Gate // quiet hours; nil runs any time

	mu       sync.Mutex
	status   Status
	pause    context.CancelFunc
	priority []int64
	wake     chan struct{}
	failed   map[int64]time.Time
}

func New(st *store.Store, log *logx.Logger, ffmpeg, dir string) *Generator {
	os.MkdirAll(dir, 0o755)
	return &Generator{st: st, log: log, ffmpeg: ffmpeg, dir: dir, wake: make(chan struct{}, 1), failed: map[int64]time.Time{}}
}

func (g *Generator) fileDir(f *store.File) string {
	return filepath.Join(g.dir, fmt.Sprintf("%d-%d", f.ID, f.Mtime))
}

// Dir is the folder previews are stored in.
func (g *Generator) Dir() string { return g.dir }

// Forget removes the previews of every version of a file (it was removed
// from the library or replaced).
func (g *Generator) Forget(fileID int64) {
	for _, e := range fsx.List(g.dir) {
		if v, ok := fsx.ParseVersion(e.Name); ok && v.ID == fileID && e.Dir {
			fsx.Remove(g.dir, e.Name)
		}
	}
	g.mu.Lock()
	delete(g.failed, fileID)
	g.mu.Unlock()
}

// Sweep removes preview folders whose file is gone or has changed since
// (keyed "<id>-<mtime>", plus ".tmp" while generating). current maps file
// ids to their mtime; entries modified after cutoff are kept, so a file
// added after current was read is never mistaken for an orphan.
func (g *Generator) Sweep(current map[int64]int64, cutoff time.Time) (removed int) {
	for _, e := range fsx.List(g.dir) {
		v, ok := fsx.ParseVersion(e.Name)
		if !ok || !e.Dir || e.ModTime.After(cutoff) {
			continue
		}
		if m, live := current[v.ID]; live && m == v.Mtime {
			continue
		}
		if fsx.Remove(g.dir, e.Name) == nil {
			removed++
		}
	}
	return removed
}

// Meta returns the previews for a file, if generated.
func (g *Generator) Meta(f *store.File) (*Meta, string, error) {
	dir := g.fileDir(f)
	b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return nil, "", err
	}
	var m Meta
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, "", err
	}
	m.Version = f.Mtime
	return &m, dir, nil
}

func (g *Generator) Status() Status {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.status
	s.Enabled = g.st.Config().TrickplayEnabled
	return s
}

// Trigger wakes the worker (e.g. after a library scan).
func (g *Generator) Trigger() {
	select {
	case g.wake <- struct{}{}:
	default:
	}
}

// ScheduleChanged interrupts the current file as well as waking the queue.
// The worker may be waiting for disk access or already decoding.
func (g *Generator) ScheduleChanged() {
	if !g.Gate.Open() {
		g.mu.Lock()
		if g.pause != nil {
			g.pause()
		}
		g.mu.Unlock()
	}
	g.Trigger()
}

// Prioritize moves a file to the front of the queue (it's being watched).
func (g *Generator) Prioritize(fileID int64) {
	g.mu.Lock()
	g.priority = append([]int64{fileID}, removeID(g.priority, fileID)...)
	if len(g.priority) > previewBatch {
		g.priority = g.priority[:previewBatch]
	}
	g.mu.Unlock()
	g.Trigger()
}

const previewBatch = 64

// pending counts missing previews but only keeps the next batch in memory.
// Page by ID so SQLite is free for playback requests between directory checks.
func (g *Generator) pending() ([]*store.File, int) {
	g.mu.Lock()
	failed := maps.Clone(g.failed)
	prio := map[int64]int{}
	for i, id := range g.priority {
		prio[id] = i
	}
	g.mu.Unlock()
	var out []*store.File
	total := 0
	var after int64
	const pageSize = 256
	for {
		files, err := g.st.VideoPage(60, after, pageSize)
		if err != nil {
			g.log.Warnf("trickplay queue: %v", err)
			return nil, 0
		}
		for _, f := range files {
			if t, ok := failed[f.ID]; ok && time.Since(t) < 24*time.Hour {
				continue
			}
			if _, err := os.Stat(filepath.Join(g.fileDir(f), "meta.json")); err == nil {
				continue
			}
			total++
			if g.CanRun(f) && !(g.Gate.Constrained(f.Path) && g.loaded(f)) {
				out = append(out, f)
			}
		}
		sort.SliceStable(out, func(i, j int) bool {
			pi, iok := prio[out[i].ID]
			pj, jok := prio[out[j].ID]
			if iok != jok {
				return iok
			}
			if iok {
				return pi < pj
			}
			return out[i].AddedAt > out[j].AddedAt
		})
		if len(out) > previewBatch {
			clear(out[previewBatch:])
			out = out[:previewBatch]
		}
		if len(files) < pageSize {
			return out, total
		}
		after = files[len(files)-1].ID
	}
}

// Run starts the single worker after its callbacks are configured.
func (g *Generator) Run() {
	<-g.wake // initial idle pass, an import, or a playback priority
	var files []*store.File
	for {
		// Imports, configuration changes and new priorities invalidate a batch.
		select {
		case <-g.wake:
			files = nil
		default:
		}
		if !g.st.Config().TrickplayEnabled {
			files = nil
			g.waitWake(10 * time.Minute)
			continue
		}
		if g.Gate.Constrained("") {
			g.set(func(s *Status) { s.Paused = true; s.Loaded = true; s.Waiting = false })
			files = nil
			g.waitWake(10 * time.Second)
			continue
		}
		if !g.Gate.Open() {
			g.set(func(s *Status) { s.Waiting = true; s.Paused = false })
			if g.waitWake(time.Minute) {
				files = nil
			}
			continue
		}
		if len(files) == 0 {
			var total int
			files, total = g.pending()
			g.set(func(s *Status) { s.Pending = total; s.Paused = false; s.Waiting = false })
			if total == 0 {
				g.waitWake(30 * time.Minute)
				continue
			}
		}
		g.set(func(s *Status) { s.Waiting = false })
		var f *store.File
		for len(files) > 0 {
			c := files[0]
			files = files[1:]
			if g.CanRun(c) && !g.loaded(c) {
				f = c
				break
			}
		}
		if f == nil {
			// Every file left is on a drive that is played from or busy.
			g.set(func(s *Status) { s.Paused = true; s.Loaded = g.Busy == nil || !g.Busy() })
			g.waitWake(20 * time.Second)
			continue
		}
		// pending leaves Info out; generate needs it.
		full, ferr := g.st.File(f.ID)
		if ferr != nil || full.Mtime != f.Mtime || full.Size != f.Size || full.Path != f.Path || full.ProbedAt == 0 || full.Extra != "" || full.Duration < 60 {
			continue
		}
		if full.Info == nil || full.Info.Video() == nil {
			// Removed or re-probed meanwhile: don't pick it again at once.
			g.mu.Lock()
			g.failed[f.ID] = time.Now()
			g.mu.Unlock()
			continue
		}
		f = full
		g.set(func(s *Status) { s.Paused = false; s.Running = true; s.Current = filepath.Base(f.Path) })
		start := time.Now()
		err := g.generate(f, true)
		g.mu.Lock()
		g.status.Running, g.status.Current = false, ""
		if err == errPaused {
			files = nil
			g.mu.Unlock()
			continue
		}
		if err != nil {
			g.failed[f.ID] = time.Now()
			g.status.Failed++
		} else {
			g.status.Done++
		}
		g.status.Pending--
		g.priority = removeID(g.priority, f.ID)
		g.mu.Unlock()
		if err != nil {
			g.log.Warnf("trickplay %s: %v", filepath.Base(f.Path), err)
		} else {
			g.log.Debugf("trickplay %s in %s", filepath.Base(f.Path), time.Since(start).Round(time.Second))
		}
	}
}

// loaded reports whether f should wait until the server or the drive it would
// be read from is less busy.
func (g *Generator) loaded(f *store.File) bool {
	return g.Gate.Constrained(g.Path(f))
}

func removeID(ids []int64, id int64) []int64 {
	out := ids[:0]
	for _, x := range ids {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}

func (g *Generator) set(fn func(*Status)) {
	g.mu.Lock()
	fn(&g.status)
	g.mu.Unlock()
}

func (g *Generator) waitWake(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-g.wake:
		return true
	case <-t.C:
		return false
	}
}

// generate makes the preview sheets for f, decoding HEVC in hardware when
// hw and the Pi's decoder is on; if that decoder makes FFmpeg fail, it
// tries once more in software.
//
// Sheets are written one by one into "<dir>.tmp". Playback or the end of
// quiet hours stops FFmpeg but keeps the sheets already finished, and the
// next run starts after the last of them (see resumeFrom), so a long film
// on a busy server still gets there.
func (g *Generator) generate(f *store.File, hw bool) error {
	run, pause := context.WithCancel(context.Background())
	g.mu.Lock()
	g.pause = pause
	g.mu.Unlock()
	defer func() {
		pause()
		g.mu.Lock()
		g.pause = nil
		g.mu.Unlock()
	}()
	return g.generateAttempt(run, f, hw)
}

func (g *Generator) generateAttempt(run context.Context, f *store.File, hw bool) error {
	// Recheck after registering pause in case the schedule just changed.
	if run.Err() != nil || !g.Gate.Open() {
		return errPaused
	}
	cfg := g.st.Config()
	v := f.Info.Video()
	interval, width := cfg.TrickplayInterval, cfg.TrickplayWidth
	height := width * 9 / 16
	if v.Width > 0 && v.Height > 0 {
		height = int(math.Round(float64(width)*float64(v.Height)/float64(v.Width)/2)) * 2
	}
	count := int(math.Ceil(f.Duration / float64(interval)))
	dir := g.fileDir(f)
	tmp := dir + ".tmp"
	p := params{Interval: interval, Width: width, Height: height}
	done, err := resumeFrom(tmp, p)
	if err != nil {
		return err
	}
	// Each finished sheet covers cols×rows thumbnails.
	skip := done * cols * rows * interval
	if done > 0 {
		g.log.Debugf("trickplay %s: resuming after sheet %d (%s)", filepath.Base(f.Path), done, time.Duration(skip)*time.Second)
	}
	if done > 0 && float64(skip) >= f.Duration {
		return finish(tmp, dir, p, count)
	}
	src := g.Path(f)
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error"}
	if hw && v.Codec == "hevc" && g.HWDecode != nil && g.HWDecode() {
		args = append(args, "-hwaccel", "drm")
	}
	// Decoding only keyframes keeps this cheap; fps= then picks one frame per
	// interval from them. Resuming seeks to the next sheet's first
	// thumbnail: timestamps restart at 0 there, so fps= picks the same
	// frames a run from the start would.
	args = append(args, "-skip_frame", "nokey")
	if skip > 0 {
		args = append(args, "-ss", strconv.Itoa(skip))
	}
	args = append(args, proc.LocalInput(src)...)
	args = append(args, "-an", "-sn", "-dn",
		"-vf", fmt.Sprintf("fps=1/%d,scale=%d:%d:flags=fast_bilinear,tile=%dx%d", interval, width, height, cols, rows),
		"-q:v", "7", "-start_number", strconv.Itoa(done+1), "-f", "image2", filepath.Join(tmp, "%d.jpg"))
	// One whole-file background read at a time (see proc.AcquireDisk).
	release, err := proc.AcquireDisk(run)
	if errors.Is(err, context.Canceled) {
		return errPaused
	}
	if err != nil {
		return err
	}
	if g.loaded(f) || !g.CanRun(f) || !g.Gate.Open() {
		release()
		return errPaused
	}
	ctx, cancel := context.WithTimeout(run, runLimit)
	cmd := exec.CommandContext(ctx, g.ffmpeg, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	// Lowest CPU and I/O priority, and stopped early if someone starts
	// watching or quiet hours end; we'll carry on later.
	err = proc.RunYielding(cmd, func() bool { return !g.CanRun(f) || !g.Gate.Open() })
	timedOut := ctx.Err() != nil
	cancel()
	// Released before a software retry, which takes the slot again.
	release()
	if errors.Is(err, proc.ErrYielded) || (err != nil && run.Err() != nil) {
		return errPaused
	}
	if cmd.Process == nil { // didn't start
		return err
	}
	stream.CheckHWFallback("trickplay", args, stderr.String())
	if err != nil {
		// Out of time: keep what's finished and carry on next time, unless
		// this run finished nothing (it never will).
		if timedOut {
			if n, _ := resumeFrom(tmp, p); n > done {
				return errPaused
			}
		}
		os.RemoveAll(tmp)
		if stream.HWDecodeAborted(args, stderr.String()) {
			return g.generateAttempt(run, f, false)
		}
		return fmt.Errorf("%v %s", err, strings.TrimSpace(stderr.String()))
	}
	return finish(tmp, dir, p, count)
}

// runLimit is how long one run may take.
var runLimit = 45 * time.Minute

// params are the settings a generation's sheets were made with; sheets left
// from a run with other settings can't be resumed.
type params struct {
	Interval int `json:"interval"`
	Width    int `json:"width"`
	Height   int `json:"height"`
}

const paramsFile = "params.json"

// resumeFrom prepares tmp for a run with p and says how many sheets in it
// are already finished: 1.jpg, 2.jpg… in sequence, each a whole JPEG (the
// one FFmpeg was writing when it was stopped may be cut short). Anything
// after them, or anything made with other settings, is removed.
func resumeFrom(tmp string, p params) (int, error) {
	var had params
	if b, err := os.ReadFile(filepath.Join(tmp, paramsFile)); err != nil || json.Unmarshal(b, &had) != nil || had != p {
		os.RemoveAll(tmp)
		if err := os.MkdirAll(tmp, 0o755); err != nil {
			return 0, err
		}
		b, _ := json.Marshal(p)
		return 0, os.WriteFile(filepath.Join(tmp, paramsFile), b, 0o644)
	}
	done := 0
	for wholeJPEG(Sheet(tmp, done+1)) {
		done++
	}
	for _, e := range fsx.List(tmp) {
		if n, err := strconv.Atoi(strings.TrimSuffix(e.Name, ".jpg")); err == nil && strings.HasSuffix(e.Name, ".jpg") && n > done {
			os.Remove(filepath.Join(tmp, e.Name))
		}
	}
	return done, nil
}

// wholeJPEG: the file starts with a JPEG's start-of-image marker and ends
// with its end-of-image marker.
func wholeJPEG(path string) bool {
	fh, err := os.Open(path)
	if err != nil {
		return false
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil || st.Size() < 4 {
		return false
	}
	head, tail := make([]byte, 2), make([]byte, 2)
	if _, err := fh.ReadAt(head, 0); err != nil {
		return false
	}
	if _, err := fh.ReadAt(tail, st.Size()-2); err != nil {
		return false
	}
	return head[0] == 0xFF && head[1] == 0xD8 && tail[0] == 0xFF && tail[1] == 0xD9
}

// finish writes the metadata for the sheets in tmp and moves them into
// place as dir.
func finish(tmp, dir string, p params, count int) error {
	sheets := 0
	for wholeJPEG(Sheet(tmp, sheets+1)) {
		sheets++
	}
	if sheets == 0 {
		os.RemoveAll(tmp)
		return fmt.Errorf("no thumbnails produced")
	}
	if c := sheets * cols * rows; count > c {
		count = c
	}
	m := Meta{Interval: p.Interval, Width: p.Width, Height: p.Height, Cols: cols, Rows: rows, Count: count, Sheets: sheets}
	b, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(tmp, "meta.json"), b, 0o644); err != nil {
		return err
	}
	os.Remove(filepath.Join(tmp, paramsFile))
	os.RemoveAll(dir)
	return os.Rename(tmp, dir)
}

var errPaused = fmt.Errorf("paused for playback or quiet hours")

// Sheet returns the path of sheet n (1-based) for a file.
func Sheet(dir string, n int) string {
	return filepath.Join(dir, strconv.Itoa(n)+".jpg")
}
