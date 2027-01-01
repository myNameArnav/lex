package api

import (
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"lex/internal/identity"
	"lex/internal/store"
)

// Apps learn the server's key and addresses once signed in. Strangers can
// only ask for a proof, which tells them nothing about either.
func TestServerIdentity(t *testing.T) {
	s, h := securityServer(t)
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	token, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	call := func(method, path, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	type me struct {
		Key       string
		Addresses []string
	}
	ask := func() (m me) {
		t.Helper()
		if err := json.Unmarshal(call("GET", "/api/me", "", token).Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	if got := ask(); got.Key != s.Identity.Fingerprint() || got.Addresses == nil || len(got.Addresses) != 0 {
		t.Errorf("a fresh server says %+v", got)
	}
	if w := call("PUT", "/api/admin/config", `{"addresses":"HTTP://192.0.2.10:8420/\nhttps://Lex.example.com:443, https://lex.example.com"}`, token); w.Code != 200 {
		t.Fatalf("saving: %d %s", w.Code, w.Body)
	}
	if got, want := ask().Addresses, []string{"http://192.0.2.10:8420", "https://lex.example.com"}; !reflect.DeepEqual(got, want) {
		t.Errorf("addresses are %q, want %q", got, want)
	}
	for _, bad := range []string{"lex.example.com", "ftp://lex.example.com", "https://", "https://me:secret@lex.example.com", "https://example.com/lex", "https://example.com?a=b"} {
		if w := call("PUT", "/api/admin/config", `{"addresses":"`+bad+`"}`, token); w.Code != 400 {
			t.Errorf("%q was saved: %d", bad, w.Code)
		}
	}

	info := call("GET", "/api/public/info", "", "").Body.String()
	if strings.Contains(info, s.Identity.Fingerprint()) || strings.Contains(info, "example.com") {
		t.Errorf("strangers are told %s", info)
	}
	for _, nonce := range []string{"", "AAAA", "not base64!", strings.Repeat("A", 100)} {
		if w := call("GET", "/api/public/proof?nonce="+strings.ReplaceAll(nonce, " ", "%20"), "", ""); w.Code != http.StatusBadRequest {
			t.Errorf("nonce %q: %d", nonce, w.Code)
		}
	}
	w := call("GET", "/api/public/proof?nonce="+strings.Repeat("A", 43), "", "")
	var p identity.Proof
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != 200 || len(p.Key) == 0 || len(p.Signature) == 0 {
		t.Errorf("proof: %d %v %s", w.Code, err, w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("a proof may be cached")
	}
	for range proofsPerMinute {
		w = call("GET", "/api/public/proof?nonce="+strings.Repeat("A", 43), "", "")
	}
	if w.Code != http.StatusTooManyRequests {
		t.Errorf("proofs aren't limited: %d", w.Code)
	}
}

// Local networks, the remote bitrate limit and the sign-in limits go by the
// client's address, and links by whether a proxy says https. Neither may
// change when an app uses the server's own TLS.
func TestOwnTLSLooksLikeHTTP(t *testing.T) {
	s, _ := securityServer(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	type seen struct{ IP, Proxied string }
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.isHTTPS(r) || s.remote(r) {
			t.Errorf("isHTTPS %v, remote %v", s.isHTTPS(r), s.remote(r))
		}
		ip := s.clientIP(r)
		if _, err := s.St.UpdateConfig(func(c *store.Config) error { c.TrustProxy = true; return nil }); err != nil {
			t.Error(err)
		}
		writeJSON(w, seen{ip, s.clientIP(r)})
		s.St.UpdateConfig(func(c *store.Config) error { c.TrustProxy = false; return nil })
	})}
	go srv.Serve(s.Identity.Listen(l))
	defer srv.Close()
	for _, scheme := range []string{"http", "https"} {
		tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
		r, _ := http.NewRequest("GET", scheme+"://"+l.Addr().String(), nil)
		r.Header.Set("X-Forwarded-For", "203.0.113.9")
		resp, err := (&http.Client{Transport: tr}).Do(r)
		if err != nil {
			t.Fatal(err)
		}
		var got seen
		json.NewDecoder(resp.Body).Decode(&got)
		resp.Body.Close()
		tr.CloseIdleConnections()
		if want := (seen{"127.0.0.1", "203.0.113.9"}); got != want {
			t.Errorf("%s: the client is %+v, want %+v", scheme, got, want)
		}
	}
}

func TestServerAddressesLimit(t *testing.T) {
	var list []string
	for _, c := range "abcdefghi" {
		list = append(list, "https://"+string(c)+".example.com")
	}
	if _, err := store.ServerAddresses(strings.Join(list, ",")); err == nil {
		t.Error("nine addresses were accepted")
	}
	if got, err := store.ServerAddresses(strings.Join(list[:8], ",")); err != nil || len(got) != 8 {
		t.Errorf("eight addresses: %q, %v", got, err)
	}
}
