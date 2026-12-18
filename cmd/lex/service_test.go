package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDownloadUpdate(t *testing.T) {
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
		{"v1.11.0", "wrong", "", "checksum"},
		{"v1.11.0", fmt.Sprintf("%x", sha256.Sum256(archive.Bytes())), "v1.11.0", ""},
	} {
		t.Run(tc.tag+tc.fail, func(t *testing.T) {
			dir := t.TempDir()
			get := func(url string, w io.Writer, _ int64) error {
				const base = "https://github.com/myNameArnav/lex/releases/download/v1.11.0/"
				const name = "lex-linux-arm64-rpi.tar.gz"
				switch url {
				case "https://api.github.com/repos/myNameArnav/lex/releases/latest":
					fmt.Fprintf(w, `{"tag_name":%q}`, tc.tag)
				case base + "checksums.txt":
					fmt.Fprintf(w, "%s  %s\n", tc.checksum, name)
				case base + name:
					_, err := w.Write(archive.Bytes())
					return err
				default:
					t.Fatalf("unexpected download %s", url)
				}
				return nil
			}
			got, err := downloadUpdate(dir, "arm64-rpi", "v1.10.0", get)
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
