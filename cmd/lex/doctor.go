package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"

	"golang.org/x/sys/unix"

	"lex/internal/pathaccess"
	"lex/internal/stream"
)

// checkup collects what lex doctor finds. People get the good news as it
// comes and the problems at the end; --json gets a list of both.
type checkup struct {
	out     io.Writer // nil with --json
	managed bool
	Checks  []check `json:"checks"`
}

type check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

func (c *checkup) good(name, format string, a ...any) {
	line := fmt.Sprintf(format, a...)
	c.Checks = append(c.Checks, check{Name: name, OK: true, Detail: line})
	if c.out != nil {
		fmt.Fprintln(c.out, line)
	}
}

func (c *checkup) bad(name, fix, format string, a ...any) {
	c.Checks = append(c.Checks, check{Name: name, Detail: fmt.Sprintf(format, a...), Fix: fix})
}

// err joins the problems, or is nil without any.
func (c *checkup) err() error {
	var issues []error
	for _, ch := range c.Checks {
		if !ch.OK {
			issues = append(issues, &cliError{msg: ch.Detail, fix: ch.Fix})
		}
	}
	return errors.Join(issues...)
}

// Use the same access rights as playback. A root check would mask permissions.
func doctor(asJSON bool) error {
	dir := env("LEX_DATA", "./data")
	managed := managedInstall()
	if managed {
		dir = managedData
		account, err := user.Lookup("lex")
		if err != nil {
			return err
		}
		if account.Uid == "0" {
			return errors.New("unexpected root service account")
		}
		if os.Geteuid() == 0 {
			args := []string{"-u", "lex", "--", "/opt/lex/current/lex", "doctor"}
			if asJSON {
				args = append(args, "--json")
			}
			cmd := exec.Command("/usr/sbin/runuser", args...)
			cmd.Dir = "/"
			cmd.Env = []string{"PATH=/usr/bin:/bin"}
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			err := cmd.Run()
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				return &cliError{msg: err.Error(), printed: true} // it said why
			}
			return err
		}
		if account.Uid != fmt.Sprint(os.Geteuid()) {
			return errors.New("run sudo lex doctor, so it can check access as the user Lex runs as")
		}
	}
	c := &checkup{managed: managed, Checks: []check{}}
	if !asJSON {
		c.out = os.Stdout
	}
	c.good("version", "Lex %s (uid %d)", version, os.Geteuid())
	ffmpeg := env("LEX_FFMPEG", mediaTool("ffmpeg"))
	ffprobe := env("LEX_FFPROBE", mediaTool("ffprobe"))
	info := stream.DetectFFmpeg(ffmpeg, ffprobe)
	if info.Version == "" {
		c.bad("ffmpeg", "", "can't run FFmpeg at %q", ffmpeg)
	} else {
		c.good("ffmpeg", "FFmpeg %s (%s), H.264 encoders %v", info.Version, ffmpeg, info.Encoders)
		c.good("hardware", "Raspberry Pi HEVC decoding: %t. V4L2 encoding: %t", info.HEVCHWDecode, info.V4L2Device)
		if info.HEVCHWDecodeIssue != "" {
			c.good("hardware", "%s", info.HEVCHWDecodeIssue)
		}
	}
	if err := exec.Command(ffprobe, "-version").Run(); err != nil {
		c.bad("ffprobe", "", "FFprobe: %v", err)
	} else {
		c.good("ffprobe", "FFprobe OK %s", ffprobe)
	}
	c.data(dir)
	err := c.err()
	if asJSON {
		printJSON(os.Stdout, map[string]any{"ok": err == nil, "checks": c.Checks})
		if err != nil {
			return &cliError{msg: err.Error(), printed: true}
		}
	}
	return err
}

func (c *checkup) data(dir string) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		c.bad("data", "", "%v", err)
		return
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(abs, &fs); err != nil {
		c.bad("data", "", "data folder %q: %v", abs, err)
		return
	}
	c.good("data", "Data %q, %.2f GiB available", abs, float64(fs.Bavail)*float64(fs.Bsize)/(1<<30))
	if fs.Bavail == 0 {
		c.bad("data", "", "the disk with the data folder is full")
	}
	if err := unix.Access(abs, unix.R_OK|unix.W_OK|unix.X_OK); err != nil {
		c.bad("data", "", "can't use the data folder: %v", err)
	}
	path := filepath.Join(abs, "lex.db")
	if err := unix.Access(path, unix.R_OK|unix.W_OK); err != nil {
		c.bad("database", "", "can't open the database %q: %v", path, err)
	}
	// Never call store.Open here. It creates files and performs migrations.
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}).String())
	if err != nil {
		c.bad("database", "", "%v", err)
		return
	}
	defer db.Close()
	rows, err := db.Query("SELECT paths FROM libraries")
	if err != nil {
		c.bad("database", "", "can't read the libraries from the database: %v", err)
		return
	}
	defer rows.Close()
	c.good("database", "Lex can read the database")
	count := 0
	for rows.Next() {
		var raw string
		var paths []string
		if err := rows.Scan(&raw); err != nil {
			c.bad("database", "", "%v", err)
			return
		}
		if err := json.Unmarshal([]byte(raw), &paths); err != nil {
			c.bad("database", "", "invalid library paths: %v", err)
			return
		}
		for _, path := range paths {
			count++
			if r := pathaccess.Check(path); r.Problem != "" {
				c.bad("library", accessFix(r, c.managed), "library %q: %s", path, r.Message)
			} else {
				c.good("library", "Lex can read %q", path)
			}
		}
	}
	if err := rows.Err(); err != nil {
		c.bad("database", "", "%v", err)
	}
	if count == 0 {
		c.good("library", "No library folders yet")
	}
}
