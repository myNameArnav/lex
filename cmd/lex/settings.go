package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

func (c *client) findLibrary(name string) (l struct {
	ID   int64
	Name string
}, err error) {
	libs, err := c.libraries()
	if err != nil {
		return l, err
	}
	var names []string
	for _, lib := range libs {
		if strings.EqualFold(lib.Name, name) || strconv.FormatInt(lib.ID, 10) == name {
			l.ID, l.Name = lib.ID, lib.Name
			return l, nil
		}
		names = append(names, strconv.Quote(lib.Name))
	}
	if len(names) == 0 {
		return l, fmt.Errorf("there's no library %q, or any other yet", name)
	}
	return l, fmt.Errorf("there's no library %q. There is %s", name, strings.Join(names, ", "))
}

func libraryCommand(set *flag.FlagSet, o *cliOptions) func([]string) error {
	name := set.String("name", "", "")
	return func(args []string) error {
		action := "list"
		if len(args) > 0 {
			action, args = args[0], args[1:]
		}
		switch {
		case action == "list" && len(args) == 0:
		case action == "add" && len(args) >= 2 && kindNames[args[0]] != "":
			for _, p := range args[1:] {
				if !strings.HasPrefix(p, "/") {
					return usageErr("%q must be an absolute path", p)
				}
			}
		case action == "remove" && len(args) == 1:
		default:
			return usageErr("%s", commandHelp["library"])
		}
		c, err := signedIn(o)
		if err != nil {
			return err
		}
		defer c.signOut()
		var changes []string
		did := func(format string, a ...any) { changes = append(changes, fmt.Sprintf(format, a...)) }
		switch action {
		case "add":
			for _, p := range args[1:] {
				if r, err := c.checkFolder(p); err != nil {
					return err
				} else if !r.OK {
					return c.folderErr(r)
				}
			}
			if err := c.ensureLibrary(args[0], *name, args[1:], did); err != nil {
				return err
			}
		case "remove":
			l, err := c.findLibrary(args[0])
			if err != nil {
				return err
			}
			if err := c.call("DELETE", fmt.Sprintf("/api/admin/libraries/%d", l.ID), nil, nil); err != nil {
				return err
			}
			did("Removed library %q", l.Name)
		}
		s := c.state()
		s.Changes = append(s.Changes, changes...)
		s.print(o)
		return nil
	}
}

type setting struct{ key, value string }

// parseSettings reads KEY=VALUE pairs. KEY=@FILE takes the value from a file
// ("-" is stdin), so keys and passwords stay out of the process list.
func parseSettings(args []string) ([]setting, error) {
	var out []setting
	for _, a := range args {
		key, value, ok := strings.Cut(a, "=")
		if !ok || key == "" {
			return nil, usageErr("%q isn't KEY=VALUE", a)
		}
		if file, ok := strings.CutPrefix(value, "@"); ok {
			raw, err := readArg(file)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
			value = strings.TrimSpace(string(raw))
		}
		out = append(out, setting{key, value})
	}
	return out, nil
}

func readArg(file string) ([]byte, error) {
	if file == "-" {
		return io.ReadAll(io.LimitReader(os.Stdin, 16<<20))
	}
	return os.ReadFile(file)
}

var secretSetting = regexp.MustCompile(`(Key|Pass|Token)$`)

// settable is the settings lex config can change, by key. Lists and Live TV
// have their own pages and API routes.
func (c *client) settable() (map[string]any, error) {
	var all map[string]any
	if err := c.call("GET", "/api/admin/config", nil, &all); err != nil {
		return nil, err
	}
	maps.DeleteFunc(all, func(k string, v any) bool {
		switch v.(type) {
		case string, float64, bool:
			return k == "liveTv"
		}
		return true
	})
	return all, nil
}

func (c *client) saveSettings(pairs []setting, did func(string, ...any)) error {
	old, err := c.settable()
	if err != nil {
		return err
	}
	body := map[string]any{}
	for _, p := range pairs {
		switch old[p.key].(type) {
		case nil:
			return fmt.Errorf("there's no setting %q. List them with lex config", p.key)
		case bool:
			v, err := strconv.ParseBool(p.value)
			if err != nil {
				return fmt.Errorf("%s must be true or false", p.key)
			}
			body[p.key] = v
		case float64:
			v, err := strconv.Atoi(p.value)
			if err != nil {
				return fmt.Errorf("%s must be a whole number", p.key)
			}
			body[p.key] = float64(v)
		default:
			body[p.key] = p.value
		}
		if body[p.key] == old[p.key] {
			delete(body, p.key)
		}
	}
	if len(body) == 0 {
		return nil
	}
	var saved map[string]any
	if err := c.call("PUT", "/api/admin/config", body, &saved); err != nil {
		return err
	}
	var refused []string
	for _, k := range slices.Sorted(maps.Keys(body)) {
		// Lex corrects values out of range rather than refuse them.
		if saved[k] != body[k] {
			refused = append(refused, fmt.Sprintf("%s to %v", k, showSetting(k, saved[k])))
			continue
		}
		if secretSetting.MatchString(k) {
			did("Set %s", k)
		} else {
			did("Set %s to %v", k, showSetting(k, saved[k]))
		}
	}
	if len(refused) > 0 {
		return fmt.Errorf("Lex didn't accept every value. It set %s", strings.Join(refused, ", "))
	}
	return nil
}

func showSetting(key string, v any) any {
	if v == "" {
		return `""`
	}
	if secretSetting.MatchString(key) {
		return "(hidden)"
	}
	return v
}

func configCommand(_ *flag.FlagSet, o *cliOptions) func([]string) error {
	return func(args []string) error {
		one := len(args) == 1 && !strings.Contains(args[0], "=")
		var pairs []setting
		if !one {
			var err error
			if pairs, err = parseSettings(args); err != nil {
				return err
			}
		}
		c, err := signedIn(o)
		if err != nil {
			return err
		}
		defer c.signOut()
		if len(pairs) > 0 {
			changes := []string{}
			err := c.saveSettings(pairs, func(format string, a ...any) { changes = append(changes, fmt.Sprintf(format, a...)) })
			if err != nil {
				return &cliError{msg: err.Error(), changes: changes}
			}
			if o.json {
				printJSON(o.out, map[string]any{"changes": changes})
				return nil
			}
			for _, line := range changes {
				fmt.Fprintln(o.out, line)
			}
			return nil
		}
		all, err := c.settable()
		if err != nil {
			return err
		}
		if one {
			v, ok := all[args[0]]
			if !ok {
				return fmt.Errorf("there's no setting %q. List them with lex config", args[0])
			}
			if o.json {
				printJSON(o.out, map[string]any{args[0]: v})
			} else {
				fmt.Fprintln(o.out, v)
			}
			return nil
		}
		for k, v := range all {
			if secretSetting.MatchString(k) && v != "" {
				all[k] = "(hidden)"
			}
		}
		if o.json {
			printJSON(o.out, all)
			return nil
		}
		for _, k := range slices.Sorted(maps.Keys(all)) {
			fmt.Fprintf(o.out, "%s=%v\n", k, all[k])
		}
		return nil
	}
}

// apiCommand calls any route of the HTTP API as an administrator: the way to
// everything the other commands don't cover.
func apiCommand(_ *flag.FlagSet, o *cliOptions) func([]string) error {
	return func(args []string) error {
		if len(args) < 2 || len(args) > 3 || !strings.HasPrefix(args[1], "/api/") {
			return usageErr("%s", commandHelp["api"])
		}
		var body io.Reader
		if len(args) == 3 {
			raw := []byte(args[2])
			if file, ok := strings.CutPrefix(args[2], "@"); ok || args[2] == "-" {
				if args[2] == "-" {
					file = "-"
				}
				var err error
				if raw, err = readArg(file); err != nil {
					return err
				}
			}
			if !json.Valid(raw) {
				return usageErr("the body isn't valid JSON")
			}
			body = bytes.NewReader(raw)
		}
		c, err := signedIn(o)
		if err != nil {
			return err
		}
		defer c.signOut()
		code, raw, err := c.request(strings.ToUpper(args[0]), args[1], body)
		if err != nil {
			return err
		}
		if code >= http.StatusBadRequest {
			return fmt.Errorf("%s (status %d)", apiMessage(code, raw), code)
		}
		_, err = o.out.Write(raw)
		return err
	}
}
