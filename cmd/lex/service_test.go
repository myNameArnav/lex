package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDownloadUpdate(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	key := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "lex/target", Mode: 0644, Size: 9}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("arm64-rpi")); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ tag, checksum, want, fail string }{
		{"v1.9.9", "", "", ""},
		{"v1.10.0", "", "", ""},
		{"v1.11.0-rc1", "", "", "invalid release tag"},
		{"v1.11.0", "tampered", "", "signature"},
		{"v1.11.0", "replayed", "", "manifest"},
		{"v1.11.0", "wrong", "", "checksum"},
		{"v1.11.0", fmt.Sprintf("%x", sha256.Sum256(archive.Bytes())), "v1.11.0", ""},
	} {
		t.Run(tc.tag+tc.fail, func(t *testing.T) {
			dir := t.TempDir()
			get := func(url string, w io.Writer, _ int64) error {
				const base = "https://github.com/myNameArnav/lex/releases/download/v1.11.0/"
				const name = "lex-linux-arm64-rpi.tar.gz"
				manifest := fmt.Sprintf("# %s\n%s  %s\n", tc.tag, tc.checksum, name)
				if tc.checksum == "replayed" {
					manifest = "# v1.0.0\n" + manifest
				}
				switch url {
				case "https://api.github.com/repos/myNameArnav/lex/releases/latest":
					fmt.Fprintf(w, `{"tag_name":%q}`, tc.tag)
				case base + "checksums.txt":
					io.WriteString(w, manifest)
				case base + "checksums.txt.sig":
					if tc.checksum == "tampered" {
						manifest += "extra"
					}
					w.Write(ed25519.Sign(priv, []byte(manifest)))
				case base + name:
					_, err := w.Write(archive.Bytes())
					return err
				default:
					t.Fatalf("unexpected download %s", url)
				}
				return nil
			}
			got, err := downloadUpdate(dir, "arm64-rpi", "v1.10.0", "", get, key)
			if got != tc.want || (err != nil) != (tc.fail != "") || err != nil && !strings.Contains(err.Error(), tc.fail) {
				t.Fatalf("got %q, %v", got, err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "lex", "target"))
			if tc.want != "" && string(data) != "arm64-rpi" || tc.want == "" && !os.IsNotExist(err) {
				t.Fatalf("unexpected extraction: %q, %v", data, err)
			}
		})
	}
}

func TestDoctorData(t *testing.T) {
	checkData := func(dir string) error {
		c := &checkup{}
		c.data(dir)
		return c.err()
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "lex.db")
	if checkData(dir) == nil {
		t.Fatal("missing database passed")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("doctor created a database")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE libraries(paths TEXT)"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO libraries VALUES (?)", fmt.Sprintf("[%q]", dir)); err != nil {
		t.Fatal(err)
	}
	if err := checkData(dir); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE libraries SET paths=?", fmt.Sprintf("[%q]", path)); err != nil {
		t.Fatal(err)
	}
	if err := checkData(dir); err == nil || !strings.Contains(err.Error(), "is a file, not a folder") {
		t.Fatalf("file accepted as library: %v", err)
	}
}

func TestUpdateSocketHandoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.sock")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	deadline := time.Now().Add(5 * time.Second)
	l.SetDeadline(deadline)
	done := make(chan error, 1)
	go func() { done <- sendUpdate(path, "v1.2.3") }()
	c, err := l.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(deadline)
	b, err := io.ReadAll(c)
	if err != nil || string(b) != "v1.2.3" {
		t.Fatalf("request %q: %v", b, err)
	}
	// A failed worker exits while the requesting server is still alive.
	c.Close()
	select {
	case err := <-done:
		if err != io.EOF {
			t.Fatalf("worker exit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missed worker exit")
	}
}
