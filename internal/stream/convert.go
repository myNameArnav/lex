package stream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"lex/internal/fsx"
	"lex/internal/logx"
	"lex/internal/proc"
	"lex/internal/quiet"
	"lex/internal/store"
)

// Converter makes copies of films for phones to keep: smaller ones, and ones
// a phone can play at all. Nobody is watching them, so it works like the
// other background jobs: one at a time, at the lowest priority, in quiet
// hours, and only while nothing plays. It uses a transcode slot, and gives it
// up as soon as a viewer needs it.
//
// A copy is made in segments, so that after an interruption it goes on with
// the next one. They are then joined into one MP4, which a phone fetches with
// range requests. It is deleted once the phone has it, or when nobody asked
// for it for keepCopy.
type Converter struct {
	St  *store.Store
	Log *logx.Logger
	FF  FFInfo
	// Dir holds a folder per copy: "<file>-<mtime>.<kbps>.<audio>".
	Dir   string
	Slots *Transcodes
	Gate  *quiet.Gate
	store.Source
	// Free is the free space on Dir's disk in bytes, or false if unknown.
	Free func() (int64, bool)

	mu    sync.Mutex
	jobs  map[string]*copyJob
	wake  chan struct{}
	job   *copyJob           // worked on, or waiting for the disk
	runs  bool               // ... and no longer waiting
	pause context.CancelFunc // ends that
	ended sync.WaitGroup     // ... has
	stop  bool
}

const (
	keepCopy = 3 * 24 * time.Hour
	// maxUnfetched is how many finished copies may wait for one person's
	// phone before no more are made for them, so that a phone that is away
	// doesn't fill the disk.
	maxUnfetched = 3
	// spareSpace stays free on the disk.
	spareSpace = 2 << 30

	copyFile = "video.mp4"
	jobFile  = "job.json"
)

// CopySpec is a copy someone wants.
type CopySpec struct {
	FileID int64 `json:"fileId"`
	Mtime  int64 `json:"mtime"`
	// Kbps is the picture's bitrate. 0 keeps the picture, and only converts
	// the sound and the container.
	Kbps  int `json:"kbps"`
	Audio int `json:"audio"` // stream index, -1 without sound
}

func (c CopySpec) name() string {
	return fmt.Sprintf("%d-%d.%d.%d", c.FileID, c.Mtime, c.Kbps, c.Audio)
}

// CopyStatus is how far a copy is.
type CopyStatus struct {
	// State is waiting, converting, ready or failed.
	State string `json:"state"`
	// Reason is why it waits: quiet (hours), playing, load, space, fetch
	// (earlier copies weren't fetched yet) or queue.
	Reason string `json:"reason,omitempty"`
	// From is when quiet hours begin, in unix seconds.
	From    int64   `json:"from,omitempty"`
	Percent float64 `json:"percent"`
	// Size is the finished copy's, or an estimate until then.
	Size int64 `json:"size"`
}

// copyJob is saved as jobFile, so that the work goes on after a restart.
type copyJob struct {
	CopySpec
	Added int64 `json:"added"`
	// Users who want it, and when they last asked.
	Users map[int64]int64 `json:"users"`
	// Made is how its segments were encoded. Others don't fit to them.
	Made string `json:"made"`

	saved    time.Time
	ready    bool
	failed   bool
	dropped  bool
	percent  float64
	noHW, sw bool // the hardware decoder or encoder failed on it
}

// Start finds the copies from before and begins to work.
func (c *Converter) Start() {
	c.load()
	go c.loop()
}

func (c *Converter) load() {
	os.MkdirAll(c.Dir, 0o755)
	c.mu.Lock()
	c.init()
	for _, e := range fsx.List(c.Dir) {
		j := &copyJob{}
		b, err := os.ReadFile(filepath.Join(c.Dir, e.Name, jobFile))
		if err != nil || json.Unmarshal(b, j) != nil || j.name() != e.Name || len(j.Users) == 0 {
			fsx.Remove(c.Dir, e.Name)
			continue
		}
		_, err = os.Stat(c.path(j, copyFile))
		j.ready = err == nil
		c.jobs[e.Name] = j
	}
	c.mu.Unlock()
}

func (c *Converter) init() {
	if c.jobs == nil {
		c.jobs, c.wake = map[string]*copyJob{}, make(chan struct{}, 1)
	}
}

func (c *Converter) path(j *copyJob, name string) string {
	return filepath.Join(c.Dir, j.name(), name)
}

// Want asks for a copy of f for a user and says how far it is. To ask again
// changes nothing, except that the copy is kept for longer.
func (c *Converter) Want(f *store.File, kbps, audio int, uid int64) (CopyStatus, error) {
	spec := CopySpec{f.ID, f.Mtime, kbps, audio}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.init()
	j := c.jobs[spec.name()]
	if j == nil {
		j = &copyJob{CopySpec: spec, Added: time.Now().UnixNano(), Users: map[int64]int64{}}
		if err := os.MkdirAll(filepath.Join(c.Dir, spec.name()), 0o755); err != nil {
			return CopyStatus{}, err
		}
		c.jobs[spec.name()] = j
		c.poke()
	}
	c.asked(j, uid)
	return c.status(j, f), nil
}

// asked notes that uid still wants j (c.mu held).
func (c *Converter) asked(j *copyJob, uid int64) {
	_, known := j.Users[uid]
	j.Users[uid] = time.Now().Unix()
	// Not on every question: phones ask every few seconds while they wait.
	if !known || time.Since(j.saved) > time.Hour {
		c.save(j)
	}
}

func (c *Converter) save(j *copyJob) {
	b, _ := json.Marshal(j)
	if err := writeAtomic(c.path(j, jobFile), b); err != nil {
		c.Log.Warnf("offline copy: %v", err)
	}
	j.saved = time.Now()
}

func (c *Converter) status(j *copyJob, f *store.File) CopyStatus {
	st := CopyStatus{State: "waiting", Percent: j.percent, Size: copySize(f, j.CopySpec)}
	switch {
	case j.ready:
		st.State, st.Percent = "ready", 100
		if fi, err := os.Stat(c.path(j, copyFile)); err == nil {
			st.Size = fi.Size()
		}
	case j.failed:
		st.State = "failed"
	case c.job == j && c.runs:
		st.State = "converting"
	default:
		held, from := c.held(f)
		switch {
		case held != "":
			st.Reason, st.From = held, from
		case c.next() != j:
			st.Reason = "queue"
			if c.unfetched(j) {
				st.Reason = "fetch"
			}
		case !c.fits(j, f):
			st.Reason = "space"
		default:
			st.Reason = "queue" // for the disk, or a few seconds after playback
		}
	}
	return st
}

// copySize estimates a copy's size in bytes.
func copySize(f *store.File, c CopySpec) int64 {
	if f.Info == nil {
		return 0
	}
	kbps := c.Kbps
	if kbps == 0 {
		if v := f.Info.Video(); v != nil {
			kbps = CopyKbps(f.Info, v, 0)
		}
	}
	return int64(float64(kbps+192) * 125 * f.Info.Duration)
}

// Open opens a finished copy. mtime is part of its identity.
func (c *Converter) Open(f *store.File, kbps, audio int, uid int64) (*os.File, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	j := c.jobs[CopySpec{f.ID, f.Mtime, kbps, audio}.name()]
	if j == nil || !j.ready {
		return nil, os.ErrNotExist
	}
	c.asked(j, uid)
	return os.Open(c.path(j, copyFile))
}

// Done says that uid has the copy, or doesn't want it any more.
func (c *Converter) Done(f *store.File, kbps, audio int, uid int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	j := c.jobs[CopySpec{f.ID, f.Mtime, kbps, audio}.name()]
	if j == nil {
		return
	}
	delete(j.Users, uid)
	// A failed one goes for everybody: whoever asks next tries it again.
	if len(j.Users) == 0 || j.failed {
		c.drop(j)
	} else {
		c.save(j)
	}
	c.poke()
}

// Forget drops every copy of a file, which is gone or was replaced.
func (c *Converter) Forget(fileID int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, j := range c.jobs {
		if j.FileID == fileID {
			c.drop(j)
		}
	}
}

// drop deletes a copy (c.mu held), and ends the work on it. Work on another
// one goes on.
func (c *Converter) drop(j *copyJob) {
	j.dropped = true
	delete(c.jobs, j.name())
	if c.job == j {
		c.pause()
	}
	if err := fsx.Remove(c.Dir, j.name()); err != nil {
		c.Log.Warnf("offline copy: %v", err)
	}
}

// Yield ends the current run at once, because someone starts to watch. It
// goes on once they are done.
func (c *Converter) Yield() {
	c.mu.Lock()
	if c.pause != nil {
		c.pause()
	}
	c.mu.Unlock()
}

// Close ends the work, for when the server stops.
func (c *Converter) Close() {
	c.mu.Lock()
	c.stop = true
	c.mu.Unlock()
	c.Yield()
	c.ended.Wait()
}

func (c *Converter) poke() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// held says why no run may start now, or "".
func (c *Converter) held(f *store.File) (reason string, from int64) {
	if reason, from = c.halted(); reason == "" && c.Gate.Constrained(c.Path(f)) {
		return "load", 0
	}
	return reason, from
}

// halted says why not even a run that is under way may go on. Load isn't a
// reason: the run causes much of it itself.
func (c *Converter) halted() (reason string, from int64) {
	if c.Busy != nil && c.Busy() {
		return "playing", 0
	}
	if st := c.Gate.Status(); !st.Open {
		return "quiet", st.NextStart
	}
	return "", 0
}

// unfetched reports that everyone who wants j has to fetch earlier copies
// first.
func (c *Converter) unfetched(j *copyJob) bool {
	for u := range j.Users {
		n := 0
		for _, o := range c.jobs {
			if _, wants := o.Users[u]; wants && o.ready {
				n++
			}
		}
		if n < maxUnfetched {
			return false
		}
	}
	return true
}

// next is the copy to work on, or nil (c.mu held).
func (c *Converter) next() *copyJob {
	var first *copyJob
	for _, j := range c.jobs {
		if !j.ready && !j.failed && !c.unfetched(j) && (first == nil || j.Added < first.Added) {
			first = j
		}
	}
	return first
}

// fits: the segments and the film joined from them need the space twice.
func (c *Converter) fits(j *copyJob, f *store.File) bool {
	if c.Free == nil {
		return true
	}
	free, ok := c.Free()
	need := copySize(f, j.CopySpec)
	if j.Kbps > 0 {
		need *= 2
	}
	return !ok || free-int64(float64(need)*(1-j.percent/100)) >= spareSpace
}

func (c *Converter) loop() {
	for {
		c.expire()
		c.mu.Lock()
		j := c.next()
		c.mu.Unlock()
		if j == nil {
			c.wait(10 * time.Minute)
			continue
		}
		f, err := c.St.File(j.FileID)
		if err != nil || f.Mtime != j.Mtime || f.Info == nil {
			if err == nil || errors.Is(err, store.ErrNotFound) {
				c.Forget(j.FileID)
			} else {
				c.wait(time.Minute)
			}
			continue
		}
		c.mu.Lock()
		held, _ := c.held(f)
		ok := held == "" && c.fits(j, f)
		c.mu.Unlock()
		if !ok {
			c.wait(10 * time.Second)
			continue
		}
		start := time.Now()
		err = c.make(j, f)
		c.mu.Lock()
		switch {
		case j.dropped:
			// The last of its files may have been written meanwhile.
			if c.jobs[j.name()] == nil {
				fsx.Remove(c.Dir, j.name())
			}
		case err == nil:
			j.ready = true
			c.Log.Infof("offline copy of %s is ready (this run took %s)", filepath.Base(f.Path), time.Since(start).Round(time.Second))
		case errors.Is(err, proc.ErrYielded):
			c.Log.Debugf("offline copy of %s paused at %.0f%%", filepath.Base(f.Path), j.percent)
		case !c.fits(j, f):
			c.Log.Warnf("offline copy of %s waits for space: %v", filepath.Base(f.Path), err)
		default:
			j.failed = true
			c.Log.Warnf("offline copy of %s: %v", filepath.Base(f.Path), err)
		}
		c.mu.Unlock()
		if errors.Is(err, proc.ErrYielded) {
			c.wait(5 * time.Second)
		}
	}
}

func (c *Converter) wait(d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-c.wake:
	case <-t.C:
	}
}

// expire drops copies nobody asked for in a while.
func (c *Converter) expire() {
	c.mu.Lock()
	defer c.mu.Unlock()
	old := time.Now().Add(-keepCopy).Unix()
	for _, j := range c.jobs {
		if !slices.ContainsFunc(mapValues(j.Users), func(at int64) bool { return at > old }) {
			c.Log.Infof("offline copy of file %d dropped: nobody fetched it", j.FileID)
			c.drop(j)
		}
	}
}

func mapValues(m map[int64]int64) []int64 {
	out := make([]int64, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

// make works on j until it is done, fails or has to make way (ErrYielded).
func (c *Converter) make(j *copyJob, f *store.File) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.mu.Lock()
	if j.dropped || c.stop {
		c.mu.Unlock()
		return proc.ErrYielded
	}
	c.job, c.pause = j, cancel
	c.ended.Add(1)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.job, c.runs, c.pause = nil, false, nil
		c.ended.Done()
		c.mu.Unlock()
	}()
	release, err := proc.AcquireDisk(ctx)
	if err != nil {
		return proc.ErrYielded
	}
	defer release()
	// It may have waited long for that.
	if held, _ := c.held(f); held != "" {
		return proc.ErrYielded
	}
	c.mu.Lock()
	c.runs = true
	c.mu.Unlock()
	for {
		err := c.attempt(ctx, j, f)
		cfg := c.St.Config()
		switch {
		case err == nil || errors.Is(err, proc.ErrYielded):
			return err
		case ctx.Err() != nil:
			return proc.ErrYielded
		case f.Info.Video() == nil:
			return err
		case !j.noHW && j.Kbps > 0 && cfg.HWDecode && c.FF.HEVCHWDecode && f.Info.Video().Codec == "hevc":
			j.noHW = true
		case !j.sw && j.Kbps > 0 && c.FF.V4L2Device && HWEncode(cfg, Params{}):
			j.sw = true
		default:
			return err
		}
		c.Log.Warnf("offline copy of %s: %v; trying in software", filepath.Base(f.Path), err)
	}
}

func (c *Converter) attempt(ctx context.Context, j *copyJob, f *store.File) error {
	cfg := c.St.Config()
	v := f.Info.Video()
	if v == nil {
		return errors.New("no video")
	}
	a := f.Info.StreamByIndex(j.Audio)
	p := Params{FileID: f.ID, VideoCopy: j.Kbps == 0, Audio: j.Audio, Burn: -1, Bitrate: j.Kbps, Channels: cfg.AudioChannels, SW: j.sw, HW: !j.noHW && cfg.HWDecode && c.FF.HEVCHWDecode, Input: c.Path(f)}
	if a != nil && a.Channels > 0 && a.Channels < p.Channels {
		p.Channels = a.Channels
	}
	if p.VideoCopy {
		if !cfg.EnableRemux {
			return errors.New("repackaging is turned off")
		}
		args, err := buildArgs(cfg, c.FF, f, p)
		if err != nil {
			return err
		}
		return c.finish(ctx, j, f, append(args[:slices.Index(args, "-map_metadata")], "-map_metadata", "-1", "-map_chapters", "-1", "-sn", "-dn"), nil, f.Info.StartTime, 0)
	}
	if !cfg.EnableTranscode {
		return errors.New("transcoding is turned off")
	}
	if !c.FF.V4L2Device && cfg.VideoEncoder == "h264_v4l2m2m" {
		cfg.VideoEncoder = "libx264"
	}
	p.Height = heightForBitrate(j.Kbps)
	LimitParams(&p, cfg, f.Info, false)
	bounds := evenBounds(f.Info.Duration)
	total := len(bounds) - 1
	made := fmt.Sprintf("%dp %v", p.Height, HWEncode(cfg, p))
	if j.Made != made {
		c.clear(j, func(name string) bool { return name != jobFile })
		c.mu.Lock()
		j.Made = made
		if !j.dropped {
			c.save(j)
		}
		c.mu.Unlock()
	}
	dir := filepath.Join(c.Dir, j.name())
	// Each run has a folder of its own: after a crash, the ffmpeg from
	// before may still be writing to the last one.
	have := func() (segs []string) {
		at := map[int]string{}
		runs, _ := filepath.Glob(filepath.Join(dir, "run-*"))
		for _, r := range runs {
			done := map[int]bool{}
			readSegmentList(filepath.Join(r, "list.csv"), done)
			for n := range done {
				at[n] = filepath.Join(r, strconv.Itoa(n)+".ts")
			}
		}
		for at[len(segs)] != "" {
			segs = append(segs, at[len(segs)])
		}
		return segs
	}
	segs := have()
	if seg := len(segs); seg < total {
		owner := "offline:" + j.name()
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		if !c.Slots.AcquireBackground(owner, cfg.MaxTranscodes, cancel) {
			return proc.ErrYielded
		}
		defer c.Slots.Release(owner)
		run := filepath.Join(dir, fmt.Sprintf("run-%d", time.Now().UnixNano()))
		if err := os.Mkdir(run, 0o755); err != nil {
			return err
		}
		args, err := segmentArgs(cfg, c.FF, f, p, bounds, seg, run, "list.csv", "ts")
		if err != nil {
			return err
		}
		percent := func() { c.progress(j, 95*float64(len(have()))/float64(total)) }
		percent()
		err = c.run(ctx, args, nil, percent)
		if err != nil {
			return err
		}
		// Files can say that they are a little longer than they are.
		if segs = have(); len(segs) == 0 || len(segs) < total-1 && float64(len(segs)) < .98*float64(total) {
			return fmt.Errorf("ffmpeg made only %d of %d segments", len(segs), total)
		}
	}
	files := &chain{names: segs}
	defer files.Close()
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-nostats", "-progress", "pipe:3", "-stats_period", "1",
		"-copyts", "-f", "mpegts", "-i", "pipe:0", "-map", "0", "-c", "copy"}
	if a != nil {
		args = append(args, "-bsf:a", "aac_adtstoasc")
	}
	return c.finish(ctx, j, f, args, files, hlsClock+f.Info.StartTime, 95)
}

// finish writes the copy itself, with its first moment at 0 as in the file.
func (c *Converter) finish(ctx context.Context, j *copyJob, f *store.File, args []string, in io.Reader, zero, from float64) error {
	tmp := c.path(j, fmt.Sprintf("video-%d.tmp", time.Now().UnixNano()))
	args = append(args, "-output_ts_offset", strconv.FormatFloat(-zero, 'f', 3, 64), "-max_muxing_queue_size", "4096", "-f", "mp4", "-y", tmp)
	size := float64(max(copySize(f, j.CopySpec), 1))
	err := c.run(ctx, args, in, func() {
		if fi, err := os.Stat(tmp); err == nil {
			c.progress(j, from+(99-from)*min(float64(fi.Size())/size, 1))
		}
	})
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, c.path(j, copyFile)); err != nil {
		return err
	}
	c.clear(j, func(name string) bool { return name != jobFile && name != copyFile })
	return nil
}

func (c *Converter) progress(j *copyJob, percent float64) {
	c.mu.Lock()
	j.percent = percent
	c.mu.Unlock()
}

// run runs ffmpeg until it is done or something else should have the machine.
func (c *Converter) run(ctx context.Context, args []string, in io.Reader, tick func()) error {
	cmd := exec.CommandContext(ctx, c.FF.Path, args...)
	cmd.Stdin = in
	cmd.WaitDelay = 3 * time.Second
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := proc.RunBackground(cmd, 5*time.Minute, func() bool {
		tick()
		why, _ := c.halted()
		return why != ""
	})
	CheckHWFallback("offline copy", args, stderr.String())
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil || errors.Is(err, proc.ErrYielded):
		return proc.ErrYielded
	}
	return fmt.Errorf("%w %s", err, strings.TrimSpace(stderr.String()))
}

// clear deletes the files of j that which names.
func (c *Converter) clear(j *copyJob, which func(name string) bool) {
	dir := filepath.Join(c.Dir, j.name())
	for _, e := range fsx.List(dir) {
		if which(e.Name) {
			fsx.Remove(dir, e.Name)
		}
	}
}

// chain reads files one after the other, with one of them open at a time.
type chain struct {
	names []string
	open  *os.File
}

func (c *chain) Read(b []byte) (int, error) {
	for {
		if c.open == nil {
			if len(c.names) == 0 {
				return 0, io.EOF
			}
			f, err := os.Open(c.names[0])
			if err != nil {
				return 0, err
			}
			c.open, c.names = f, c.names[1:]
		}
		n, err := c.open.Read(b)
		if err != io.EOF {
			return n, err
		}
		c.Close()
		if n > 0 {
			return n, nil
		}
	}
}

func (c *chain) Close() {
	if c.open != nil {
		c.open.Close()
		c.open = nil
	}
}

// CopyOverLimit reports whether a copy is too large to send to someone away
// from home: a film of that bitrate couldn't be streamed there either.
func CopyOverLimit(cfg store.Config, info *store.MediaInfo, kbps int, remote bool) bool {
	if !remote || info == nil || info.Video() == nil {
		return false
	}
	if kbps == 0 {
		kbps = CopyKbps(info, info.Video(), AudioBitrate(cfg, cfg.AudioChannels))
	}
	return overLimit(kbps, cfg.RemoteMaxBitrate)
}
