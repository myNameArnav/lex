package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"lex/internal/library"
	"lex/internal/store"
	ver "lex/internal/version"
)

// The commands that talk to a running Lex: setup, status, library, config,
// scan and api. They're made for scripts and AI agents as much as people:
// they never prompt unless a terminal is there, take --json, can be run
// again safely, and say how to fix what went wrong.
//
// They work on this machine only. Rather than ask for a password, they sign
// in with the right to write Lex's database (store.LocalAdminToken).

// cliError is a failure with, when known, the command that fixes it.
type cliError struct {
	msg, fix string
	code     int      // exit status; 0 means 1
	changes  []string // what was done before it failed
	printed  bool     // already reported, as JSON or by what ran
}

func (e *cliError) Error() string {
	if e.fix != "" {
		return e.msg + "\nTry: " + e.fix
	}
	return e.msg
}

func usageErr(format string, a ...any) error {
	return &cliError{msg: fmt.Sprintf(format, a...), code: 2}
}

func fixErr(fix, format string, a ...any) error {
	return &cliError{msg: fmt.Sprintf(format, a...), fix: fix}
}

// exitCode reports err and returns the status to exit with.
func exitCode(err error, stderr io.Writer) int {
	var e *cliError
	if !errors.As(err, &e) {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if !e.printed {
		fmt.Fprintln(stderr, err)
	}
	return max(e.code, 1)
}

// cliOptions are the flags every one of these commands takes.
type cliOptions struct {
	json       bool
	addr, data string
	out        io.Writer
}

// cliCommands registers each command's own flags and returns what runs it
// with the arguments that aren't flags.
var cliCommands map[string]func(*flag.FlagSet, *cliOptions) func([]string) error

func init() {
	cliCommands = map[string]func(*flag.FlagSet, *cliOptions) func([]string) error{
		"setup": setupCommand, "status": statusCommand, "library": libraryCommand,
		"config": configCommand, "scan": scanCommand, "api": apiCommand,
	}
}

func runCLI(action string, args []string, out io.Writer) error {
	o := &cliOptions{out: out}
	set := flag.NewFlagSet(action, flag.ContinueOnError)
	set.BoolVar(&o.json, "json", false, "")
	set.StringVar(&o.addr, "addr", "", "")
	set.StringVar(&o.data, "data", "", "")
	run := cliCommands[action](set, o)
	rest, err := parseMixed(set, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(out, commandHelp[action])
		return nil
	}
	if err != nil {
		err = usageErr("%v. See lex help %s", err, action)
	} else {
		err = run(rest)
	}
	// Set even when a bad flag came before --json.
	if err == nil || !o.json && !slices.Contains(args, "--json") && !slices.Contains(args, "-json") {
		return err
	}
	e := &cliError{msg: err.Error()}
	errors.As(err, &e)
	if !e.printed {
		body := map[string]any{"error": e.msg}
		if e.fix != "" {
			body["fix"] = e.fix
		}
		if len(e.changes) > 0 {
			body["changes"] = e.changes
		}
		printJSON(out, body)
	}
	return &cliError{msg: e.msg, code: e.code, printed: true}
}

// parseMixed parses flags wherever they are among the arguments; the flag
// package alone stops at the first one that isn't a flag.
func parseMixed(set *flag.FlagSet, args []string) (rest []string, err error) {
	set.SetOutput(io.Discard)
	for {
		if err := set.Parse(args); err != nil {
			return nil, err
		}
		if args = set.Args(); len(args) == 0 {
			return rest, nil
		}
		rest, args = append(rest, args[0]), args[1:]
	}
}

func printJSON(out io.Writer, v any) {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}

// client talks to the Lex running on this machine.
type client struct {
	addr, data string
	managed    bool // the service made by lex install
	container  bool // an image's Lex, whose paths and ports are the container's
	token      string
	http       http.Client
}

const (
	managedData = "/var/lib/lex"
	managedUnit = "/etc/systemd/system/lex.service"
)

var unitAddr = regexp.MustCompile(`(?m)^ExecStart=\S+ -addr (\S+) `)

// managedAddr is the listen address in the installed service's unit.
func managedAddr() (string, error) {
	raw, err := os.ReadFile(managedUnit)
	if err != nil {
		return "", err
	}
	m := unitAddr.FindSubmatch(raw)
	if m == nil {
		return "", fmt.Errorf("can't tell the listen address from %s", managedUnit)
	}
	return string(m[1]), nil
}

func newClient(o *cliOptions) (*client, error) {
	c := &client{addr: o.addr, data: o.data, managed: managedInstall() && o.addr == "" && o.data == "", http: http.Client{Timeout: 2 * time.Minute}}
	if c.managed {
		addr, err := managedAddr()
		if err != nil {
			return nil, err
		}
		c.addr, c.data = addr, managedData
		return c, nil
	}
	if c.addr == "" {
		c.addr = env("LEX_ADDR", "127.0.0.1:8420")
	}
	if c.data == "" {
		c.data = env("LEX_DATA", "./data")
	}
	c.container = !managedInstall() && containerMode("") != ""
	var err error
	c.data, err = filepath.Abs(c.data)
	return c, err
}

// localBase is the URL that reaches a server listening on addr from this machine.
func localBase(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port), nil
}

// lex is how to run a lex command here, for the fixes shown.
func (c *client) lex(args string) string {
	if c.managed {
		return "sudo lex " + args
	}
	return quoteArg(os.Args[0]) + " " + args
}

// request sends in as JSON and returns the answer's status and body.
func (c *client) request(method, path string, in io.Reader) (int, []byte, error) {
	base, err := localBase(c.addr)
	if err != nil {
		return 0, nil, usageErr("bad address %q: %v", c.addr, err)
	}
	req, err := http.NewRequest(method, base+path, in)
	if err != nil {
		return 0, nil, usageErr("%v", err)
	}
	req.Header.Set("User-Agent", "lex-cli/"+ver.Release())
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, body, err
}

func (c *client) call(method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	code, raw, err := c.request(method, path, body)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return errors.New(apiMessage(code, raw))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func apiMessage(code int, raw []byte) string {
	var msg struct{ Error string }
	if json.Unmarshal(raw, &msg) == nil && msg.Error != "" {
		return msg.Error
	}
	return fmt.Sprintf("Lex answered %d %s", code, http.StatusText(code))
}

type publicInfo struct {
	Version       string `json:"version"`
	SetupRequired *bool  `json:"setupRequired"`
}

// info checks that Lex, and not something else, answers.
func (c *client) info() (publicInfo, error) {
	var info publicInfo
	if err := c.call("GET", "/api/public/info", nil, &info); err != nil {
		var refused *url.Error
		if !errors.As(err, &refused) {
			return info, fmt.Errorf("what answers on %s doesn't look like Lex: %w", c.addr, err)
		}
		if c.managed {
			return info, fixErr("sudo lex start", "Lex isn't answering on %s", c.addr)
		}
		return info, fixErr("", "Lex isn't answering on %s. Start it first, or name the right one with --addr and --data", c.addr)
	}
	if info.SetupRequired == nil {
		return info, fmt.Errorf("what answers on %s doesn't look like Lex", c.addr)
	}
	return info, nil
}

// signIn gets a session from the database itself, as the user owning it.
func (c *client) signIn() error {
	st, err := os.Stat(filepath.Join(c.data, "lex.db"))
	if errors.Is(err, fs.ErrNotExist) {
		return fixErr("", "there's no Lex database in %s. Name Lex's data folder with --data", c.data)
	}
	denied := fixErr("", "this needs the right to change Lex's database in %s. Run it as the user Lex runs as, or with sudo", c.data)
	if c.managed {
		denied = fixErr(withSudo(), "this needs root, to act for the Lex service")
	}
	if errors.Is(err, fs.ErrPermission) {
		return denied
	}
	if err != nil {
		return err
	}
	owner, ok := st.Sys().(*syscall.Stat_t)
	switch euid := os.Geteuid(); {
	case !ok || int(owner.Uid) == euid:
		c.token, err = store.LocalAdminToken(c.data)
	case euid == 0:
		// Open the database as its owner: files root made there would lock Lex out.
		c.token, err = tokenAs(owner.Uid, owner.Gid, c.data)
	default:
		return denied
	}
	if errors.Is(err, store.ErrNoAdmin) {
		return fixErr(c.lex("setup --admin NAME --password-file FILE"), "Lex has no administrator yet")
	}
	if err != nil {
		return fmt.Errorf("sign in through %s: %w", c.data, err)
	}
	if code, _, err := c.request("GET", "/api/me", nil); err != nil {
		return err
	} else if code == http.StatusUnauthorized {
		return fixErr("", "the Lex on %s doesn't use the data folder %s. Name the right pair with --addr and --data", c.addr, c.data)
	}
	return nil
}

// withSudo is the command being run, for the installed service, as root.
func withSudo() string {
	line := "sudo lex"
	for _, a := range os.Args[1:] {
		line += " " + quoteArg(a)
	}
	return line
}

func tokenAs(uid, gid uint32, data string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	var stderr strings.Builder
	cmd := exec.Command(exe, localTokenCommand, data)
	cmd.Dir, cmd.Env, cmd.Stderr = "/", []string{"PATH=/usr/bin:/bin"}, &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: gid}}
	raw, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == store.ErrNoAdmin.Error() {
			return "", store.ErrNoAdmin
		}
		return "", fmt.Errorf("%w: %s", err, msg)
	}
	return strings.TrimSpace(string(raw)), nil
}

// localTokenCommand is tokenAs's child. It isn't in the help.
const localTokenCommand = "local-token"

// signOut ends the session signIn (or creating the administrator) began.
func (c *client) signOut() {
	if c.token != "" {
		c.call("POST", "/api/auth/logout", nil, nil)
		c.token = ""
	}
}

// signedIn is a client with a session; call signOut when done.
func signedIn(o *cliOptions) (*client, error) {
	c, err := newClient(o)
	if err != nil {
		return nil, err
	}
	if _, err := c.info(); err != nil {
		return nil, err
	}
	return c, c.signIn()
}

func (c *client) scanStatus() (library.Status, error) {
	var tasks struct{ Scan library.Status }
	err := c.call("GET", "/api/admin/tasks", nil, &tasks)
	return tasks.Scan, err
}

// waitScan returns when no scan is running, or after limit.
func (c *client) waitScan(limit time.Duration) error {
	for end := time.Now().Add(limit); ; {
		st, err := c.scanStatus()
		if err != nil || !st.Running || time.Now().After(end) {
			return err
		}
		time.Sleep(min(time.Second, max(time.Until(end), 0)+time.Millisecond))
	}
}

// loopbackOnly reports whether only this machine can reach addr.
func loopbackOnly(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// quoteArg quotes s for a shell if it needs it.
func quoteArg(s string) string {
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+:@%,=", r))
	}) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
