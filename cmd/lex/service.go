package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"golang.org/x/mod/semver"
	"golang.org/x/sys/unix"

	ver "lex/internal/version"
)

//go:embed service.sh
var serviceScript string

var commandHelp = map[string]string{
	"install": `Usage: sudo ./lex install
Run inside an extracted Linux release bundle. Installs Lex in /opt/lex,
creates the lex service account, and enables and starts lex.service.
Open http://localhost:8420 to finish setup. A reinstall reuses retained data.`,
	"update": `Usage: sudo lex update
Download and verify the latest stable release for this installation.
An active service restarts, interrupting playback. Back up /var/lib/lex first.
If startup fails, rollback restores program files only.`,
	"uninstall": `Usage: sudo lex uninstall
Stop and disable lex.service and remove its unit, programs and command link.
Keeps /var/lib/lex, the lex account and media. Run sudo ./lex install from
an extracted bundle to reinstall. Only services created by lex install qualify.`,
}

func runCommand(args []string) error {
	if args[0] == "help" {
		switch len(args) {
		case 1:
			flag.CommandLine.SetOutput(os.Stdout)
			flag.Usage()
			return nil
		case 2:
			args = []string{args[1], "--help"}
		default:
			return fmt.Errorf("usage: lex help [install|update|uninstall]")
		}
	}
	action := args[0]
	help, ok := commandHelp[action]
	if !ok {
		return fmt.Errorf("unknown command %q. See lex help", action)
	}
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		fmt.Println(help)
		return nil
	}
	if len(args) != 1 || os.Geteuid() != 0 {
		return fmt.Errorf("usage: sudo lex %s (Linux release bundles with systemd only)", action)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(exe)
	raw, err := os.ReadFile(filepath.Join(dir, "target"))
	if err != nil {
		return fmt.Errorf("run lex %s from a complete Linux release bundle: %w", action, err)
	}
	target := strings.TrimSpace(string(raw))
	if target != runtime.GOARCH && !(runtime.GOARCH == "arm64" && target == "arm64-rpi") {
		return fmt.Errorf("invalid bundle target %q", target)
	}
	lock, err := os.OpenFile("/run/lex-install.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("could not lock Lex installation: %w", err)
	}
	if action != "install" {
		current, err := filepath.EvalSymlinks("/opt/lex/current")
		if err != nil || current != dir || filepath.Dir(dir) != "/opt/lex" {
			return fmt.Errorf("use sudo /usr/local/bin/lex %s on a service created by lex install", action)
		}
	}
	if action == "update" {
		tmp, err := os.MkdirTemp("/opt/lex", ".download-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		tag, err := downloadUpdate(tmp, target, "v"+ver.Release(), fetchRelease)
		if err != nil {
			return err
		}
		if tag == "" {
			fmt.Println("Lex is up to date.")
			return nil
		}
		dir = filepath.Join(tmp, "lex")
	}
	cmd := exec.Command("/bin/bash", "-ec", serviceScript, "lex", action, dir, target)
	cmd.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

func fetchRelease(url string, w io.Writer, limit int64) error {
	client := &http.Client{Timeout: 10 * time.Minute}

	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if n > limit {
		return fmt.Errorf("oversized response from %s", url)
	}
	return err
}

func downloadUpdate(dir, target, current string, get func(string, io.Writer, int64) error) (string, error) {
	var body strings.Builder
	if err := get("https://api.github.com/repos/myNameArnav/lex/releases/latest", &body, 2<<20); err != nil {
		return "", err
	}
	var release struct {
		Tag string `json:"tag_name"`
	}
	if err := json.Unmarshal([]byte(body.String()), &release); err != nil {
		return "", err
	}
	tag := release.Tag
	if !releaseTag.MatchString(tag) || !semver.IsValid(tag) {
		return "", fmt.Errorf("invalid release tag %q", tag)
	}
	if semver.Compare(tag, current) <= 0 {
		return "", nil
	}
	name := "lex-linux-" + target + ".tar.gz"
	base := "https://github.com/myNameArnav/lex/releases/download/" + tag + "/"
	fmt.Printf("Downloading Lex %s (%s)…\n", tag, target)
	body.Reset()
	if err := get(base+"checksums.txt", &body, 1<<20); err != nil {
		return "", err
	}
	f, err := os.Create(filepath.Join(dir, "release.tar.gz"))
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	err = get(base+name, io.MultiWriter(f, hash), 512<<20)
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if !strings.Contains("\n"+body.String()+"\n", fmt.Sprintf("\n%x  %s\n", hash.Sum(nil), name)) {
		return "", fmt.Errorf("missing or incorrect checksum for %s", name)
	}
	cmd := exec.Command("/usr/bin/tar", "--no-same-owner", "-xzf", f.Name(), "-C", dir)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.Stderr = os.Stderr
	return tag, cmd.Run()
}
