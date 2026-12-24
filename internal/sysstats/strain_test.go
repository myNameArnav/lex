package sysstats

import (
	"strings"
	"testing"
)

func TestStrains(t *testing.T) {
	ok := Snapshot{Now: Point{CPU: 60, IOWait: 5}, MemTotal: 2 << 30, MemAvail: 500 << 20}
	if s := ok.Strains(); s != nil {
		t.Fatalf("healthy host: %v", s)
	}
	// The case that prompted it: a USB drive shared with torrent downloads.
	disk := ok
	disk.Now.IOWait = 65
	if s := disk.Strains(); len(s) != 1 || s[0].Kind != "disk" || !strings.Contains(s[0].Text, "65%") {
		t.Fatalf("disk: %v", s)
	}
	mem := ok
	mem.MemAvail = 50 << 20
	mem.Now.T = 1000
	mem.Now.SwapIO = 8e6
	mem.SwapSince = 960
	if s := mem.Strains(); len(s) != 1 || s[0].Kind != "memory" || !strings.Contains(s[0].Text, "50 MB free") || !strings.Contains(s[0].Text, "swapping") {
		t.Fatalf("memory: %v", s)
	}
	// Not yet: swapping for only 10 s.
	brief := mem
	brief.SwapSince = 990
	if s := brief.Strains(); s != nil {
		t.Fatalf("brief swapping: %v", s)
	}
	// Other containers swapping while plenty is free (the Pi: 400-830 MB of
	// 2 GB): not a strain.
	roomy := mem
	roomy.MemAvail = 500 << 20
	if s := roomy.Strains(); s != nil {
		t.Fatalf("swapping with 25%% free: %v", s)
	}
	// Little free but no swapping: not one either.
	still := mem
	still.Now.SwapIO, still.SwapSince = 0, 0
	if s := still.Strains(); s != nil {
		t.Fatalf("no swapping: %v", s)
	}
	cpu := ok
	cpu.Now.CPU = 99
	cpu.ThrottleFlags = []string{"under-voltage now", "throttling occurred"}
	s := cpu.Strains()
	if len(s) != 2 || s[0].Kind != "throttled" || !strings.Contains(s[0].Text, "under-voltage") || s[1].Kind != "cpu" {
		t.Fatalf("cpu + throttled: %v", s)
	}
	// Only past throttling: not a strain now.
	past := ok
	past.ThrottleFlags = []string{"throttling occurred"}
	if s := past.Strains(); s != nil {
		t.Fatalf("past throttling: %v", s)
	}
}

// High I/O wait from the library HDD (downloads, SSD cache copies) is not
// a strain for a stream read from the idle SSD, and a busy read disk is one
// even when I/O wait is low.
func TestStrainsReading(t *testing.T) {
	s := Snapshot{Now: Point{CPU: 20, IOWait: 71}, MemTotal: 2 << 30, MemAvail: 500 << 20,
		DiskBusy: map[string]float64{"sda2": 3, "sdb1": 99}}
	if got := s.StrainsReading("sda2"); got != nil {
		t.Fatalf("reading from the idle SSD: %v", got)
	}
	if got := s.StrainsReading("sdb1"); len(got) != 1 || got[0].Kind != "disk" || !strings.Contains(got[0].Text, "99% busy") {
		t.Fatalf("reading from the busy HDD: %v", got)
	}
	// Unknown device (overlay, not Linux): back to host-wide I/O wait.
	for _, dev := range []string{"", "md0"} {
		if got := s.StrainsReading(dev); len(got) != 1 || !strings.Contains(got[0].Text, "71% I/O wait") {
			t.Fatalf("unknown device %q: %v", dev, got)
		}
	}
	s.Now.IOWait = 5
	if got := s.StrainsReading("sdb1"); len(got) != 1 || got[0].Kind != "disk" {
		t.Fatalf("busy read disk, low I/O wait: %v", got)
	}
}

func TestSummary(t *testing.T) {
	s := Snapshot{Now: Point{CPU: 12, IOWait: 65}, Load: [3]float64{11.8}, MemAvail: 512 << 20, SwapUsed: 1 << 30, ThrottleFlags: []string{"under-voltage now", "throttling occurred"}}
	got := s.Summary()
	for _, want := range []string{"cpu 12%", "iowait 65%", "load 11.8", "512 MB free", "1.0 GB used", "[under-voltage now]"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary %q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "occurred") {
		t.Errorf("summary %q includes past throttling", got)
	}
}

func TestStrainWatch(t *testing.T) {
	var w StrainWatch
	ok := Snapshot{Now: Point{CPU: 10}, MemTotal: 2 << 30, MemAvail: 1 << 30}
	busy := ok
	busy.Now.IOWait = 70
	if l, _ := w.Update(ok); l != "" {
		t.Fatalf("healthy: %q", l)
	}
	if l, _ := w.Update(busy); l != "" {
		t.Fatalf("one busy sample logged: %q", l)
	}
	l, warn := w.Update(busy)
	if !warn || !strings.Contains(l, "overloaded") || !strings.Contains(l, "iowait 70%") {
		t.Fatalf("lasting strain: %q %v", l, warn)
	}
	if l, _ := w.Update(busy); l != "" {
		t.Fatalf("repeated: %q", l)
	}
	w.Update(ok)
	if l, warn := w.Update(ok); warn || !strings.Contains(l, "back to normal") {
		t.Fatalf("recovery: %q %v", l, warn)
	}
}

func TestBackgroundPressure(t *testing.T) {
	for _, hot := range []Snapshot{
		{Now: Point{IOWait: 95}}, {Now: Point{CPU: 99}},
		{MemAvail: 100 << 20, MemTotal: 2 << 30, SwapSince: 1, Now: Point{T: 50}},
		{ThrottleFlags: []string{"throttled now"}},
	} {
		var p Pressure
		p.Observe(hot)
		if p.High() {
			t.Fatal("one busy sample halted work")
		}
		p.Observe(hot)
		if !p.High() {
			t.Fatalf("did not yield under %+v", hot)
		}
		p.Observe(Snapshot{})
		p.Observe(hot)
		p.Observe(Snapshot{})
		p.Observe(Snapshot{})
		if !p.High() {
			t.Fatal("resumed during brief lull")
		}
		p.Observe(Snapshot{})
		if p.High() {
			t.Fatal("did not resume")
		}
	}
}

// twoDrives has a busy library drive and an idle SSD with everything else.
func twoDrives(busy, await float64) Snapshot {
	return Snapshot{Now: Point{IOWait: 48}, MemTotal: 2 << 30, MemAvail: 1 << 30,
		Roots:     []Root{{"/data", "sda2"}, {"/data/cache", "sda2"}, {"/mnt/media", "sdb1"}, {"/mnt/media/tv", "sdb1"}},
		DiskBusy:  map[string]float64{"sda2": 5, "sdb1": busy},
		DiskAwait: map[string]float64{"sda2": 2, "sdb1": await}}
}

// A drive is overloaded when it is busy and slow to answer, whatever the I/O
// wait: reading one big file keeps it just as busy.
func TestStrainsPerDrive(t *testing.T) {
	s := twoDrives(92, 180).Strains()
	if len(s) != 1 || s[0].Drive != "sdb1" || s[0].Path != "/mnt/media" || !strings.Contains(s[0].Text, "sdb1") || !strings.Contains(s[0].Text, "180 ms") {
		t.Fatalf("busy library drive: %+v", s)
	}
	if s := twoDrives(97, 3).Strains(); s != nil {
		t.Errorf("a drive reading at full speed: %+v", s)
	}
	if s := twoDrives(30, 180).Strains(); s != nil {
		t.Errorf("a few slow requests: %+v", s)
	}
	// I/O wait is all there is to go by for a drive the kernel doesn't list.
	nas := twoDrives(10, 3)
	nas.Roots = append(nas.Roots, Root{"/mnt/nas", ""})
	if s := nas.Strains(); len(s) != 1 || s[0].Drive != "" || !strings.Contains(s[0].Text, "48% I/O wait") {
		t.Errorf("unknown drive: %+v", s)
	}
}

func TestPressurePerDrive(t *testing.T) {
	var p Pressure
	p.Observe(twoDrives(92, 180))
	p.Observe(twoDrives(92, 180))
	for path, held := range map[string]bool{
		"/mnt/media/film.mkv": true, "/mnt/media": true, "/mnt/media/tv/a.mkv": true,
		"/data/cache/1.mkv": false, "/data": false, "/mnt/media2/film.mkv": false, "": false,
	} {
		if p.Held(path) != held {
			t.Errorf("Held(%q) = %v", path, !held)
		}
	}
	if p.High() {
		t.Error("one drive counts as the whole server")
	}
	for range 3 {
		if !p.Held("/mnt/media") {
			t.Fatal("resumed during a brief lull")
		}
		p.Observe(twoDrives(10, 3))
	}
	if p.Held("/mnt/media") {
		t.Error("did not resume")
	}
	hot := twoDrives(10, 3)
	hot.Now.CPU = 99
	p.Observe(hot)
	p.Observe(hot)
	if !p.Held("/data") || !p.High() {
		t.Error("an overloaded server holds everything")
	}
}

func TestStrainWatchNamesDrive(t *testing.T) {
	var w StrainWatch
	w.Update(twoDrives(92, 180))
	line, warn := w.Update(twoDrives(92, 180))
	if !warn || strings.Contains(line, "host: overloaded") || !strings.Contains(line, "sdb1") || !strings.Contains(line, "/mnt/media waits") {
		t.Errorf("%q", line)
	}
}

func TestDiskTicks(t *testing.T) {
	line := func(s string) diskTicks { return parseTicks(strings.Fields(s)) }
	was := line("8 17 sdb1 100 0 800 1000 50 0 400 2000 0 3000 3000")
	now := line("8 17 sdb1 110 0 880 1200 80 0 640 9800 4 5900 11000")
	if now.busy-was.busy != 2900 || now.await(was, 3) != 200 {
		t.Errorf("busy %d ms, %.0f ms per request", now.busy-was.busy, now.await(was, 3))
	}
	stuck := was
	stuck.busy += 3000
	if a := stuck.await(was, 3); a != 3000 {
		t.Errorf("busy without finishing anything: %.0f ms", a)
	}
	if a := was.await(was, 3); a != 0 {
		t.Errorf("idle: %.0f ms", a)
	}
}

func TestParsePressure(t *testing.T) {
	if v, ok := parsePressure("some avg10=12.34 avg60=1.00 avg300=0.10 total=99\nfull avg10=1.00 avg60=0.00 avg300=0.00 total=9"); !ok || v != 12.34 {
		t.Errorf("%v %v", v, ok)
	}
	if _, ok := parsePressure(""); ok {
		t.Error("nothing to read counts as a value")
	}
}
