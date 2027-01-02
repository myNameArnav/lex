package identity

import (
	"crypto/tls"
	"io"
	"net"
	"sync"
)

// Listen accepts both plain HTTP and TLS with the server's own key on l.
// Browsers, older apps and proxies go on as before.
//
// http.Server doesn't see which of the two a connection uses (Request.TLS
// stays nil): links, cookies and what TVs are told must not become https,
// because nothing but the app accepts this certificate.
func (id *Identity) Listen(l net.Listener) net.Listener { return &listener{l, id.config} }

type listener struct {
	net.Listener
	config *tls.Config
}

func (l *listener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &conn{Conn: c, config: l.config}, nil
}

// handshakeRecord is the first byte of every TLS connection. No HTTP method
// starts with it.
const handshakeRecord = 0x16

// conn finds out what the other side speaks when its first bytes are read,
// which http.Server does on the connection's own goroutine and with a deadline.
type conn struct {
	net.Conn // as accepted
	config   *tls.Config

	mu      sync.Mutex
	secure  *tls.Conn // nil for plain HTTP
	started bool      // only used by Read, which http.Server never calls twice at once
}

func (c *conn) tls() *tls.Conn {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.secure
}

func (c *conn) Read(p []byte) (int, error) {
	if c.started {
		if s := c.tls(); s != nil {
			return s.Read(p)
		}
		return c.Conn.Read(p)
	}
	n, err := c.Conn.Read(p)
	if n == 0 {
		return n, err
	}
	c.started = true
	if p[0] != handshakeRecord {
		return n, err
	}
	s := tls.Server(&replay{Conn: c.Conn, head: append([]byte(nil), p[:n]...)}, c.config)
	c.mu.Lock()
	c.secure = s
	c.mu.Unlock()
	return s.Read(p)
}

func (c *conn) Write(p []byte) (int, error) {
	if s := c.tls(); s != nil {
		return s.Write(p)
	}
	return c.Conn.Write(p)
}

// ReadFrom keeps sendfile for plain HTTP.
func (c *conn) ReadFrom(r io.Reader) (int64, error) {
	if c.tls() == nil {
		if rf, ok := c.Conn.(io.ReaderFrom); ok {
			return rf.ReadFrom(r)
		}
	}
	return io.Copy(struct{ io.Writer }{c}, r)
}

// CloseWrite lets http.Server end an answer before it closes the connection.
func (c *conn) CloseWrite() error {
	if s := c.tls(); s != nil {
		return s.CloseWrite()
	}
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

func (c *conn) Close() error {
	if s := c.tls(); s != nil {
		return s.Close()
	}
	return c.Conn.Close()
}

// replay gives back what was read to find out that it is TLS.
type replay struct {
	net.Conn
	head []byte
}

func (r *replay) Read(p []byte) (int, error) {
	if len(r.head) > 0 {
		n := copy(p, r.head)
		r.head = r.head[n:]
		return n, nil
	}
	return r.Conn.Read(p)
}
