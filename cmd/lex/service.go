package main

import (
	"bufio"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"lex/internal/store"
	ver "lex/internal/version"
)

//go:embed service.sh
var serviceScript string

var commandHelp = map[string]string{
	"version": "Usage: lex version\nShow the version and build commit.",
	"doctor":  "Usage: lex doctor [--json]\nCheck the media tools, hardware, disk space, database and library access.\nUse sudo lex doctor for the installed service.",
	"setup": `Usage: lex setup [--admin NAME --password-file FILE] [--movies FOLDER] [--shows FOLDER]
                 [--mixed FOLDER] [--set KEY=VALUE] [--lan] [--wait 5m] [--json]
Set up a running Lex. Use sudo lex setup for the installed service. Only what
is missing changes, so it's safe to run again. Without flags it changes nothing
and shows the current state and next steps, like lex status --json.
  --admin NAME          Create the first admin. An existing one keeps its password
  --password-file FILE  Read the password (at least 12 characters) from FILE, or - for stdin
  --movies, --shows, --mixed FOLDER   Add an absolute folder path. Repeat for more folders
  --set KEY=VALUE       Change a setting (see lex help config). Repeat for more
  --lan                 Let other devices connect. HTTP isn't encrypted, so use trusted networks only
  --wait 5m             Wait up to this long for the scan to finish`,
	"status": `Usage: lex status [--json]
Show the service's state and recent messages. With --json, or for a Lex
that isn't an installed service, show the addresses, libraries, scan and what is
left to do. Exits with 1 if Lex isn't running.`,
	"library": `Usage: lex library [list]
       lex library add movies|shows|mixed FOLDER... [--name NAME]
       lex library remove NAME
List, add or remove libraries. Adding a folder to an existing name extends that
library. Removing a library keeps your files but deletes their watch history.`,
	"config": `Usage: lex config [KEY | KEY=VALUE...]
Show all settings, show one, or change some. KEY=@FILE reads the value from a
file (@- for stdin), which keeps API keys out of the process list. The full list
hides keys and passwords. Example: lex config serverName=Home tmdbKey=@tmdb.txt`,
	"scan": "Usage: lex scan [LIBRARY] [--wait 5m]\nLook for new and changed files in one library or all of them.",
	"api": `Usage: lex api METHOD /api/PATH [JSON | @FILE | -]
Call the HTTP API as the first admin and print the answer. The routes and
their types are in web/types/api.gen.d.ts in the source. This can change or delete
anything an admin can. Example, adding an account from stdin:
  lex api POST /api/admin/users - <<< '{"name":"sam","password":"…"}'`,
	"logs":    "Usage: lex logs\nShow the last 100 log entries of the installed service.",
	"lan":     "Usage: sudo lex lan [--yes]\nLet other devices on your network connect. Creates the first admin if needed, then restarts Lex.\nHTTP isn't encrypted, so use trusted networks only.\nWith --yes it doesn't ask, and the admin must exist already (see lex help setup).",
	"start":   "Usage: sudo lex start\nStart the installed service.",
	"stop":    "Usage: sudo lex stop\nStop the installed service. This stops playback for everyone.",
	"restart": "Usage: sudo lex restart\nRestart the installed service. This stops playback for everyone.",
	"install": `Usage: sudo ./lex install [--port PORT] [--yes]
Run inside an extracted Linux release bundle. Installs Lex in /opt/lex,
creates the lex service account, and enables and starts lex.service.
It asks whether other devices may connect; otherwise only this machine can.
Reinstalling keeps your existing data.
--port sets the HTTP port (default 8240). --yes skips the questions: Lex stays on
localhost, and sudo lex setup continues from there.`,
	"update": `Usage: lex update --check | sudo lex update [--version X.Y.Z]
       sudo lex update --enable-web | --disable-web
Install the latest stable release, or the one you name, after verifying it.
--check only looks for a newer one. --enable-web allows updates from Settings.
Lex restarts if it's running, which stops playback. Back up /var/lib/lex first.
If the new version doesn't start, the old program files come back, but not data.`,
	"uninstall": `Usage: sudo lex uninstall
Stop Lex and remove its service, programs and the lex command.
Your media, /var/lib/lex and the lex account stay. To reinstall, run sudo ./lex
install from an extracted bundle. Works only on services made by lex install.`,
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
	if args[0] == localTokenCommand && len(args) == 2 {
		token, err := store.LocalAdminToken(args[1])
		if err == nil {
			fmt.Println(token)
		}
		return err
	}
	action := args[0]
	help, ok := commandHelp[action]
	if !ok {
		return fmt.Errorf("there's no command %q. See lex help", action)
	}
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		fmt.Println(help)
		return nil
	}
	if cliCommands[action] != nil {
		return runCLI(action, args[1:], os.Stdout)
	}
	requested := ""
	// Flags of install, lan and doctor.
	var port int
	var yes, asJSON bool
	if action == "install" || action == "lan" || action == "doctor" {
		set := flag.NewFlagSet(action, flag.ContinueOnError)
		switch action {
		case "install":
			set.IntVar(&port, "port", 0, "")
			set.BoolVar(&yes, "yes", false, "")
		case "lan":
			set.BoolVar(&yes, "yes", false, "")
		case "doctor":
			set.BoolVar(&asJSON, "json", false, "")
		}
		rest, err := parseMixed(set, args[1:])
		if err != nil || len(rest) > 0 {
			return usageErr("%s", help)
		}
		portSet := false
		set.Visit(func(f *flag.Flag) { portSet = portSet || f.Name == "port" })
		if portSet && (port < 1024 || port > 65535) {
			return usageErr("--port must be from 1024 to 65535")
		}
		args = args[:1]
	}
	if action == "update" && len(args) == 2 {
		switch args[1] {
		case "--enable-web", "--disable-web":
			action = strings.TrimPrefix(args[1], "--")
			args = []string{action}
		case "--from-socket":
			// The socket can request only a newer stable tag. Reuse all CLI
			// checks, including the install lock and signature verification.
			b, err := io.ReadAll(io.LimitReader(os.Stdin, 65))
			if err != nil || len(b) > 64 || !validTag(string(b)) {
				return fmt.Errorf("invalid update request")
			}
			args = []string{"update", "--version", string(b)}
		}
	}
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
			return fmt.Errorf("name a stable version newer than this one, like 1.2.3")
		}
	} else if len(args) != 1 {
		return fmt.Errorf("%s", help)
	}
	switch action {
	case "version":
		fmt.Println("lex", version)
		return nil
	case "doctor":
		return doctor(asJSON)
	case "logs", "start", "stop", "restart":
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
			action = "setup-web"
		} else {
			dir = filepath.Join(tmp, "lex")
		}
	}
	if action == "lan" {
		// Repeating it is fine: say where Lex is instead of failing.
		if addr, err := managedAddr(); err == nil && !loopbackOnly(addr) {
			_, current, _ := net.SplitHostPort(addr)
			printLANAddresses(current)
			return nil
		}
	}
	if action == "install" {
		// The bootstrap may be piped into bash. Never read answers from the script.
		var input io.Reader
		output := io.Writer(os.Stderr)
		if port == 0 && !yes && term.IsTerminal(int(os.Stdout.Fd())) {
			if tty, openErr := os.OpenFile("/dev/tty", os.O_RDWR, 0); openErr == nil {
				defer tty.Close()
				input, output = tty, tty
			}
		}
		if port == 0 {
			port = defaultInstallPort
		}
		port, err = installPort(input, output, port, net.Listen)
		if err != nil {
			return err
		}
	}
	runService := func(step string) error {
		cmd := exec.Command("/bin/bash", "-ec", serviceScript, "lex", step, dir, target, fmt.Sprint(port))
		cmd.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
		cmd.Stderr = os.Stderr
		if step == "check-lan" {
			raw, err := cmd.Output()
			if err != nil {
				return err
			}
			port, err = strconv.Atoi(strings.TrimSpace(string(raw)))
			return err
		}
		cmd.Stdout = os.Stdout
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
	confirm, credentials := confirmLAN, adminCredentials
	if yes {
		credentials = func() (string, string, error) {
			return "", "", fixErr("sudo lex setup --admin NAME --password-file FILE --lan", "create the first admin before allowing network access")
		}
		confirm = func() error {
			if action == "install" {
				return errLocalOnly
			}
			return nil
		}
	}
	if err := prepareLAN(fmt.Sprintf("http://127.0.0.1:%d", port), confirm, credentials); err != nil {
		if action == "install" {
			if err != errLocalOnly {
				fmt.Fprintln(os.Stderr, "LAN setup skipped:", err)
			}
			fmt.Printf("Open http://localhost:%d on the server. To let other devices connect later, run sudo lex lan.\n", port)
			fmt.Println("To add an admin and media folders from here, see lex help setup.")
			return nil
		}
		return err
	}
	if err := runService("lan"); err != nil {
		return err
	}
	printLANAddresses(strconv.Itoa(port))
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
		return fmt.Errorf("lex %s only works on a service made by lex install", action)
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

const defaultInstallPort = 8240

// Probe the same loopback address as the managed unit before installing files.
func installPort(input io.Reader, output io.Writer, want int, listen func(string, string) (net.Listener, error)) (int, error) {
	var scanner *bufio.Scanner
	if input != nil {
		scanner = bufio.NewScanner(input)
	}
	for {
		port := want
		if scanner != nil {
			fmt.Fprintf(output, "Lex HTTP port [%d]: ", want)
			if !scanner.Scan() {
				if err := scanner.Err(); err != nil {
					return 0, err
				}
				return 0, errors.New("installation cancelled")
			}
			if raw := strings.TrimSpace(scanner.Text()); raw != "" {
				n, err := strconv.ParseUint(raw, 10, 16)
				if err != nil || n < 1024 {
					fmt.Fprintln(output, "Enter a port from 1024 to 65535.")
					continue
				}
				port = int(n)
			}
		}
		l, err := listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if errors.Is(err, unix.EADDRINUSE) {
			if scanner == nil {
				return 0, fmt.Errorf("port %d is in use. Choose another one with --port", port)
			}
			fmt.Fprintf(output, "Port %d is in use. Choose another port.\n", port)
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("check Lex port: %w", err)
		}
		return port, l.Close()
	}
}
