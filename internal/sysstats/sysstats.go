// Package sysstats samples host metrics from /proc and /sys (Linux) into a
// ring buffer. Everything is plain file reads: no cgo, no child processes on
// the hot path.
package sysstats

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Point struct {
	T        int64   `json:"t"`
	CPU      float64 `json:"cpu"`
	Mem      float64 `json:"mem"` // percent used
	Temp     float64 `json:"temp"`
	NetRx    float64 `json:"rx"` // bytes/s
	NetTx    float64 `json:"tx"`
	DiskR    float64 `json:"dr"`
	DiskW    float64 `json:"dw"`
	Stream   float64 `json:"stream"` // bytes/s delivered to players
	Sessions int     `json:"sessions"`
	ProcCPU  float64 `json:"pcpu"`
	// IOWait is the percent of CPU time spent idle waiting on disk I/O; a
	// slow or overloaded drive shows up here even when CPU use is low.
	IOWait float64 `json:"iowait"`
	// IOPressure is the percent of the last ten seconds in which something
	// waited for a disk, from the kernel's pressure stall information. Only
	// when Snapshot.HasIOPressure.
	IOPressure float64 `json:"iopsi"`
	// SwapIO is bytes/s swapped in and out: steady swapping means memory
	// is short, which stalls everything.
	SwapIO float64 `json:"swapio"`
}

type Iface struct {
	Name    string  `json:"name"`
	Rx      float64 `json:"rx"`
	Tx      float64 `json:"tx"`
	RxTotal uint64  `json:"rxTotal"`
	TxTotal uint64  `json:"txTotal"`
}

type Disk struct {
	Path  string `json:"path"`
	Total uint64 `json:"total"`
	Free  uint64 `json:"free"`
	Used  uint64 `json:"used"`
}

type Snapshot struct {
	Now           Point      `json:"now"`
	Cores         []float64  `json:"cores"`
	Load          [3]float64 `json:"load"`
	MemTotal      uint64     `json:"memTotal"`
	MemUsed       uint64     `json:"memUsed"`
	MemAvail      uint64     `json:"memAvail"`
	MemCached     uint64     `json:"memCached"`
	SwapTotal     uint64     `json:"swapTotal"`
	SwapUsed      uint64     `json:"swapUsed"`
	FreqMHz       float64    `json:"freqMhz"`
	MaxFreqMHz    float64    `json:"maxFreqMhz"`
	Uptime        float64    `json:"uptime"`
	Throttled     string     `json:"throttled"`
	ThrottleFlags []string   `json:"throttleFlags"`
	Ifaces        []Iface    `json:"ifaces"`
	Disks         []Disk     `json:"disks"`
	// DiskBusy is the percent of time each block device (disk or
	// partition, by kernel name: "sdb1") spent doing I/O. Unlike IOWait,
	// it tells which drive is the busy one. A fresh map each sample, never
	// changed after, so snapshots can share it.
	DiskBusy map[string]float64 `json:"diskBusy,omitempty"`
	// DiskAwait is how long a request to each device took on average, in ms,
	// with the time it queued. A drive reading one big file is busy all the
	// time and still answers in a few ms; an overloaded one doesn't.
	DiskAwait map[string]float64 `json:"diskAwait,omitempty"`
	// HasIOPressure: the kernel has /proc/pressure/io. Raspberry Pi OS needs
	// psi=1 on the kernel command line for it.
	HasIOPressure bool `json:"hasIoPressure"`
	// Roots are the folders lex uses and the drives they are on.
	Roots      []Root  `json:"-"`
	ProcRSS    uint64  `json:"procRss"`
	ProcCPU    float64 `json:"procCpu"`
	GoHeap     uint64  `json:"goHeap"`
	Goroutines int     `json:"goroutines"`
	Started    int64   `json:"started"`
	Model      string  `json:"model"`
	OS         string  `json:"os"`
	Arch       string  `json:"arch"`
	NumCPU     int     `json:"numCpu"`
	Hostname   string  `json:"hostname"`
	// SwapSince is when (Unix seconds) the host started swapping at least
	// strainSwapIO without a break; 0 when it isn't.
	SwapSince int64 `json:"swapSince,omitempty"`
}

// Root is a folder lex uses (data, SSD cache, a library) and the block
// device it is on, "" when unknown (see Device).
type Root struct{ Path, Device string }

type Sampler struct {
	mu       sync.Mutex
	hist     []Point
	next     int
	full     bool
	snap     Snapshot
	paths    func() []string
	streams  func() (float64, int)
	interval time.Duration

	prevCPU      [][2]uint64 // per line: idle, total
	prevIOWait   uint64
	prevSwap     uint64 // pages swapped in + out
	prevNet      map[string][2]uint64
	prevDisk     [2]uint64
	prevTicks    map[string]diskTicks
	prevProc     float64
	prevT        time.Time
	started      time.Time
	lastThrottle time.Time
}

// diskTicks are a device's counters in /proc/diskstats: ms spent doing I/O,
// requests done, and the ms those took together.
type diskTicks struct{ busy, reqs, took uint64 }

func New(interval time.Duration, keep time.Duration, paths func() []string, streams func() (float64, int)) *Sampler {
	n := int(keep / interval)
	s := &Sampler{hist: make([]Point, n), paths: paths, streams: streams, interval: interval, started: time.Now(), prevNet: map[string][2]uint64{}}
	s.snap.Model = readTrim("/proc/device-tree/model")
	if s.snap.Model == "" {
		s.snap.Model = readTrim("/sys/devices/virtual/dmi/id/product_name")
	}
	s.snap.OS = osName()
	s.snap.Arch = runtime.GOARCH
	s.snap.NumCPU = runtime.NumCPU()
	s.snap.Hostname, _ = os.Hostname()
	s.snap.Started = s.started.Unix()
	s.sample()
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for range t.C {
			s.sample()
		}
	}()
	return s
}

func readTrim(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.Trim(string(b), "\x00"))
}

func osName() string {
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return runtime.GOOS
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "PRETTY_NAME="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return runtime.GOOS
}

func (s *Sampler) History() []Point {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Point
	if s.full {
		out = append(out, s.hist[s.next:]...)
	}
	out = append(out, s.hist[:s.next]...)
	return out
}

func (s *Sampler) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.snap
	c.Cores = append([]float64(nil), s.snap.Cores...)
	c.Ifaces = append([]Iface(nil), s.snap.Ifaces...)
	c.Disks = append([]Disk(nil), s.snap.Disks...)
	return c
}

func (s *Sampler) sample() {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	dt := now.Sub(s.prevT).Seconds()
	first := s.prevT.IsZero()
	s.prevT = now
	p := Point{T: now.Unix()}
	snap := &s.snap

	// CPU
	if f, err := os.Open("/proc/stat"); err == nil {
		sc := bufio.NewScanner(f)
		var cores []float64
		i := 0
		for sc.Scan() {
			line := sc.Text()
			if !strings.HasPrefix(line, "cpu") {
				break
			}
			fs := strings.Fields(line)
			var total, idle, iowait uint64
			for k, v := range fs[1:] {
				n, _ := strconv.ParseUint(v, 10, 64)
				if k < 8 { // exclude guest time (already in user)
					total += n
				}
				if k == 3 || k == 4 {
					idle += n
				}
				if k == 4 {
					iowait = n
				}
			}
			if i >= len(s.prevCPU) {
				s.prevCPU = append(s.prevCPU, [2]uint64{})
			}
			prev := s.prevCPU[i]
			pct := 0.0
			if dtot := total - prev[1]; !first && dtot > 0 {
				pct = 100 * float64(dtot-(idle-prev[0])) / float64(dtot)
			}
			s.prevCPU[i] = [2]uint64{idle, total}
			if i == 0 {
				p.CPU = pct
				if dtot := total - prev[1]; !first && dtot > 0 && iowait >= s.prevIOWait {
					p.IOWait = 100 * float64(iowait-s.prevIOWait) / float64(dtot)
				}
				s.prevIOWait = iowait
			} else {
				cores = append(cores, pct)
			}
			i++
		}
		f.Close()
		snap.Cores = cores
	}
	// Load
	if b := readTrim("/proc/loadavg"); b != "" {
		fs := strings.Fields(b)
		for i := 0; i < 3 && i < len(fs); i++ {
			snap.Load[i], _ = strconv.ParseFloat(fs[i], 64)
		}
	}
	// Memory
	if f, err := os.Open("/proc/meminfo"); err == nil {
		m := map[string]uint64{}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			k, v, ok := strings.Cut(sc.Text(), ":")
			if !ok {
				continue
			}
			fs := strings.Fields(v)
			if len(fs) > 0 {
				n, _ := strconv.ParseUint(fs[0], 10, 64)
				m[k] = n * 1024
			}
		}
		f.Close()
		snap.MemTotal, snap.MemAvail = m["MemTotal"], m["MemAvailable"]
		snap.MemUsed = snap.MemTotal - snap.MemAvail
		snap.MemCached = m["Cached"] + m["Buffers"]
		snap.SwapTotal = m["SwapTotal"]
		snap.SwapUsed = m["SwapTotal"] - m["SwapFree"]
		if snap.MemTotal > 0 {
			p.Mem = 100 * float64(snap.MemUsed) / float64(snap.MemTotal)
		}
	}
	// Swap activity.
	if f, err := os.Open("/proc/vmstat"); err == nil {
		sc := bufio.NewScanner(f)
		var pages uint64
		for sc.Scan() {
			k, v, _ := strings.Cut(sc.Text(), " ")
			if k == "pswpin" || k == "pswpout" {
				n, _ := strconv.ParseUint(v, 10, 64)
				pages += n
			}
		}
		f.Close()
		if !first && dt > 0 && pages >= s.prevSwap {
			p.SwapIO = float64(pages-s.prevSwap) * float64(os.Getpagesize()) / dt
		}
		s.prevSwap = pages
	}
	// Temperature: first thermal zone that looks like the CPU/SoC.
	if b := readTrim("/sys/class/thermal/thermal_zone0/temp"); b != "" {
		v, _ := strconv.ParseFloat(b, 64)
		p.Temp = v / 1000
	}
	if b := readTrim("/sys/devices/system/cpu/cpu0/cpufreq/scaling_cur_freq"); b != "" {
		v, _ := strconv.ParseFloat(b, 64)
		snap.FreqMHz = v / 1000
	}
	if snap.MaxFreqMHz == 0 {
		if b := readTrim("/sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq"); b != "" {
			v, _ := strconv.ParseFloat(b, 64)
			snap.MaxFreqMHz = v / 1000
		}
	}
	if b := readTrim("/proc/uptime"); b != "" {
		snap.Uptime, _ = strconv.ParseFloat(strings.Fields(b)[0], 64)
	}
	// Network (physical-ish interfaces only; tunnels would double count).
	if f, err := os.Open("/proc/net/dev"); err == nil {
		sc := bufio.NewScanner(f)
		var ifs []Iface
		for sc.Scan() {
			name, rest, ok := strings.Cut(sc.Text(), ":")
			if !ok {
				continue
			}
			name = strings.TrimSpace(name)
			if skipIface(name) {
				continue
			}
			fs := strings.Fields(rest)
			if len(fs) < 9 {
				continue
			}
			rx, _ := strconv.ParseUint(fs[0], 10, 64)
			tx, _ := strconv.ParseUint(fs[8], 10, 64)
			it := Iface{Name: name, RxTotal: rx, TxTotal: tx}
			if prev, ok := s.prevNet[name]; ok && dt > 0 {
				it.Rx = float64(rx-prev[0]) / dt
				it.Tx = float64(tx-prev[1]) / dt
			}
			s.prevNet[name] = [2]uint64{rx, tx}
			ifs = append(ifs, it)
			if !strings.HasPrefix(name, "tailscale") && !strings.HasPrefix(name, "wg") && !strings.HasPrefix(name, "tun") {
				p.NetRx += it.Rx
				p.NetTx += it.Tx
			}
		}
		f.Close()
		snap.Ifaces = ifs
	}
	// Disk I/O across whole block devices.
	if f, err := os.Open("/proc/diskstats"); err == nil {
		sc := bufio.NewScanner(f)
		var rd, wr uint64
		ticks := map[string]diskTicks{}
		busy, await := map[string]float64{}, map[string]float64{}
		for sc.Scan() {
			fs := strings.Fields(sc.Text())
			if len(fs) >= 13 {
				name := fs[2]
				t := parseTicks(fs)
				ticks[name] = t
				if prev, ok := s.prevTicks[name]; ok && !first && dt > 0 && t.busy >= prev.busy {
					busy[name] = min(100, float64(t.busy-prev.busy)/(dt*10))
					await[name] = t.await(prev, dt)
				}
			}
			if len(fs) < 10 || !wholeDisk(fs[2]) {
				continue
			}
			r, _ := strconv.ParseUint(fs[5], 10, 64)
			w, _ := strconv.ParseUint(fs[9], 10, 64)
			rd += r * 512
			wr += w * 512
		}
		f.Close()
		if !first && dt > 0 && rd >= s.prevDisk[0] && wr >= s.prevDisk[1] {
			p.DiskR = float64(rd-s.prevDisk[0]) / dt
			p.DiskW = float64(wr-s.prevDisk[1]) / dt
		}
		s.prevDisk = [2]uint64{rd, wr}
		s.prevTicks = ticks
		snap.DiskBusy, snap.DiskAwait = busy, await
	}
	// Reading it fails when the kernel has it switched off.
	if v, ok := parsePressure(readTrim("/proc/pressure/io")); ok {
		p.IOPressure, snap.HasIOPressure = v, true
	}
	// Our own process.
	if b, err := os.ReadFile("/proc/self/stat"); err == nil {
		st := string(b)
		if i := strings.LastIndexByte(st, ')'); i > 0 {
			fs := strings.Fields(st[i+2:])
			if len(fs) > 21 {
				ut, _ := strconv.ParseFloat(fs[11], 64)
				stt, _ := strconv.ParseFloat(fs[12], 64)
				secs := (ut + stt) / 100
				if !first && dt > 0 {
					p.ProcCPU = (secs - s.prevProc) / dt * 100
				}
				s.prevProc = secs
				rss, _ := strconv.ParseUint(fs[21], 10, 64)
				snap.ProcRSS = rss * uint64(os.Getpagesize())
			}
		}
	} else {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		snap.ProcRSS = ms.Sys
	}
	snap.ProcCPU = p.ProcCPU
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	snap.GoHeap = ms.HeapAlloc
	snap.Goroutines = runtime.NumGoroutine()
	// Disk space for data + library paths, one entry per filesystem.
	if s.paths != nil {
		seen := map[[2]int64]bool{}
		var disks []Disk
		var roots []Root
		for _, pth := range s.paths() {
			total, free, used, key, ok := DiskUsage(pth)
			if ok {
				roots = append(roots, Root{pth, Device(pth)})
			}
			if !ok || seen[key] {
				continue
			}
			seen[key] = true
			disks = append(disks, Disk{Path: pth, Total: total, Free: free, Used: used})
		}
		snap.Disks, snap.Roots = disks, roots
	}
	// Raspberry Pi throttling flags (cheap, but a child process: every 30s).
	if time.Since(s.lastThrottle) > 30*time.Second {
		s.lastThrottle = time.Now()
		if path, err := exec.LookPath("vcgencmd"); err == nil {
			if out, err := exec.Command(path, "get_throttled").Output(); err == nil {
				v := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "throttled="))
				snap.Throttled = v
				snap.ThrottleFlags = throttleFlags(v)
			}
		}
	}
	if s.streams != nil {
		p.Stream, p.Sessions = s.streams()
	}
	// When the current run of steady swapping began (0: not swapping).
	if p.SwapIO < strainSwapIO {
		snap.SwapSince = 0
	} else if snap.SwapSince == 0 {
		snap.SwapSince = p.T
	}
	snap.Now = p
	s.hist[s.next] = p
	s.next = (s.next + 1) % len(s.hist)
	if s.next == 0 {
		s.full = true
	}
}

// parseTicks reads the fields of a line of /proc/diskstats.
func parseTicks(fs []string) diskTicks {
	n := func(i int) uint64 { v, _ := strconv.ParseUint(fs[i], 10, 64); return v }
	return diskTicks{busy: n(12), reqs: n(3) + n(7), took: n(6) + n(10)}
}

// await is the ms a request took on average since prev, dt seconds ago. A
// drive that was busy and finished none took at least that long.
func (t diskTicks) await(prev diskTicks, dt float64) float64 {
	if t.reqs < prev.reqs || t.took < prev.took {
		return 0
	}
	if t.reqs == prev.reqs {
		if t.busy > prev.busy {
			return dt * 1000
		}
		return 0
	}
	return float64(t.took-prev.took) / float64(t.reqs-prev.reqs)
}

// parsePressure reads avg10 of the "some" line of /proc/pressure/io.
func parsePressure(s string) (float64, bool) {
	_, rest, ok := strings.Cut(s, "some avg10=")
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.Fields(rest + " ")[0], 64)
	return v, err == nil
}

func skipIface(n string) bool {
	for _, pre := range []string{"lo", "veth", "docker", "br-", "podman", "cni", "virbr", "flannel", "vnet"} {
		if strings.HasPrefix(n, pre) {
			return true
		}
	}
	return false
}

func wholeDisk(n string) bool {
	switch {
	case strings.HasPrefix(n, "sd") || strings.HasPrefix(n, "vd") || strings.HasPrefix(n, "hd") || strings.HasPrefix(n, "xvd"):
		last := n[len(n)-1]
		return last < '0' || last > '9'
	case strings.HasPrefix(n, "mmcblk") || strings.HasPrefix(n, "nvme"):
		return !strings.Contains(n, "p") || strings.HasPrefix(n, "nvme") && !strings.Contains(n[4:], "p")
	}
	return false
}

func throttleFlags(hex string) []string {
	v, err := strconv.ParseUint(strings.TrimPrefix(hex, "0x"), 16, 64)
	if err != nil {
		return nil
	}
	names := map[int]string{
		0: "under-voltage now", 1: "frequency capped now", 2: "throttled now", 3: "soft temp limit now",
		16: "under-voltage occurred", 17: "frequency capping occurred", 18: "throttling occurred", 19: "soft temp limit occurred",
	}
	var out []string
	for bit := 0; bit < 20; bit++ {
		if v&(1<<bit) != 0 {
			if n, ok := names[bit]; ok {
				out = append(out, n)
			}
		}
	}
	return out
}

// DirSize is a helper for cache sizes.
func DirSize(dir string) int64 {
	var total int64
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				total += fi.Size()
			}
		}
		return nil
	})
	return total
}
