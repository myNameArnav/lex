package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the embedded installer with private paths and a recording systemctl.
func TestWebUpdateSetup(t *testing.T) {
	_, body, ok := strings.Cut(serviceScript, "socket=/etc/systemd/system/lex-update.socket")
	if !ok {
		t.Fatal("missing update units")
	}
	body, _, ok = strings.Cut(body, "if [[ $action == uninstall ]]; then")
	if !ok {
		t.Fatal("missing uninstall boundary")
	}
	script := `set -euo pipefail
root=$PWD
socket=$root/lex-update.socket
systemctl() { echo "$*" >> calls; }
die() { exit 1; }
action=$1
` + strings.ReplaceAll(body, "/etc/systemd/system/", "$root/") + `
setup_web
`
	dir := t.TempDir()
	run := func(action string) {
		t.Helper()
		cmd := exec.Command("bash", "-c", script, "test", action)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", action, err, out)
		}
	}
	run("install")
	run("setup-web")
	run("disable-web")
	run("update")
	run("enable-web")
	calls, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(calls), "enable --now lex-update.socket") != 3 || strings.Count(string(calls), "disable --now lex-update.socket") != 1 {
		t.Fatalf("unexpected calls: %s", calls)
	}
}
