package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"

	"golang.org/x/sys/unix"

	"lex/internal/stream"
)

// Use the same access rights as playback. A root check would mask permissions.
func doctor() error {
	dir := env("LEX_DATA", "./data")
	if managedInstall() {
		dir = "/var/lib/lex"
		account, err := user.Lookup("lex")
		if err != nil {
			return err
		}
		if account.Uid == "0" {
			return errors.New("unexpected root service account")
		}
		if os.Geteuid() == 0 {
			cmd := exec.Command("/usr/sbin/runuser", "-u", "lex", "--", "/opt/lex/current/lex", "doctor")
			cmd.Dir = "/"
			cmd.Env = []string{"PATH=/usr/bin:/bin"}
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			return cmd.Run()
		}
		if account.Uid != fmt.Sprint(os.Geteuid()) {
			return errors.New("run sudo lex doctor to check access as the lex service user")
		}
	}
	fmt.Printf("Lex %s (uid %d)\n", version, os.Geteuid())
	ffmpeg := env("LEX_FFMPEG", mediaTool("ffmpeg"))
	ffprobe := env("LEX_FFPROBE", mediaTool("ffprobe"))
	info := stream.DetectFFmpeg(ffmpeg, ffprobe)
	var issues []error
	if info.Version == "" {
		issues = append(issues, fmt.Errorf("cannot run FFmpeg at %q", ffmpeg))
	} else {
		fmt.Printf("FFmpeg %s (%s), H.264 encoders %v\n", info.Version, ffmpeg, info.Encoders)
		fmt.Printf("Pi HEVC decoding available %t, V4L2 encoding available %t\n", info.HEVCHWDecode, info.V4L2Device)
		if info.HEVCHWDecodeIssue != "" {
			fmt.Println(info.HEVCHWDecodeIssue)
		}
	}
	if err := exec.Command(ffprobe, "-version").Run(); err != nil {
		issues = append(issues, fmt.Errorf("FFprobe: %w", err))
	} else {
		fmt.Println("FFprobe OK", ffprobe)
	}
	if err := checkData(dir); err != nil {
		issues = append(issues, err)
	}
	return errors.Join(issues...)
}

func checkData(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(abs, &fs); err != nil {
		return fmt.Errorf("data directory %q: %w", abs, err)
	}
	fmt.Printf("Data %q, %.2f GiB available\n", abs, float64(fs.Bavail)*float64(fs.Bsize)/(1<<30))
	var issues []error
	if fs.Bavail == 0 {
		issues = append(issues, errors.New("data disk full"))
	}
	if err := unix.Access(abs, unix.R_OK|unix.W_OK|unix.X_OK); err != nil {
		issues = append(issues, fmt.Errorf("data directory access: %w", err))
	}
	path := filepath.Join(abs, "lex.db")
	if err := unix.Access(path, unix.R_OK|unix.W_OK); err != nil {
		issues = append(issues, fmt.Errorf("database access %q: %w", path, err))
	}
	// Never call store.Open here. It creates files and performs migrations.
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}).String())
	if err != nil {
		return errors.Join(append(issues, err)...)
	}
	defer db.Close()
	rows, err := db.Query("SELECT paths FROM libraries")
	if err != nil {
		return errors.Join(append(issues, fmt.Errorf("read library database: %w", err))...)
	}
	defer rows.Close()
	fmt.Println("Database readable")
	count := 0
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var paths []string
		if err := json.Unmarshal([]byte(raw), &paths); err != nil {
			return fmt.Errorf("invalid library paths: %w", err)
		}
		for _, path := range paths {
			count++
			if err := checkLibrary(path); err != nil {
				issues = append(issues, fmt.Errorf("library %q: %w", path, err))
			} else {
				fmt.Printf("Library accessible %q\n", path)
			}
		}
	}
	if count == 0 {
		fmt.Println("No library folders configured")
	}
	return errors.Join(append(issues, rows.Err())...)
}

func checkLibrary(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return errors.New("expected a directory")
	}
	return unix.Access(path, unix.R_OK|unix.X_OK)
}
