// Command lex is a lightweight self-hosted media server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sync/atomic"
	"syscall"
	"time"

	"lex/internal/api"
	"lex/internal/cache"
	"lex/internal/identity"
	"lex/internal/intro"
	"lex/internal/library"
	"lex/internal/logx"
	"lex/internal/meta"
	"lex/internal/quiet"
	"lex/internal/store"
	"lex/internal/stream"
	"lex/internal/sysstats"
	"lex/internal/trickplay"
	ver "lex/internal/version"
	"lex/internal/watch"
	"lex/web"
)

var version = ver.String()

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// Resolve release tools relative to Lex, never the working directory.
func mediaTool(name string) string {
	if exe, err := os.Executable(); err == nil {
		return mediaToolAt(exe, name)
	}
	return name
}

func mediaToolAt(exe, name string) string {
	candidate := filepath.Join(filepath.Dir(exe), "bin", name)
	if path, err := exec.LookPath(candidate); err == nil {
		return path
	}
	return name // resolved through PATH at startup
}

func main() {
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), `Usage: lex [flags] | lex <command>

Run lex on its own to start the server on localhost:8420.

Commands for a running Lex, safe to repeat and with --json for scripts:
  setup       Create the admin, add media folders, let other devices connect
  status      Show addresses, libraries, scans and what's left to do
  library     List, add or remove libraries
  config      Show or change settings
  scan        Look for new and changed files
  api         Call any route of the HTTP API

Commands for Linux release bundles:
  install     Set up and start a systemd service
  lan         Let other devices on your home network connect
  update      Install a newer release, or only look for one with --check
  uninstall   Remove the service and programs, keeping your data
  start, stop, restart, logs   Manage the installed service
  doctor      Check media tools, data and library access
  version     Show the version and build commit
  help        Show this help. "lex help <command>" has the details

Server and maintenance flags:`)
		flag.PrintDefaults()
	}
	addr := flag.String("addr", env("LEX_ADDR", "127.0.0.1:8420"), "listen address")
	dataDir := flag.String("data", env("LEX_DATA", "./data"), "data directory (database, artwork, subtitle cache)")
	ffmpeg := flag.String("ffmpeg", env("LEX_FFMPEG", mediaTool("ffmpeg")), "ffmpeg binary")
	ffprobe := flag.String("ffprobe", env("LEX_FFPROBE", mediaTool("ffprobe")), "ffprobe binary")
	debugLog := flag.Bool("debug", os.Getenv("LEX_DEBUG") == "1", "verbose logging")
	showVersion := flag.Bool("version", false, "print version and exit")
	healthcheck := flag.Bool("healthcheck", false, "check that the server on -addr answers, then exit (for container health checks)")
	restore := flag.String("restore", "", "replace the database in -data with this backup file, then exit (stop Lex first)")
	resetUser := flag.String("reset-password", "", "set a new password for this account (asked for, or read from stdin), sign out its devices, then exit (stop Lex first)")
	flag.Parse()
	if flag.NArg() > 0 {
		if flag.NFlag() > 0 {
			fmt.Fprintln(os.Stderr, "Use either server flags or a command, not both. See lex help.")
			os.Exit(2)
		}
		if err := runCommand(flag.Args()); err != nil {
			os.Exit(exitCode(err, os.Stderr))
		}
		return
	}
	if *showVersion {
		fmt.Println("lex", version)
		return
	}
	if *healthcheck {
		os.Exit(health(*addr))
	}
	if *restore != "" {
		os.Exit(restoreBackup(*addr, *dataDir, *restore))
	}
	if *resetUser != "" {
		os.Exit(resetPassword(*addr, *dataDir, *resetUser, os.Stdin, os.Stdout, os.Stderr))
	}

	// Keep the heap small on low-memory boards unless the user overrides it.
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(128 << 20)
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}

	log := logx.New(1000, *debugLog)
	abs, _ := filepath.Abs(*dataDir)
	st, err := store.Open(abs)
	if err != nil {
		log.Errorf("open database: %v", err)
		os.Exit(1)
	}
	// Register before Close so the watcher and database close before exec.
	restart := make(chan struct{})
	var restarting bool
	exe, exeErr := os.Executable()
	defer func() {
		if restarting {
			if err := syscall.Exec(exe, os.Args, os.Environ()); err != nil {
				log.Errorf("restart: %v", err)
				os.Exit(1)
			}
		}
	}()
	defer st.Close()

	for _, bin := range []*string{ffmpeg, ffprobe} {
		if p, err := exec.LookPath(*bin); err == nil {
			*bin = p
		} else {
			log.Warnf("%s not found in PATH: probing/remuxing/transcoding will not work until it's installed", *bin)
		}
	}
	ff := stream.DetectFFmpeg(*ffmpeg, *ffprobe)
	log.Infof("lex %s starting; data=%s ffmpeg=%s encoders=%v", version, abs, ff.Version, ff.Encoders)

	// Turn on hardware video the first time it's detected (the user can
	// still switch it off in Settings → Transcoding).
	if c := st.Config(); !c.HWAutoDone && (ff.HEVCHWDecode || ff.V4L2Device) {
		if ff.HEVCHWDecode {
			c.HWDecode = true
		}
		if ff.V4L2Device {
			c.VideoEncoder = "h264_v4l2m2m"
		}
		c.HWAutoDone = true
		st.SaveConfig(c)
		log.Infof("hardware video detected: HEVC decode=%v, H.264 encode=%v; enabled", ff.HEVCHWDecode, ff.V4L2Device)
	}
	if ff.HEVCHWDecodeIssue != "" {
		log.Warnf("hardware: HEVC decode unavailable: %s", ff.HEVCHWDecodeIssue)
	}
	stream.HWFallbackLog = log.Warnf
	log.Infof("hardware: HEVC decode available=%v (enabled=%v), H.264 encoder available=%v (using %s)", ff.HEVCHWDecode, st.Config().HWDecode, ff.V4L2Device, st.Config().VideoEncoder)

	images := meta.NewImageCache(filepath.Join(abs, "images"))
	agent := meta.NewAgent(st, images, log)
	scanner := library.NewScanner(st, *ffprobe, log)
	// New and changed files in watched library folders are scanned a few
	// seconds after the copy ends, not at the next periodic scan.
	watcher := watch.New(log, func(libID int64, folder string) {
		log.Infof("watch: files changed in library %d; scanning it", libID)
		scanner.TriggerFolder(libID, folder)
	})
	defer watcher.Close()
	syncWatch := func() {
		var libs []watch.Lib
		if st.Config().WatchFolders {
			all, err := st.Libraries()
			if err != nil {
				return
			}
			for _, l := range all {
				libs = append(libs, watch.Lib{ID: l.ID, Paths: l.Paths})
			}
		}
		watcher.Sync(libs)
	}
	sessions := stream.NewManager(st, log)
	subs := stream.NewSubs(filepath.Join(abs, "subs"), *ffmpeg, *ffprobe, log)
	mediaCache := cache.New(st, log, abs)
	// Background readers use the cached copy when there is one but don't
	// count as playback (hit statistics, eviction order).
	subs.Resolve = mediaCache.Peek
	intros := intro.New(st, log, *ffmpeg)
	intros.Resolve = mediaCache.Peek
	hls := stream.NewHLS(filepath.Join(abs, "hls"), *ffmpeg, log)
	hls.Resolve = mediaCache.Peek
	sessions.OnEnd = hls.Stop
	hls.Slots = sessions.Slots // one transcode limit across MSE and HLS
	hls.Remuxes = sessions.Remuxes
	tricks := trickplay.New(st, log, *ffmpeg, filepath.Join(abs, "trickplay"))
	tricks.Resolve = mediaCache.Peek
	tricks.Busy = func() bool { return sessions.Active() > 0 }
	subs.Busy = tricks.Busy
	intros.Busy = tricks.Busy
	tricks.HWDecode = func() bool { return st.Config().HWDecode && ff.HEVCHWDecode }
	// Quiet hours hold the heavy background work (previews, intro and
	// credits detection) for when nobody is likely to be watching.
	var pressure sysstats.Pressure
	gate := &quiet.Gate{Overloaded: pressure.Held, Settings: func() quiet.Settings { return st.Config().Quiet() }, Busy: tricks.Busy}
	tricks.Gate, intros.Gate = gate, gate
	copies := &stream.Converter{St: st, Log: log, FF: ff, Dir: filepath.Join(abs, "offline"), Slots: sessions.Slots, Gate: gate,
		Source: store.Source{Resolve: mediaCache.Peek, Busy: tricks.Busy},
		Free: func() (int64, bool) {
			_, free, _, _, ok := sysstats.DiskUsage(abs)
			return int64(free), ok
		}}
	sampler := sysstats.New(3*time.Second, time.Hour, func() []string {
		paths := []string{abs, mediaCache.Dir()}
		if lib, err := st.LibraryPaths(); err == nil {
			paths = append(paths, lib...)
		}
		return paths
	}, func() (float64, int) {
		return sessions.TotalRate(), len(sessions.Snapshot())
	})

	self, err := identity.Load(st)
	if err != nil {
		log.Errorf("init: %v", err)
		os.Exit(1)
	}
	srv := &api.Server{
		Updates: api.Updates{Latest: func() (string, error) { return latestRelease(fetchRelease) }, Mode: updateMode, Install: requestUpdate},
		Version: version, DataDir: abs, St: st, Identity: self, Log: log, Scanner: scanner, Agent: agent, Images: images,
		Subs: subs, Sess: sessions, Stats: sampler, FF: ff, Web: web.FS(), Cache: mediaCache, Intro: intros, Trick: tricks, Copies: copies, Quiet: gate, HLS: hls,
		ListenAddr: *addr, Watch: watcher,
	}
	// Derived files (subtitles, previews, thumbnails) of removed or replaced
	// media go right away. An idle sweep after replacements and removals catches
	// whatever that missed.
	scanner.OnFileChanged = srv.FileChanged
	mediaCache.OnCached = srv.FileCached
	sessions.OnPreviewEnd = srv.PreviewEnded
	// The copy waits while another file plays from the hard drive, and
	// follows the position of a remux or HLS stream of the file it copies.
	mediaCache.Contended = func(fileID int64) bool {
		return sessions.DiskBound(fileID, func(id int64) bool { return !mediaCache.IsCached(id) })
	}
	mediaCache.Overloaded = pressure.Held
	mediaCache.Playing = sessions.Playing
	mediaCache.RequireSeparateDisk = true
	// A burst of imports only needs one background pass. Resume outstanding
	// work on startup even if nothing changed, without walking the cache.
	var jobs maintenance
	scanner.OnDone = func(changed bool) {
		syncWatch()
		if changed {
			result := scanner.Status()
			jobs.request(result.Removed > 0 || result.Changed > 0)
		}
	}
	if exeErr == nil {
		srv.Restart = restart
	}
	handler, err := srv.Handler()
	if err != nil {
		log.Errorf("init: %v", err)
		os.Exit(1)
	}
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	agent.Wait = func(work context.Context) bool {
		for pressure.Held(abs) { // metadata goes to the data folder
			select {
			case <-ctx.Done():
				return false
			case <-work.Done():
				return false
			case <-time.After(3 * time.Second):
			}
		}
		return ctx.Err() == nil && work.Err() == nil
	}
	go tricks.Run()
	copies.Start()

	// Zero-config metadata: use a local Radarr as a TMDB source if present.
	if c := st.Config(); c.RadarrURL == "" && !c.RadarrDetectDone {
		dctx, dcancel := context.WithTimeout(context.Background(), 5*time.Second)
		if u, k := meta.DetectRadarr(dctx); u != "" {
			c.RadarrURL, c.RadarrKey = u, k
			log.Infof("found local Radarr at %s; using it for movie metadata", u)
			st.RequeueMetadata("movie", false, false)
		}
		dcancel()
		c.RadarrDetectDone = true
		st.SaveConfig(c)
	}
	// A local Sonarr only prefills Settings → Server for the one-click
	// rescan webhook; nothing talks to it until the admin connects.
	if c := st.Config(); c.SonarrURL == "" && !c.SonarrDetectDone {
		dctx, dcancel := context.WithTimeout(context.Background(), 5*time.Second)
		if u, k := meta.DetectSonarr(dctx); u != "" {
			c.SonarrURL, c.SonarrKey = u, k
			log.Infof("found local Sonarr at %s", u)
		}
		dcancel()
		c.SonarrDetectDone = true
		st.SaveConfig(c)
	}
	if st.Config().ScanOnStartup {
		scanner.Trigger(0)
	}
	jobs.request(false)
	go every(ctx, 30*time.Second, 10*time.Second, func() {
		jobs.run(pressure.Held(abs) || scanner.Status().Running || sessions.Active() > 0, func(sweep bool) {
			if sweep {
				srv.SweepDerived()
				st.Optimize()
			}
			agent.Trigger()
			intros.Trigger()
			tricks.Trigger()
		})
	})
	last := time.Now()
	go every(ctx, time.Minute, time.Minute, func() {
		// Picks up the setting being changed and libraries added
		// or edited (a no-op when nothing did).
		syncWatch()
		// Only scans of all libraries restart the reconciliation clock.
		if fin := scanner.LastFull(); fin.After(last) {
			last = fin
		}
		iv := time.Duration(st.Config().ScanIntervalMin) * time.Minute
		if iv <= 0 || time.Since(last) < iv || sessions.Active() > 0 || scanner.Status().Running {
			return
		}
		if libs, err := st.LibraryPaths(); err != nil || pressure.Held(abs) || slices.ContainsFunc(libs, pressure.Held) {
			return
		}
		// Sonarr/Radarr report their imports through the webhook, and
		// watched folders report every change: then only scan every
		// WebhookRescan, for what they missed, so the drive can sleep.
		if time.Since(last) < api.WebhookRescan && (watcher.AllWatched() || srv.ArrWebhooksConnected(ctx)) {
			return
		}
		last = time.Now()
		scanner.Trigger(0)
	})

	go every(ctx, 24*time.Hour, 24*time.Hour, func() {
		jobs.request(true)
	})

	// Log when the host gets overloaded (slow disk, CPU, memory, a throttled
	// Pi) and when it recovers, so stalls in the log line up with a cause.
	var strain sysstats.StrainWatch
	go every(ctx, 3*time.Second, 3*time.Second, func() {
		snap := sampler.Snapshot()
		pressure.Observe(snap)
		if line, warn := strain.Update(snap); warn {
			log.Warnf("%s", line)
		} else if line != "" {
			log.Infof("%s", line)
		}
	})

	// The daily database backup: checked shortly after startup and then
	// hourly, and made when the newest one is about a day old.
	go every(ctx, 2*time.Minute, time.Hour, srv.BackupIfDue)

	// Playback history older than the retention setting, and expired
	// sign-in sessions, go once at startup and then hourly
	// (history_started keeps the history delete cheap).
	go every(ctx, 0, time.Hour, func() {
		if n, err := st.PruneHistory(st.Config().HistoryRetentionDays); err != nil {
			log.Warnf("prune history: %v", err)
		} else if n > 0 {
			log.Infof("pruned %d plays older than %d days from history", n, st.Config().HistoryRetentionDays)
		}
		if n, err := st.PruneSessions(); err != nil {
			log.Warnf("prune sessions: %v", err)
		} else if n > 0 {
			log.Infof("signed out %d unused sessions", n)
		}
	})

	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Errorf("listen: %v", err)
		os.Exit(1)
	}
	go func() {
		log.Infof("listening on %s", *addr)
		if err := httpSrv.Serve(self.Listen(listener)); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Errorf("http: %v", err)
			stop()
		}
	}()
	select {
	case <-ctx.Done():
	case <-restart:
		restarting = true
		log.Infof("admin requested server restart")
		stop()
	}
	log.Infof("shutting down")
	// End open playback first: it writes history rows, stops encoders and
	// closes media responses that would otherwise hold up the HTTP shutdown.
	srv.StopScreens()
	sessions.Shutdown()
	hls.Close()
	copies.Close()
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	httpSrv.Shutdown(shutCtx)
}

// every runs fn after first, then period after each run ends, until ctx
// is done.
func every(ctx context.Context, first, period time.Duration, fn func()) {
	t := time.NewTimer(first)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fn()
			t.Reset(period)
		}
	}
}

// restoreBackup implements -restore. Lex must be stopped: replacing the
// database under a running server would lose its writes or corrupt it.
func restoreBackup(addr, dataDir, src string) int {
	if probe(addr) == nil {
		fmt.Fprintf(os.Stderr, "lex is running on %s; stop it before restoring\n", addr)
		return 1
	}
	abs, _ := filepath.Abs(dataDir)
	prev, err := store.Restore(abs, src)
	if prev != "" {
		fmt.Printf("backed up the current database to %s\n", prev)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "restore: %v\n", err)
		return 1
	}
	fmt.Printf("restored %s into %s; start lex to use it\n", src, filepath.Join(abs, "lex.db"))
	return 0
}

// health probes the local server; the exit code is the health status.
func health(addr string) int {
	if err := probe(addr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// probe checks that a Lex server answers on addr.
func probe(addr string) error {
	base, err := localBase(addr)
	if err != nil {
		return err
	}
	c := http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get(base + "/api/public/info")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}

// maintenance folds overlapping requests into one idle pass. A request
// during a pass is retained for the next tick.
type maintenance struct{ pending atomic.Uint32 }

const (
	refreshJobs uint32 = 1 << iota
	sweepCache
)

func (m *maintenance) request(sweep bool) {
	flags := refreshJobs
	if sweep {
		flags |= sweepCache
	}
	m.pending.Or(flags)
}

func (m *maintenance) run(busy bool, do func(bool)) {
	if busy {
		return
	}
	if flags := m.pending.Swap(0); flags != 0 {
		do(flags&sweepCache != 0)
	}
}
