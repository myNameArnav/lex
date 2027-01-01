package screens

import (
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"lex/internal/flat"
)

// TVs that a search can't reach, such as on another network segment, can be
// added by address. Only FCast v4: a search tells a TV's key, and here the
// one it shows the first time is kept, so another machine can't stand in for
// the TV later.

// ErrKey: the TV has another key than it had.
var ErrKey = errors.New("the TV's key isn't the one it announced")

// ErrAddress: only a machine on a local network can be a TV.
var ErrAddress = errors.New("enter the TV's own address on your network, like 192.168.1.20")

// Address checks an IPv4 address typed for a TV, and adds FCast's port.
func Address(s string) (string, error) {
	ip, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		return "", ErrAddress
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(services["_fcast._tcp.local"].port)), nil
}

// Identify asks the player at addr (host:port) for its name and key.
func Identify(addr string) (Device, error) {
	k, err := connect4(addr, nil, func(Status) {})
	if err != nil {
		return Device{}, err
	}
	defer k.Close()
	k.wait(k.hello, dialTimeout)
	k.mu.Lock()
	defer k.mu.Unlock()
	switch {
	case k.barred:
		return Device{}, ErrNotAllowed
	case !k.greeted:
		return Device{}, ErrClosed
	}
	host, _, _ := net.SplitHostPort(addr)
	key := sha256.Sum256(k.c.ConnectionState().PeerCertificates[0].RawSubjectPublicKeyInfo)
	id := sha256.Sum256([]byte("added " + addr))
	return Device{ID: FCast + "-" + hex.EncodeToString(id[:8]), Name: cmp.Or(clean(k.name), host), Kind: FCast, Addr: addr,
		Key: base64.StdEncoding.EncodeToString(key[:]), Added: true}, nil
}

// introLocked reads the player's introduction.
func (k *fcast4Conn) introLocked(m flat.Reader) {
	can := m.Table(1).Table(0)
	k.name, k.app, k.version = m.Table(0).String(0), m.Table(0).String(1), m.Table(0).String(2)
	k.subs = can.Bool(7)
	k.formats = Formats{Video: can.Strings(2), Audio: can.Strings(3), Subtitles: can.Strings(4)}
	if !k.greeted {
		k.greeted = true
		close(k.hello)
	}
}

// Merge adds the TVs in added that found hasn't got.
func Merge(found, added []Device) []Device {
	out := append([]Device(nil), found...)
	for _, a := range added {
		there := false
		for _, d := range out {
			there = there || d.ID == a.ID || (d.Key != "" && d.Key == a.Key)
		}
		if !there {
			out = append(out, a)
		}
	}
	return out
}
