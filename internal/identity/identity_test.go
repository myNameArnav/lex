package identity

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lex/internal/store"
)

func load(t *testing.T, dir string) *Identity {
	t.Helper()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, err := Load(st)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestKeyStaysTheSame(t *testing.T) {
	dir := t.TempDir()
	first, again := load(t, dir), load(t, dir)
	if first.Fingerprint() != again.Fingerprint() {
		t.Error("the key changed when the server started again")
	}
	if other := load(t, t.TempDir()); other.Fingerprint() == first.Fingerprint() {
		t.Error("two servers have the same key")
	}
}

// Whoever restores a backup has the sign-ins back, so apps must still know
// the server.
func TestBackupKeepsTheKey(t *testing.T) {
	dir, fresh := t.TempDir(), t.TempDir()
	want := load(t, dir).Fingerprint()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	backups := t.TempDir()
	b, err := st.Backup(backups, "manual")
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	load(t, fresh)
	if _, err := store.Restore(fresh, filepath.Join(backups, b.Name)); err != nil {
		t.Fatal(err)
	}
	if got := load(t, fresh).Fingerprint(); got != want {
		t.Error("the restored server has another key")
	}
}

func TestProof(t *testing.T) {
	id := load(t, t.TempDir())
	nonce := make([]byte, 32)
	rand.Read(nonce)
	p, err := id.Prove(nonce)
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(p.Key); base64.RawURLEncoding.EncodeToString(sum[:]) != id.Fingerprint() {
		t.Error("the proof has another key than the fingerprint")
	}
	public, err := x509.ParsePKIXPublicKey(p.Key)
	if err != nil {
		t.Fatal(err)
	}
	holds := func(context string, nonce []byte) bool {
		sum := sha256.Sum256(append([]byte(context), nonce...))
		return ecdsa.VerifyASN1(public.(*ecdsa.PublicKey), sum[:], p.Signature)
	}
	if !holds(proofContext, nonce) {
		t.Error("the proof doesn't hold")
	}
	if holds("", nonce) {
		t.Error("the nonce alone was signed: a stranger could have anything signed")
	}
	nonce[0]++
	if holds(proofContext, nonce) {
		t.Error("the proof holds for another nonce")
	}
}

// serve runs an http.Server behind Listen that says how it was reached.
func serve(t *testing.T, id *Identity) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: 300 * time.Millisecond, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			t.Error("the handler sees TLS, so links would become https")
		}
		if r.URL.Path == "/big" {
			http.ServeContent(w, r, "big", time.Time{}, strings.NewReader(strings.Repeat("lex", 1<<20)))
			return
		}
		io.Copy(w, r.Body)
	})}
	go srv.Serve(id.Listen(l))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return l.Addr().String()
}

func TestOnePortSpeaksBoth(t *testing.T) {
	id := load(t, t.TempDir())
	addr := serve(t, id)
	pinned := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, VerifyConnection: func(cs tls.ConnectionState) error {
		if sum := sha256.Sum256(cs.PeerCertificates[0].RawSubjectPublicKeyInfo); base64.RawURLEncoding.EncodeToString(sum[:]) != id.Fingerprint() {
			return errors.New("another key")
		}
		return nil
	}}}
	t.Cleanup(pinned.CloseIdleConnections)
	plain := &http.Transport{}
	t.Cleanup(plain.CloseIdleConnections)
	for scheme, tr := range map[string]*http.Transport{"http": plain, "https": pinned} {
		c := &http.Client{Transport: tr, Timeout: 10 * time.Second}
		for range 3 { // on one connection
			resp, err := c.Post(scheme+"://"+addr, "text/plain", strings.NewReader("hello"))
			if err != nil {
				t.Fatalf("%s: %v", scheme, err)
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if string(b) != "hello" {
				t.Errorf("%s: got %q", scheme, b)
			}
		}
		resp, err := c.Get(scheme + "://" + addr + "/big")
		if err != nil {
			t.Fatalf("%s: %v", scheme, err)
		}
		n, err := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if n != 3<<20 || err != nil {
			t.Errorf("%s: read %d bytes, %v", scheme, n, err)
		}
	}
}

// A connection that says nothing, or stops in the middle of a handshake,
// must neither hold up others nor stay.
func TestSilentConnectionsEnd(t *testing.T) {
	addr := serve(t, load(t, t.TempDir()))
	for name, first := range map[string]string{"silent": "", "half a handshake": "\x16\x03\x01\x02\x00\x01"} {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		io.WriteString(c, first)
		if resp, err := http.Get("http://" + addr); err != nil {
			t.Errorf("%s: others have to wait: %v", name, err)
		} else {
			resp.Body.Close()
		}
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, err := io.Copy(io.Discard, c); errors.Is(err, context.DeadlineExceeded) || err != nil && strings.Contains(err.Error(), "timeout") {
			t.Errorf("%s: still open after the deadline", name)
		}
	}
	http.DefaultClient.CloseIdleConnections()
}
