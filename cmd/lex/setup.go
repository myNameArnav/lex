package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/term"

	"lex/internal/library"
	"lex/internal/pathaccess"
	"lex/internal/store"
)

// state is what lex status and lex setup report.
type state struct {
	Version       string         `json:"version"`
	Running       bool           `json:"running"`
	Managed       bool           `json:"managed"`
	URL           string         `json:"url"`
	LANURLs       []string       `json:"lanUrls"`
	DataDir       string         `json:"dataDir"`
	SetupRequired bool           `json:"setupRequired"`
	Libraries     []libraryState `json:"libraries"`
	// Scan and UnreadableFiles are left out when the libraries couldn't be
	// read, and Note says why.
	Scan            *library.Status `json:"scan,omitempty"`
	UnreadableFiles *int            `json:"unreadableFiles,omitempty"`
	Note            string          `json:"note,omitempty"`
	// Changes is what lex setup did; empty when all was as asked already.
	Changes []string `json:"changes"`
	Next    []step   `json:"next"`
}

type libraryState struct {
	ID      int64               `json:"id"`
	Name    string              `json:"name"`
	Kind    string              `json:"kind"`
	Titles  int                 `json:"titles"`
	Folders []pathaccess.Result `json:"folders"`
}

// step is something left to do. Optional steps are the user's choice.
type step struct {
	Reason   string `json:"reason"`
	Command  string `json:"command,omitempty"`
	Optional bool   `json:"optional"`
}

func statusCommand(_ *flag.FlagSet, o *cliOptions) func([]string) error {
	return func(args []string) error {
		if len(args) > 0 {
			return usageErr("%s", commandHelp["status"])
		}
		c, err := newClient(o)
		if err != nil {
			return err
		}
		if !o.json && c.managed {
			return serviceControl("status")
		}
		s := c.state()
		s.print(o)
		if !s.Running {
			return &cliError{msg: s.Note, printed: true}
		}
		return nil
	}
}

// state gathers what can be known. It signs in if c hasn't yet.
func (c *client) state() *state {
	s := &state{Managed: c.managed, DataDir: c.data, LANURLs: []string{}, Libraries: []libraryState{}, Changes: []string{}, Next: []step{}}
	s.URL, _ = localBase(c.addr)
	s.URL = strings.Replace(s.URL, "//127.0.0.1:", "//localhost:", 1)
	if _, port, err := net.SplitHostPort(c.addr); err == nil && !loopbackOnly(c.addr) && !c.container {
		s.LANURLs = lanURLs(port)
	}
	info, err := c.info()
	if err != nil {
		s.Note = err.Error()
		var e *cliError
		if errors.As(err, &e) {
			s.Note = e.msg
			if e.fix != "" {
				s.Next = append(s.Next, step{Reason: e.msg, Command: e.fix})
			}
		}
		return s
	}
	s.Running, s.Version, s.SetupRequired = true, info.Version, *info.SetupRequired
	if s.SetupRequired {
		s.Next = append(s.Next, step{Reason: "Create the first administrator", Command: c.lex("setup --admin NAME --password-file FILE")})
		return s
	}
	if c.token == "" {
		if err := c.signIn(); err != nil {
			s.Note = strings.ReplaceAll(err.Error(), "\n", ". ")
			return s
		}
		defer c.signOut()
	}
	if err := c.libraryState(s); err != nil {
		s.Note = "couldn't read the libraries: " + err.Error()
	}
	if c.managed && loopbackOnly(c.addr) {
		s.Next = append(s.Next, step{Optional: true, Command: "sudo lex setup --lan",
			Reason: "Only this machine can open Lex. To allow other devices on a trusted home network"})
	}
	return s
}

func (c *client) libraryState(s *state) error {
	scan, err := c.scanStatus()
	if err != nil {
		return err
	}
	s.Scan = &scan
	var unreadable []any
	if err := c.call("GET", "/api/admin/stats/library/unreadable", nil, &unreadable); err != nil {
		return err
	}
	n := len(unreadable)
	s.UnreadableFiles = &n
	libs, err := c.libraries()
	if err != nil {
		return err
	}
	if len(libs) == 0 {
		s.Next = append(s.Next, step{Reason: "Add the media folders", Command: c.lex("setup --movies FOLDER --shows FOLDER")})
	}
	for _, l := range libs {
		ls := libraryState{ID: l.ID, Name: l.Name, Kind: l.Kind, Titles: l.ItemCount, Folders: []pathaccess.Result{}}
		fine := true
		for _, p := range l.Paths {
			r, err := c.checkFolder(p)
			if err != nil {
				return err
			}
			if r.Problem != "" {
				fine = false
				s.Next = append(s.Next, step{Reason: fmt.Sprintf("Library %q: %s", l.Name, r.Message), Command: accessFix(r, c.managed)})
			}
			ls.Folders = append(ls.Folders, r)
		}
		if fine && l.ItemCount == 0 && l.LastScan > 0 && !scan.Running {
			s.Next = append(s.Next, step{Reason: fmt.Sprintf("Library %q is empty: no videos were found in %s", l.Name, strings.Join(l.Paths, ", "))})
		}
		s.Libraries = append(s.Libraries, ls)
	}
	if n > 0 {
		s.Next = append(s.Next, step{Reason: fmt.Sprintf("%d media file%s couldn't be read", n, plural(n)), Command: c.lex("api GET /api/admin/stats/library/unreadable")})
	}
	return nil
}

func (s *state) print(o *cliOptions) {
	if o.json {
		printJSON(o.out, s)
		return
	}
	for _, line := range s.Changes {
		fmt.Fprintln(o.out, line)
	}
	if !s.Running {
		fmt.Fprintln(o.out, s.Note)
	} else {
		fmt.Fprintf(o.out, "Lex %s is running at %s\n", s.Version, strings.Join(append([]string{s.URL}, s.LANURLs...), "  "))
		if s.Note != "" {
			fmt.Fprintln(o.out, s.Note)
		}
	}
	for _, l := range s.Libraries {
		var paths []string
		for _, f := range l.Folders {
			paths = append(paths, f.Path)
		}
		fmt.Fprintf(o.out, "Library %q (%s): %d title%s in %s\n", l.Name, l.Kind, l.Titles, plural(l.Titles), strings.Join(paths, ", "))
	}
	if s.Scan != nil && s.Scan.Running {
		fmt.Fprintln(o.out, "A scan is running.")
	}
	for _, n := range s.Next {
		if n.Command == "" {
			fmt.Fprintf(o.out, "\n%s.\n", n.Reason)
		} else {
			fmt.Fprintf(o.out, "\n%s:\n  %s\n", n.Reason, n.Command)
		}
	}
}

func lanURLs(port string) []string {
	out := []string{}
	addresses, _ := net.InterfaceAddrs()
	for _, addr := range addresses {
		if ip, ok := addr.(*net.IPNet); ok && ip.IP.To4() != nil && ip.IP.IsPrivate() {
			out = append(out, "http://"+net.JoinHostPort(ip.IP.String(), port))
		}
	}
	return out
}

func (c *client) checkFolder(path string) (pathaccess.Result, error) {
	var r pathaccess.Result
	err := c.call("GET", "/api/admin/fs/check?path="+url.QueryEscape(path), nil, &r)
	return r, err
}

// accessFix is the command that lets Lex read a folder, or "" when there
// isn't one to give. It adds an ACL entry for the service's own account:
// that leaves owners, groups and modes alone and works without a restart.
func accessFix(r pathaccess.Result, managed bool) string {
	if !managed {
		return ""
	}
	switch r.Problem {
	case pathaccess.Blocked:
		return "sudo setfacl -m u:lex:x " + quoteArg(r.At)
	case pathaccess.Unreadable, pathaccess.Partial:
		if !grantable(r.Path) {
			return ""
		}
		// The second makes files added later readable too.
		return fmt.Sprintf("sudo setfacl -R -m u:lex:rX %[1]s && sudo setfacl -R -d -m u:lex:rX %[1]s", quoteArg(r.Path))
	}
	return ""
}

// grantable reports whether giving Lex everything under path is something to
// suggest: scripts run these fixes as they are, so never for a system folder
// or a whole home directory, with its keys and browser profiles.
func grantable(path string) bool {
	parts := strings.Split(strings.Trim(filepath.Clean(path), "/"), "/")
	switch parts[0] {
	case "", "bin", "boot", "dev", "etc", "lib", "lib64", "proc", "root", "sbin", "sys", "tmp", "usr":
		return false
	case "opt", "var":
		return len(parts) > 1
	case "home":
		return len(parts) > 2
	case "run":
		return len(parts) > 2 && parts[1] == "media"
	}
	return true
}

// folderErr explains why a folder can't become a library.
func (c *client) folderErr(r pathaccess.Result) error {
	msg := "Lex can't use " + r.Path + ": " + r.Message
	switch {
	case r.Problem == pathaccess.Missing && c.container:
		msg += ". Lex runs in a container: mount the folder into it and use its path there"
	case r.Problem == pathaccess.Missing && c.managed && (strings.HasPrefix(r.Path, "/tmp/") || strings.HasPrefix(r.Path, "/var/tmp/")):
		msg += ". The service has its own /tmp, so it can't see folders there"
	}
	return fixErr(accessFix(r, c.managed), "%s", msg)
}

// Default library names for lex setup's --movies, --shows and --mixed.
var kindNames = map[string]string{"movies": "Movies", "shows": "TV Shows", "mixed": "Media"}

type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

func setupCommand(set *flag.FlagSet, o *cliOptions) func([]string) error {
	admin := set.String("admin", "", "")
	passwordFile := set.String("password-file", "", "")
	lan := set.Bool("lan", false, "")
	wait := set.Duration("wait", 0, "")
	var settings stringList
	set.Var(&settings, "set", "")
	folders := map[string]*stringList{}
	for kind := range kindNames {
		folders[kind] = &stringList{}
		set.Var(folders[kind], kind, "")
	}
	return func(args []string) error {
		if len(args) > 0 {
			return usageErr("unexpected %q. See lex help setup", args[0])
		}
		if *passwordFile != "" && *admin == "" {
			return usageErr("--password-file goes with --admin NAME")
		}
		var all []string
		for _, list := range folders {
			for _, p := range *list {
				if !filepath.IsAbs(p) {
					return usageErr("%q must be an absolute path", p)
				}
				all = append(all, p)
			}
		}
		slices.Sort(all)
		pairs, err := parseSettings(settings)
		if err != nil {
			return err
		}
		c, err := newClient(o)
		if err != nil {
			return err
		}
		if *lan && c.container {
			return fixErr("", "--lan can't change what a container publishes. Publish its port on the network instead, such as -p 8420:8420")
		}
		if *lan && loopbackOnly(c.addr) && !c.managed {
			return fixErr("", "--lan works for the service made by lex install. Start this Lex with -addr :PORT instead")
		}
		if *lan && loopbackOnly(c.addr) && os.Geteuid() != 0 {
			return fixErr(withSudo(), "--lan changes the service, which needs root")
		}
		info, err := c.info()
		if err != nil {
			return err
		}
		if *info.SetupRequired && *admin == "" && (len(all) > 0 || len(pairs) > 0 || *lan) {
			return fixErr(c.lex("setup --admin NAME --password-file FILE"), "create the first administrator before anything else")
		}
		var changes []string
		did := func(format string, a ...any) { changes = append(changes, fmt.Sprintf(format, a...)) }
		defer c.signOut()
		err = func() error {
			if *admin != "" {
				if err := c.ensureAdmin(*admin, *passwordFile, *info.SetupRequired, did); err != nil {
					return err
				}
			}
			if len(all)+len(pairs) == 0 && !*lan && *wait == 0 {
				return nil
			}
			if c.token == "" {
				if err := c.signIn(); err != nil {
					return err
				}
			}
			// Find out about every folder before changing anything else.
			for _, p := range all {
				r, err := c.checkFolder(p)
				if err != nil {
					return err
				}
				if !r.OK {
					return c.folderErr(r)
				}
			}
			// This restarts Lex, so it comes before the scan that adding a
			// library starts.
			if *lan && loopbackOnly(c.addr) {
				if err := c.enableLAN(); err != nil {
					return err
				}
				did("Allowed other devices on the network to connect")
			}
			// Before the libraries, whose metadata lookups use the keys.
			if len(pairs) > 0 {
				if err := c.saveSettings(pairs, did); err != nil {
					return err
				}
			}
			for _, kind := range []string{"movies", "shows", "mixed"} {
				if err := c.ensureLibrary(kind, "", *folders[kind], did); err != nil {
					return err
				}
			}
			if *wait > 0 {
				return c.waitScan(*wait)
			}
			return nil
		}()
		if err != nil {
			e := &cliError{msg: err.Error()}
			errors.As(err, &e)
			e.changes = changes
			if !o.json {
				for _, line := range changes {
					fmt.Fprintln(o.out, line)
				}
			}
			return e
		}
		s := c.state()
		s.Changes = append(s.Changes, changes...)
		s.print(o)
		return nil
	}
}

func (c *client) ensureAdmin(name, passwordFile string, required bool, did func(string, ...any)) error {
	name = strings.TrimSpace(name)
	if required {
		password, err := newPassword(name, passwordFile)
		if err != nil {
			return err
		}
		var made struct{ Token string }
		if err := c.call("POST", "/api/setup", map[string]string{"name": name, "password": password}, &made); err != nil {
			return fmt.Errorf("create the administrator: %w", err)
		}
		c.token = made.Token
		did("Created the administrator %q", name)
		return nil
	}
	if err := c.signIn(); err != nil {
		return err
	}
	var users []store.User
	if err := c.call("GET", "/api/admin/users", nil, &users); err != nil {
		return err
	}
	for _, u := range users {
		if strings.EqualFold(u.Name, name) {
			if !u.IsAdmin {
				return fmt.Errorf("%q exists but isn't an administrator. Change that in Settings → Users", u.Name)
			}
			return nil // never changes an existing password
		}
	}
	return fmt.Errorf("Lex already has an administrator, and %q isn't an account. Leave out --admin, or add accounts in Settings → Users", name)
}

// newPassword reads the first line of file ("-" is stdin), or asks when
// there's a terminal. It never waits on a stdin nobody will type into.
func newPassword(name, file string) (string, error) {
	in := os.Stdin
	switch file {
	case "":
		if !term.IsTerminal(int(in.Fd())) {
			return "", usageErr("without a terminal, --admin needs --password-file FILE (or - for stdin)")
		}
	case "-":
	default:
		f, err := os.Open(file)
		if err != nil {
			return "", fmt.Errorf("password file: %w", err)
		}
		defer f.Close()
		in = f
	}
	password, err := readNewPassword(in, os.Stderr, name)
	if err == nil && password == "" {
		return "", errors.New("the password is empty")
	}
	return password, err
}

// enableLAN runs lex lan, which checks the unit, restarts the service and
// puts things back if it doesn't come up.
func (c *client) enableLAN() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "lan", "--yes")
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if err := cmd.Run(); err != nil {
		return fixErr("sudo lex logs", "couldn't enable network access: %v", err)
	}
	c.addr, err = managedAddr()
	return err
}

func (c *client) libraries() ([]store.Library, error) {
	var libs []store.Library
	err := c.call("GET", "/api/admin/libraries", nil, &libs)
	return libs, err
}

// ensureLibrary makes paths part of a library of this kind. Folders that
// already are stay as they are; the rest join the library called name (the
// kind's default if ""), which is created if needed.
func (c *client) ensureLibrary(kind, name string, paths []string, did func(string, ...any)) error {
	if len(paths) == 0 {
		return nil
	}
	if name = strings.TrimSpace(name); name == "" {
		name = kindNames[kind]
	}
	libs, err := c.libraries()
	if err != nil {
		return err
	}
	var add []string
next:
	for _, p := range paths {
		p = filepath.Clean(p)
		for _, l := range libs {
			if slices.Contains(l.Paths, p) {
				if l.Kind != kind {
					return fmt.Errorf("%s is already in library %q, which is for %s, not %s", p, l.Name, l.Kind, kind)
				}
				continue next
			}
		}
		if !slices.Contains(add, p) {
			add = append(add, p)
		}
	}
	if len(add) == 0 {
		return nil
	}
	body := map[string]any{"name": name, "kind": kind, "paths": add}
	for _, l := range libs {
		if !strings.EqualFold(l.Name, name) {
			continue
		}
		if l.Kind != kind {
			return fmt.Errorf("library %q already exists, for %s, not %s", l.Name, l.Kind, kind)
		}
		body["name"], body["paths"] = l.Name, slices.Concat(l.Paths, add)
		if err := c.call("PUT", fmt.Sprintf("/api/admin/libraries/%d", l.ID), body, nil); err != nil {
			return fmt.Errorf("library %q: %w", l.Name, err)
		}
		did("Added %s to library %q", strings.Join(add, ", "), l.Name)
		return nil
	}
	if err := c.call("POST", "/api/admin/libraries", body, nil); err != nil {
		return fmt.Errorf("library %q: %w", name, err)
	}
	did("Created library %q with %s", name, strings.Join(add, ", "))
	return nil
}

func scanCommand(set *flag.FlagSet, o *cliOptions) func([]string) error {
	wait := set.Duration("wait", 0, "")
	return func(args []string) error {
		if len(args) > 1 {
			return usageErr("%s", commandHelp["scan"])
		}
		c, err := signedIn(o)
		if err != nil {
			return err
		}
		defer c.signOut()
		body := map[string]int64{}
		if len(args) == 1 {
			l, err := c.findLibrary(args[0])
			if err != nil {
				return err
			}
			body["libraryId"] = l.ID
		}
		if err := c.call("POST", "/api/admin/scan", body, nil); err != nil {
			return err
		}
		if *wait > 0 {
			if err := c.waitScan(*wait); err != nil {
				return err
			}
		}
		c.state().print(o)
		return nil
	}
}
