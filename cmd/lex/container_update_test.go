package main

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestContainerMode(t *testing.T) {
	// Unix socket paths are short on macOS, so avoid t.TempDir.
	root, err := os.MkdirTemp("/tmp", "lex")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	want := func(mode string) {
		t.Helper()
		if got := containerMode(root); got != mode {
			t.Fatalf("got %q, want %q", got, mode)
		}
	}
	want("")
	if err := os.MkdirAll(root+"/run/lex-update", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root+"/run/.containerenv", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	want("container")
	l, err := net.Listen("unix", root+containerUpdateSocket)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	want("enabled")
}

// Run the host script against a recording podman and systemctl.
func TestContainerUpdateScript(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("needs bash")
	}
	script, err := filepath.Abs("../../deploy/lex-container-update")
	if err != nil {
		t.Fatal(err)
	}
	const podman = `#!/bin/bash
echo "podman $*" >> "$CALLS"
case "$*" in
"container inspect --format {{.ImageName}} lex") echo "${IMAGE:-ghcr.io/mynamearnav/lex:latest}" ;;
"container inspect --format {{.Image}} lex") echo oldid ;;
"image inspect"*oldid) echo 0.0.9 ;;
"image inspect"*) echo "${PULLED:-0.0.10}" ;;
"exec "*) [[ -z ${BROKEN:-} ]] || grep -q "tag oldid" "$CALLS" ;;
esac
`
	const pulled = "podman pull -q ghcr.io/mynamearnav/lex:0.0.10"
	const switched = "podman tag ghcr.io/mynamearnav/lex:0.0.10 ghcr.io/mynamearnav/lex:latest\nsystemctl restart lex.service"
	const restored = "podman tag oldid ghcr.io/mynamearnav/lex:latest"
	for _, tc := range []struct {
		name, tag, env string
		ok             bool
		want, never    string
	}{
		{"newer", "v0.0.10", "", true, switched, restored},
		{"same", "v0.0.9", "", false, "", "podman pull"},
		{"older", "v0.0.8", "", false, "", "podman pull"},
		{"not a version", "v0.0.10;id", "", false, "", "podman"},
		{"two lines", "v0.0.10\nv0.0.11", "", false, "", "podman"},
		{"empty", "", "", false, "", "podman"},
		{"pinned image", "v0.0.10", "IMAGE=localhost/lex:dev", false, "", "podman pull"},
		{"mislabelled image", "v0.0.10", "PULLED=0.0.7", false, pulled, "systemctl"},
		{"unhealthy release", "v0.0.10", "BROKEN=1", false, restored, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			calls := filepath.Join(dir, "calls")
			for name, body := range map[string]string{"podman": podman, "systemctl": "#!/bin/bash\necho \"systemctl $*\" >> \"$CALLS\"\n"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command("bash", script)
			cmd.Stdin = strings.NewReader(tc.tag)
			cmd.Env = []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "CALLS=" + calls, "LEX_UPDATE_POLL=0", tc.env}
			out, err := cmd.CombinedOutput()
			if (err == nil) != tc.ok {
				t.Fatalf("err %v: %s", err, out)
			}
			raw, _ := os.ReadFile(calls)
			if !strings.Contains(string(raw), tc.want) {
				t.Errorf("missing %q in:\n%s", tc.want, raw)
			}
			if tc.never != "" && strings.Contains(string(raw), tc.never) {
				t.Errorf("unexpected %q in:\n%s", tc.never, raw)
			}
		})
	}
}
