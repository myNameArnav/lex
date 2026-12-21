package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestPrepareLAN(t *testing.T) {
	for _, tc := range []struct {
		name, info         string
		cancel, post, fail bool
		status             int
	}{
		{"fresh", `{"setupRequired":true}`, false, true, false, 200},
		{"existing", `{"setupRequired":false}`, false, false, false, 0},
		{"unknown", `{}`, false, false, true, 0},
		{"cancelled", `{"setupRequired":true}`, true, false, true, 0},
		{"rejected", `{"setupRequired":true}`, false, true, true, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posted atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /api/public/info":
					fmt.Fprint(w, tc.info)
				case "POST /api/setup":
					posted.Store(true)
					w.WriteHeader(tc.status)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			err := prepareLAN(srv.URL, func() error {
				if tc.cancel {
					return errors.New("cancel")
				}
				return nil
			}, func() (string, string, error) {
				if !tc.post {
					t.Fatal("unexpected password prompt")
				}
				return "admin", "test-password", nil
			})
			if (err != nil) != tc.fail || posted.Load() != tc.post {
				t.Fatalf("posted=%t err=%v", posted.Load(), err)
			}
		})
	}
}
