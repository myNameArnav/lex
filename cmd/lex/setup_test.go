package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lex/internal/pathaccess"
)

// startLex runs the real server: this test binary, as lex (see TestMain).
func startLex(t *testing.T) (addr, data string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr = l.Addr().String()
	l.Close()
	data = t.TempDir()
	var log bytes.Buffer
	cmd := exec.Command(os.Args[0], "-addr", addr, "-data", data)
	cmd.Env = append(os.Environ(), "LEX_TEST_SERVER=1")
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Signal(os.Interrupt)
		cmd.Wait()
		if t.Failed() {
			t.Log(log.String())
		}
	})
	for end := time.Now().Add(30 * time.Second); probe(addr) != nil; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("lex didn't start")
		}
	}
	return addr, data
}

func TestSetupCommands(t *testing.T) {
	addr, data := startLex(t)
	root := t.TempDir()
	film := filepath.Join(root, "movies", "Big Film (2020)", "Big Film (2020).mkv")
	if err := os.MkdirAll(filepath.Dir(film), 0o755); err != nil {
		t.Fatal(err)
	}
	// Over 1 MB, or the scanner takes it for a sample. It needn't play.
	if err := os.WriteFile(film, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(film, 2<<20); err != nil {
		t.Fatal(err)
	}
	more := filepath.Join(root, "more")
	os.Mkdir(more, 0o755)
	password := filepath.Join(root, "password")
	os.WriteFile(password, []byte("a-long-password\n"), 0o600)

	run := func(wantCode int, args ...string) map[string]any {
		t.Helper()
		var out bytes.Buffer
		err := runCLI(args[0], append(args[1:], "--json", "--addr", addr, "--data", data), &out)
		code := 0
		if err != nil {
			code = exitCode(err, &bytes.Buffer{})
		}
		var got map[string]any
		if jerr := json.Unmarshal(out.Bytes(), &got); jerr != nil || code != wantCode {
			t.Fatalf("lex %q: exit %d (%v), output %s", args, code, err, &out)
		}
		return got
	}
	changes := func(got map[string]any) int { list, _ := got["changes"].([]any); return len(list) }

	if got := run(0, "setup"); got["setupRequired"] != true || got["running"] != true {
		t.Fatalf("fresh server: %v", got)
	}
	if got := run(1, "setup", "--movies", more); got["fix"] == nil {
		t.Fatalf("no fix for a missing administrator: %v", got)
	}
	run(2, "setup", "--movies", "relative")
	run(2, "setup", "--set", "novalue")
	run(2, "setup", "--nonsense")
	run(2, "library", "add", "music", more)

	movies := filepath.Join(root, "movies")
	setup := []string{"setup", "--admin", "admin", "--password-file", password, "--movies", movies, "--set", "serverName=Den", "--wait", "20s"}
	got := run(0, setup...)
	if changes(got) != 3 {
		t.Fatalf("first setup: %v", got["changes"])
	}
	lib := got["libraries"].([]any)[0].(map[string]any)
	if lib["titles"] != 1.0 || lib["name"] != "Movies" {
		t.Fatalf("library after the scan: %v", lib)
	}
	if got := run(0, setup...); changes(got) != 0 {
		t.Fatalf("repeating setup changed something: %v", got["changes"])
	}
	// A bad folder stops setup before it touches the settings.
	run(1, "setup", "--movies", filepath.Join(root, "nope"), "--set", "serverName=Other")
	if got := run(0, "config", "serverName"); got["serverName"] != "Den" {
		t.Fatalf("settings changed by a failed setup: %v", got)
	}
	run(1, "setup", "--admin", "someone-else")

	run(1, "library", "add", "shows", movies) // the folder is a movie library's
	if got := run(0, "library", "add", "movies", more); changes(got) != 1 || len(got["libraries"].([]any)) != 1 {
		t.Fatalf("second folder should join the library: %v", got)
	}
	if got := run(0, "library", "remove", "movies"); len(got["libraries"].([]any)) != 0 {
		t.Fatalf("library still there: %v", got)
	}
	run(1, "library", "remove", "movies")
}

func TestConfigCommand(t *testing.T) {
	addr, data := startLex(t)
	password := filepath.Join(t.TempDir(), "password")
	os.WriteFile(password, []byte("a-long-password"), 0o600)
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := runCLI(args[0], append(args[1:], "--addr", addr, "--data", data), &out)
		return out.String(), err
	}
	if _, err := run("config"); err == nil || !strings.Contains(err.Error(), "no administrator") {
		t.Fatalf("before setup: %v", err)
	}
	if _, err := run("setup", "--admin", "admin", "--password-file", password); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(t.TempDir(), "key")
	os.WriteFile(key, []byte("sekrit\n"), 0o600)
	out, err := run("config", "tmdbKey=@"+key, "scanOnStartup=false", "scanIntervalMin=90")
	if err != nil || strings.Contains(out, "sekrit") || strings.Count(out, "\n") != 3 {
		t.Fatalf("%q, %v", out, err)
	}
	if out, _ := run("config"); strings.Contains(out, "sekrit") || !strings.Contains(out, "scanIntervalMin=90\n") {
		t.Fatalf("listing: %s", out)
	}
	if out, _ := run("config", "tmdbKey"); out != "sekrit\n" {
		t.Fatalf("tmdbKey = %q", out)
	}
	for _, bad := range []string{"nope=1", "scanOnStartup=maybe", "scanIntervalMin=soon", "liveTv=true", "tvOrder=x"} {
		if _, err := run("config", "serverName=Changed", bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if out, _ := run("config", "serverName"); out == "Changed\n" {
		t.Error("a bad setting left the others half saved")
	}
	// The server corrects this one; say so rather than claim success.
	if _, err := run("config", "x264Crf=900"); err == nil {
		t.Error("out of range value reported as saved")
	}
	// Every command signed its session out again; api lists its own.
	if out, err := run("api", "GET", "/api/admin/devices"); err != nil || strings.Count(out, `"prefix"`) != 1 {
		t.Errorf("sessions left behind: %s, %v", out, err)
	}
	if _, err := run("api", "GET", "/api/nope"); err == nil {
		t.Error("404 reported as success")
	}
	if _, err := run("api", "POST", "/api/admin/users", "{"); exitCode(err, &bytes.Buffer{}) != 2 {
		t.Errorf("bad JSON: %v", err)
	}
	// Another data folder must not pass for this server's.
	other := t.TempDir()
	var buf bytes.Buffer
	if err := runCLI("status", []string{"--addr", addr, "--data", other}, &buf); err != nil || !strings.Contains(buf.String(), "no Lex database") {
		t.Errorf("wrong data folder: %s, %v", &buf, err)
	}
}

func TestStatusNotRunning(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	var out bytes.Buffer
	err = runCLI("status", []string{"--json", "--addr", addr}, &out)
	var got state
	if jerr := json.Unmarshal(out.Bytes(), &got); jerr != nil || got.Running || err == nil {
		t.Fatalf("%v, %s", err, &out)
	}
	var e *cliError
	if !errors.As(err, &e) || !e.printed {
		t.Fatalf("would print twice: %v", err)
	}
}

func TestAccessFix(t *testing.T) {
	blocked := pathaccess.Result{Path: "/srv/a b/movies", Problem: pathaccess.Blocked, At: "/srv/a b"}
	if got := accessFix(blocked, true); got != "sudo setfacl -m u:lex:x '/srv/a b'" {
		t.Error(got)
	}
	if got := accessFix(blocked, false); got != "" {
		t.Error("no known account to grant, got", got)
	}
	unreadable := pathaccess.Result{Path: "/srv/movies", Problem: pathaccess.Unreadable, At: "/srv/movies"}
	if got := accessFix(unreadable, true); !strings.HasPrefix(got, "sudo setfacl -R -m u:lex:rX /srv/movies && ") {
		t.Error(got)
	}
	home := "/home" // apart, or the publication check takes them for real ones
	for path, want := range map[string]bool{"/": false, "/tmp": false, "/etc/x": false, "/home": false, "/home/sam": false, home + "/sam/": false, home + "/sam/Movies": true, "/mnt/disk": true, "/media": true, "/run/media/sam/disk": true, "/run/user": false, "/var": false} {
		if got := accessFix(pathaccess.Result{Path: path, Problem: pathaccess.Partial}, true) != ""; got != want {
			t.Errorf("recursive access to %s suggested: %t", path, got)
		}
	}
	if got := quoteArg("it's $HOME"); got != `'it'\''s $HOME'` {
		t.Error(got)
	}
}

func TestLoopbackOnly(t *testing.T) {
	for addr, want := range map[string]bool{"127.0.0.1:8240": true, "localhost:1": true, "[::1]:1": true, ":8240": false, "0.0.0.0:1": false, "192.0.2.1:1": false} {
		if loopbackOnly(addr) != want {
			t.Errorf("%s: want %t", addr, want)
		}
	}
	if m := unitAddr.FindStringSubmatch("[Service]\nExecStart=/opt/lex/current/lex -addr :8240 -data /var/lib/lex\n"); !slices.Equal(m[1:], []string{":8240"}) {
		t.Error(m)
	}
}
