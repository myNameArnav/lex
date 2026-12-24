package sysstats

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Strain is something overloading the host right now, which can make
// playback stall whatever the viewer's connection: a busy or slow disk,
// a maxed-out CPU, too little memory, or a throttled Raspberry Pi.
type Strain struct {
	Kind string `json:"kind"` // disk | cpu | memory | throttled
	// Text says what's wrong, with the numbers ("Server CPU at 97%.").
	Text string `json:"text"`
	// Drive and Path are the device and a folder of lex's on it, when it is
	// that drive alone: whatever doesn't use it is unaffected.
	Drive string `json:"drive,omitempty"`
	Path  string `json:"path,omitempty"`
}

// Limits for Strains, chosen so a healthy but busy Pi doesn't trip them:
// a transcode alone keeps the CPU near 100%, so CPU counts only above 95%.
const (
	strainIOWait   = 30 // % of CPU time waiting on disk
	strainDiskBusy = 80 // % of time one device spends doing I/O
	// strainDiskAwait is how long requests take on an overloaded drive. On
	// a Pi, reading and copying at full speed kept drives 60-99% busy with
	// 1-13 ms per request, so busy time alone would stop lex's own copies.
	// Two dozen readers all over a hard drive took it to 41 ms.
	strainDiskAwait = 20   // ms
	strainCPU       = 95   // % busy
	strainMemAvail  = 0.15 // share of RAM available
	strainSwapIO    = 4e6  // bytes/s swapped
	// strainSwapFor is how long the host must have been swapping. Other
	// containers swapping in bursts while 400-800 MB stayed free set off
	// 270 warnings a week; brief bursts aren't what stalls playback.
	strainSwapFor = 30 // seconds
)

// Strains names what is overloading the host in this snapshot, worst
// first, or nil when it is fine. Each drive lex uses is judged on its own;
// I/O wait, which other drives raise too, only counts while the load of one
// of them is unknown.
func (s Snapshot) Strains() []Strain {
	var drives []Strain
	unknown := len(s.Roots) == 0
	for _, r := range s.Roots {
		busy, ok := s.DiskBusy[r.Device]
		if !ok || r.Device == "" {
			unknown = true
			continue
		}
		await := s.DiskAwait[r.Device]
		if busy < strainDiskBusy || await < strainDiskAwait ||
			slices.ContainsFunc(drives, func(d Strain) bool { return d.Drive == r.Device }) {
			continue
		}
		drives = append(drives, Strain{Kind: "disk", Drive: r.Device, Path: r.Path,
			Text: fmt.Sprintf("Drive %s is busy (%.0f%% of the time, %.0f ms per request).", r.Device, busy, await)})
	}
	if unknown && len(drives) == 0 {
		return s.StrainsReading("")
	}
	return s.strains(drives)
}

// StrainsReading is Strains for a stream reading from device dev (see
// Device). I/O wait is host-wide: a library HDD pegged by downloads or
// SSD cache copies raises it even while the stream reads from an idle SSD.
// So when dev's busy time is known, the disk strain is about that device
// alone; otherwise it falls back to I/O wait.
func (s Snapshot) StrainsReading(dev string) []Strain {
	var disk []Strain
	if busy, ok := s.DiskBusy[dev]; ok && dev != "" {
		if busy >= strainDiskBusy {
			disk = []Strain{{Kind: "disk", Text: fmt.Sprintf("Server disk overloaded (%.0f%% busy).", busy)}}
		}
	} else if s.Now.IOWait >= strainIOWait {
		disk = []Strain{{Kind: "disk", Text: fmt.Sprintf("Server disk overloaded (%.0f%% I/O wait).", s.Now.IOWait)}}
	}
	return s.strains(disk)
}

// strains adds what else overloads the host to disk, worst first.
func (s Snapshot) strains(disk []Strain) []Strain {
	var out []Strain
	p := s.Now
	if slices.ContainsFunc(s.ThrottleFlags, func(f string) bool {
		return f == "under-voltage now" || f == "throttled now" || f == "frequency capped now"
	}) {
		why := "overheating"
		if p.Temp > 0 {
			why = fmt.Sprintf("overheating (%.0f°C)", p.Temp)
		}
		if slices.Contains(s.ThrottleFlags, "under-voltage now") {
			why = "under-voltage"
		}
		out = append(out, Strain{Kind: "throttled", Text: "Server CPU throttled: " + why + "."})
	}
	out = append(out, disk...)
	// Short of memory: little available and swapping steadily for a while.
	if s.MemTotal > 0 && float64(s.MemAvail) < strainMemAvail*float64(s.MemTotal) &&
		s.SwapSince > 0 && p.T-s.SwapSince >= strainSwapFor {
		out = append(out, Strain{Kind: "memory", Text: fmt.Sprintf("Server low on memory (%s free, swapping %s/s).", mb(s.MemAvail), mb(uint64(p.SwapIO)))})
	}
	if p.CPU >= strainCPU {
		out = append(out, Strain{Kind: "cpu", Text: fmt.Sprintf("Server CPU at %.0f%%.", p.CPU)})
	}
	return out
}

// Summary is a one-line account of the host's load for logs, e.g.
// "cpu 12% iowait 65% load 11.8 mem 512 MB free swap 1.0 GB used, 0 B/s".
func (s Snapshot) Summary() string {
	p := s.Now
	b := &strings.Builder{}
	fmt.Fprintf(b, "cpu %.0f%% iowait %.0f%% load %.1f mem %s free swap %s used, %s/s disk r %s/s w %s/s",
		p.CPU, p.IOWait, s.Load[0], mb(s.MemAvail), mb(s.SwapUsed), mb(uint64(p.SwapIO)), mb(uint64(p.DiskR)), mb(uint64(p.DiskW)))
	if s.HasIOPressure {
		fmt.Fprintf(b, " io pressure %.0f%%", p.IOPressure)
	}
	if p.Temp > 0 {
		fmt.Fprintf(b, " temp %.0f°C", p.Temp)
	}
	for _, f := range s.ThrottleFlags {
		if strings.HasSuffix(f, " now") {
			fmt.Fprintf(b, " [%s]", f)
		}
	}
	return b.String()
}

func mb(n uint64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// StrainWatch turns snapshots into log lines when the host becomes
// overloaded and when it recovers. A strain must last two samples in a
// row before it is reported, so a single busy moment stays quiet.
type StrainWatch struct {
	reported string // kinds last logged, e.g. "disk sdb1,memory"
	pending  string
}

// Update returns a line to log (warn: the host is strained), or "".
func (w *StrainWatch) Update(s Snapshot) (line string, warn bool) {
	strains := s.Strains()
	kinds := make([]string, len(strains))
	texts := make([]string, len(strains))
	about := "disk: "
	for i, st := range strains {
		kinds[i], texts[i] = st.Kind, st.Text
		if st.Drive == "" {
			about = "host: overloaded — "
			continue
		}
		kinds[i] += " " + st.Drive
		texts[i] += " Background work that uses " + st.Path + " waits."
	}
	key := strings.Join(kinds, ",")
	if key == w.reported {
		w.pending = key
		return "", false
	}
	if key != w.pending {
		w.pending = key
		return "", false
	}
	w.reported = key
	if key == "" {
		return "host: load back to normal (" + s.Summary() + ")", false
	}
	return about + strings.Join(texts, " ") + " (" + s.Summary() + ")", true
}

// Pressure says which background work should wait: all of it while the host
// is overloaded, or what uses a drive that is. One sampler updates it.
// Workers only look it up, without touching a disk, even inside copy loops.
type Pressure struct {
	mu     sync.RWMutex
	roots  []Root            // longest path first
	levels map[string]*level // by device; "" is the host
}

type level struct {
	high          bool
	busy, healthy int
}

// High reports whether the host as a whole is overloaded.
func (p *Pressure) High() bool { return p.Held("") }

// Held reports whether work that uses path should wait.
func (p *Pressure) Held(path string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if l := p.levels[""]; l != nil && l.high {
		return true
	}
	for _, r := range p.roots {
		if within(path, r.Path) {
			l := p.levels[r.Device]
			return l != nil && l.high
		}
	}
	return false
}

// within reports whether path is dir or in it.
func within(path, dir string) bool {
	rest, ok := strings.CutPrefix(path, strings.TrimRight(dir, "/"))
	return ok && (rest == "" || rest[0] == '/')
}

// Observe pauses new work after two strained samples (even if the cause
// changes) and requires three healthy samples in a row before resuming.
func (p *Pressure) Observe(s Snapshot) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.roots = slices.SortedStableFunc(slices.Values(s.Roots), func(a, b Root) int { return cmp.Compare(len(b.Path), len(a.Path)) })
	if p.levels == nil {
		p.levels = map[string]*level{}
	}
	strained := map[string]bool{}
	for _, st := range s.Strains() {
		strained[st.Drive] = true
		if p.levels[st.Drive] == nil {
			p.levels[st.Drive] = &level{}
		}
	}
	for dev, l := range p.levels {
		if strained[dev] {
			l.healthy = 0
			l.busy++
			l.high = l.high || l.busy >= 2
		} else {
			l.busy = 0
			l.healthy++
			l.high = l.high && l.healthy < 3
		}
	}
}
