package main

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestInstallPort(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input io.Reader
		want  int
		busy  int
	}{
		{"default", strings.NewReader("\n"), 8240, 0},
		{"custom", strings.NewReader("8420\n"), 8420, 0},
		{"retry", strings.NewReader("\n8241\n9000\n"), 9000, 2},
		{"invalid", strings.NewReader("abc\n0\n1023\n65536\n65535\n"), 65535, 0},
		{"cancel", strings.NewReader(""), 0, 0},
		{"unattended", nil, 8240, 0},
		{"unattended busy", nil, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			calls := 0
			port, err := installPort(tc.input, &output, defaultInstallPort, func(network, addr string) (net.Listener, error) {
				calls++
				if calls <= tc.busy {
					return nil, &net.OpError{Op: "listen", Err: unix.EADDRINUSE}
				}
				return net.Listen(network, "127.0.0.1:0")
			})
			if port != tc.want || (err != nil) != (tc.want == 0) {
				t.Fatalf("port %d, %v, output %s", port, err, &output)
			}
			if tc.want != 0 && calls != tc.busy+1 {
				t.Fatalf("unexpected probes: %d", calls)
			}
		})
	}
	_, err := installPort(nil, io.Discard, defaultInstallPort, func(string, string) (net.Listener, error) { return nil, os.ErrPermission })
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("unexpected error: %v", err)
	}
}
