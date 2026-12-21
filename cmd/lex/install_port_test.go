package main

import (
	"errors"
	"net"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

func TestInstallPort(t *testing.T) {
	for _, busy := range []int{0, 1, 3, 100} {
		calls := 0
		port, err := installPort(8420, func(network, addr string) (net.Listener, error) {
			calls++
			if calls <= busy {
				return nil, &net.OpError{Op: "listen", Err: unix.EADDRINUSE}
			}
			return net.Listen(network, "127.0.0.1:0")
		})
		if busy == 100 {
			if err == nil || calls != 100 {
				t.Fatalf("exhausted range: %v, %d calls", err, calls)
			}
		} else if err != nil || port != 8420+busy {
			t.Fatalf("%d busy: port %d, %v", busy, port, err)
		}
	}
	_, err := installPort(8420, func(string, string) (net.Listener, error) { return nil, os.ErrPermission })
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("unexpected error: %v", err)
	}
}
