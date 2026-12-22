package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

//go:embed release.pub
var releaseKey []byte

type fetchFunc func(string, io.Writer, int64) error

func validTag(tag string) bool       { return releaseTag.MatchString(tag) && semver.IsValid(tag) }
func newer(tag, current string) bool { return semver.Compare(tag, current) > 0 }

var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

func fetchRelease(url string, w io.Writer, limit int64) error {
	timeout := 30 * time.Second
	if strings.HasSuffix(url, ".tar.gz") {
		timeout = 10 * time.Minute
	}
	client := &http.Client{Timeout: timeout}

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

func latestRelease(get fetchFunc) (string, error) {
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
	if !validTag(tag) {
		return "", fmt.Errorf("invalid release tag %q", tag)
	}
	return tag, nil
}

func verifyManifest(key, manifest, sig []byte, tag string) error {
	block, _ := pem.Decode(key)
	if block == nil {
		return fmt.Errorf("invalid release key")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return err
	}
	pub, ok := parsed.(ed25519.PublicKey)
	if !ok || !ed25519.Verify(pub, manifest, sig) {
		return fmt.Errorf("invalid release signature")
	}
	if !bytes.HasPrefix(manifest, []byte("# "+tag+"\n")) {
		return fmt.Errorf("manifest does not match %s", tag)
	}
	return nil
}

func downloadUpdate(dir, target, current, tag string, get fetchFunc, key []byte) (string, error) {
	if tag == "" {
		var err error
		tag, err = latestRelease(get)
		if err != nil {
			return "", err
		}
	}
	if !validTag(tag) {
		return "", fmt.Errorf("invalid release tag %q", tag)
	}
	if !newer(tag, current) {
		return "", nil
	}
	name := "lex-linux-" + target + ".tar.gz"
	base := "https://github.com/myNameArnav/lex/releases/download/" + tag + "/"
	fmt.Printf("Downloading Lex %s (%s)…\n", tag, target)
	var body, sig bytes.Buffer
	if err := get(base+"checksums.txt", &body, 1<<20); err != nil {
		return "", err
	}
	if err := get(base+"checksums.txt.sig", &sig, ed25519.SignatureSize); err != nil {
		return "", err
	}
	if err := verifyManifest(key, body.Bytes(), sig.Bytes(), tag); err != nil {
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

const updateSocket = "/run/lex-update.sock"

// The host's update socket, bind-mounted into a container by lex.container.
const containerUpdateSocket = "/run/lex-update/update.sock"

func isSocket(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode()&os.ModeSocket != 0
}

// containerMode reports how a container updates, or "" outside one. Podman
// and Docker each leave a marker file.
func containerMode(root string) string {
	for _, marker := range []string{"/run/.containerenv", "/.dockerenv"} {
		if _, err := os.Stat(root + marker); err == nil {
			if isSocket(root + containerUpdateSocket) {
				return "enabled"
			}
			return "container"
		}
	}
	return ""
}

func updateMode() string {
	if mode := containerMode(""); mode != "" {
		return mode
	}
	exe, err := os.Executable()
	current, resolveErr := filepath.EvalSymlinks("/opt/lex/current/lex")
	if err != nil || resolveErr != nil || exe != current {
		return "manual"
	}
	if _, err := os.Stat("/opt/lex/managed"); err != nil {
		return "manual"
	}
	if _, err := os.Stat("/opt/lex/web-updates-disabled"); err == nil {
		return "disabled"
	}
	if isSocket(updateSocket) {
		return "enabled"
	}
	return "managed"
}

func requestUpdate(tag string) error {
	if containerMode("") != "" {
		return sendUpdate(containerUpdateSocket, tag)
	}
	return sendUpdate(updateSocket, tag)
}

func sendUpdate(socket, tag string) error {
	c, err := net.DialTimeout("unix", socket, 5*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.SetDeadline(time.Now().Add(21 * time.Minute)); err != nil {
		return err
	}
	if _, err := io.WriteString(c, tag); err != nil {
		return err
	}
	if err := c.(*net.UnixConn).CloseWrite(); err != nil {
		return err
	}
	var b [1]byte
	_, err = c.Read(b[:])
	return err
}
