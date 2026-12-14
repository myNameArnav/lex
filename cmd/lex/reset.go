package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"

	"lex/internal/store"
)

// resetPassword implements -reset-password: it sets a new password for one
// account, for an administrator locked out of the only admin account. It
// needs a shell on the host, like -restore, so it adds nothing to sign-in.
// Lex must be stopped. The password is typed at a hidden prompt (twice) or,
// when stdin isn't a terminal, read from its first line, so it never shows
// up in the command line. Every device the account was signed in on is
// signed out (store.SetPassword).
func resetPassword(addr, dataDir, name string, stdin *os.File, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "reset-password: "+format+"\n", a...)
		return 1
	}
	if probe(addr) == nil {
		return fail("lex is running on %s; stop it first", addr)
	}
	abs, _ := filepath.Abs(dataDir)
	// store.Open would create an empty database for a mistyped -data.
	if _, err := os.Stat(filepath.Join(abs, "lex.db")); err != nil {
		return fail("no lex database in %s (set -data to lex's data folder)", abs)
	}
	st, err := store.Open(abs)
	if err != nil {
		return fail("%v", err)
	}
	defer st.Close()
	users, err := st.Users()
	if err != nil {
		return fail("%v", err)
	}
	var user *store.User
	for i := range users {
		if users[i].Name == strings.TrimSpace(name) {
			user = &users[i]
		}
	}
	if user == nil {
		var names []string
		for _, u := range users {
			if u.IsAdmin {
				names = append(names, u.Name+" (admin)")
			} else {
				names = append(names, u.Name)
			}
		}
		if len(names) == 0 {
			return fail("no accounts yet; start lex and create the first administrator")
		}
		return fail("no account named %q; accounts: %s", name, strings.Join(names, ", "))
	}
	password, err := readNewPassword(stdin, stderr, user.Name)
	if err != nil {
		return fail("%v", err)
	}
	devices, _ := st.UserTokens(user.ID)
	if err := st.SetPassword(user.ID, password); err != nil {
		return fail("%v", err)
	}
	fmt.Fprintf(stdout, "password for %s changed; signed out %d device%s\n", user.Name, len(devices), plural(len(devices)))
	return 0
}

// readNewPassword asks for the password twice at a hidden prompt on a
// terminal, else reads the first line of in.
func readNewPassword(in *os.File, prompt io.Writer, name string) (string, error) {
	fd := int(in.Fd())
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && !(errors.Is(err, io.EOF) && line != "") {
			return "", errors.New("no password on stdin")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	ask := func(label string) (string, error) {
		fmt.Fprint(prompt, label)
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(prompt)
		return string(b), err
	}
	first, err := ask("New password for " + name + " (at least 12 characters): ")
	if err != nil {
		return "", err
	}
	again, err := ask("Repeat it: ")
	if err != nil {
		return "", err
	}
	if first != again {
		return "", errors.New("the passwords don't match; nothing changed")
	}
	return first, nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
