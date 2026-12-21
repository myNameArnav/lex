package main

import (
	_ "embed"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/sys/unix"

	ver "lex/internal/version"
)

//go:embed service.sh
var serviceScript string

var commandHelp = map[string]string{
	"version": "Usage: lex version\nPrint the version and build commit.",
	"doctor":  "Usage: lex doctor\nCheck media tools, hardware, disk space, database and library access. Use sudo lex doctor for the installed service.",
	"status":  "Usage: lex status\nShow the managed service state and recent messages.",
	"logs":    "Usage: lex logs\nShow the last 100 journal entries for lex.service.",
	"lan":     "Usage: sudo lex lan\nCreate the first admin if needed and restart the managed service on all interfaces (trusted networks only).",
	"start":   "Usage: sudo lex start\nStart the installed service.",
	"stop":    "Usage: sudo lex stop\nStop the installed service, interrupting playback.",
	"restart": "Usage: sudo lex restart\nRestart the installed service, interrupting playback.",
	"install": `Usage: sudo ./lex install
Run inside an extracted Linux release bundle. Installs Lex in /opt/lex,
creates the lex service account, and enables and starts lex.service.
Choose LAN access during interactive setup or keep Lex on localhost. A reinstall reuses retained data.`,
	"update": `Usage: lex update --check | sudo lex update [--version X.Y.Z]
Check without downloading a bundle, or install a newer stable version.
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
			return fmt.Errorf("usage: lex help [command]")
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
	requested := ""
	if action == "update" && len(args) == 2 && args[1] == "--check" {
		tag, err := latestRelease(fetchRelease)
		if err != nil {
			return err
		}
		fmt.Printf("Installed v%s, latest stable %s. ", ver.Release(), tag)
		if newer(tag, "v"+ver.Release()) {
			fmt.Println("Update available.")
		} else {
			fmt.Println("Up to date.")
		}
		return nil
	}
	if action == "update" && len(args) == 3 && args[1] == "--version" {
		requested = "v" + strings.TrimPrefix(args[2], "v")
		if !validTag(requested) || !newer(requested, "v"+ver.Release()) {
			return fmt.Errorf("specify a newer stable version, e.g. X.Y.Z")
		}
	} else if len(args) != 1 {
		return fmt.Errorf("%s", help)
	}
	switch action {
	case "version":
		fmt.Println("lex", version)
		return nil
	case "doctor":
		return doctor()
	case "status", "logs", "start", "stop", "restart":
		return serviceControl(action)
	}
	if os.Geteuid() != 0 {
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
		tag, err := downloadUpdate(tmp, target, "v"+ver.Release(), requested, fetchRelease, releaseKey)
		if err != nil {
			return err
		}
		if tag == "" {
			fmt.Println("Lex is up to date.")
			return nil
		}
		dir = filepath.Join(tmp, "lex")
	}
	runService := func(step string) error {
		cmd := exec.Command("/bin/bash", "-ec", serviceScript, "lex", step, dir, target)
		cmd.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd.Run()
	}
	if action != "lan" {
		if err := runService(action); err != nil || action != "install" {
			return err
		}
	}
	if err := runService("check-lan"); err != nil {
		return err
	}
	if err := prepareLAN("http://127.0.0.1:8420", confirmLAN, adminCredentials); err != nil {
		if action == "install" {
			if err != errLocalOnly {
				fmt.Fprintln(os.Stderr, "LAN setup skipped:", err)
			}
			fmt.Println("Open http://localhost:8420 on the server. To enable home network access later, run sudo lex lan.")
			return nil
		}
		return err
	}
	if err := runService("lan"); err != nil {
		return err
	}
	printLANAddresses()
	return nil
}

func managedInstall() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	path, err := filepath.EvalSymlinks("/opt/lex/current/lex")
	if err != nil || path != exe {
		return false
	}
	_, err = os.Stat("/opt/lex/managed")
	return err == nil
}

func serviceControl(action string) error {
	if !managedInstall() {
		return fmt.Errorf("lex %s requires a service created by lex install", action)
	}
	var cmd *exec.Cmd
	switch action {
	case "logs":
		cmd = exec.Command("/usr/bin/journalctl", "--no-pager", "-n", "100", "-u", "lex.service")
	case "status":
		fmt.Printf("Lex %s, data /var/lib/lex\n", version)
		cmd = exec.Command("/usr/bin/systemctl", "--no-pager", "status", "lex.service")
	default:
		if os.Geteuid() != 0 {
			return fmt.Errorf("run sudo lex %s", action)
		}
		cmd = exec.Command("/usr/bin/systemctl", action, "lex.service")
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
