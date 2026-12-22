package screens

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var services = map[string]struct {
	kind string
	port int
}{
	"_googlecast._tcp.local": {Cast, 8009},
	"_fcast._tcp.local":      {FCast, 46899},
}

// Discover asks every local network for TVs (multicast DNS) and returns
// those that answered before ctx ends, by name.
func Discover(ctx context.Context) []Device {
	var mu sync.Mutex
	found := map[string]Device{}
	var wg sync.WaitGroup
	for _, ip := range lanAddrs() {
		wg.Go(func() {
			search(ctx, ip, func(d Device) {
				mu.Lock()
				found[d.ID] = d
				mu.Unlock()
			})
		})
	}
	wg.Wait()
	out := make([]Device, 0, len(found))
	for _, d := range found {
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b Device) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Kind, b.Kind), strings.Compare(a.ID, b.ID))
	})
	return out
}

// lanAddrs are this machine's private IPv4 addresses on networks that carry
// multicast, which leaves out VPN tunnels.
func lanAddrs() []net.IP {
	var out []net.IP
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
				out = append(out, n.IP)
			}
		}
	}
	return out
}

// search sends the query from ip's network a few times, since any packet
// may be lost, and reports each device that answers.
func search(ctx context.Context, ip net.IP, report func(Device)) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
	if err != nil {
		return
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.SetReadDeadline(time.Now()) })
	defer stop()
	q := query()
	go func() {
		for _, wait := range []time.Duration{0, 400 * time.Millisecond, time.Second} {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
				c.WriteToUDP(q, &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353})
			}
		}
	}()
	buf := make([]byte, 9000)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			return
		}
		// The address is the sender's, not one it names: an answer can't
		// point the server at another machine.
		for _, d := range parseAnswer(buf[:n], from.IP.String()) {
			report(d)
		}
	}
}

// query asks for the PTR records of both services, answered to the sender
// (the top bit of the class).
func query() []byte {
	q := []byte{0, 0, 0, 0, 0, byte(len(services)), 0, 0, 0, 0, 0, 0}
	for name := range services {
		for l := range strings.SplitSeq(name, ".") {
			q = append(append(q, byte(len(l))), l...)
		}
		q = append(q, 0, 0, 12, 0x80, 1)
	}
	return q
}

const (
	typePTR = 12
	typeTXT = 16
	typeSRV = 33
)

// parseAnswer reads the devices out of a DNS answer from host. A malformed
// packet gives what was read before the fault.
func parseAnswer(b []byte, host string) []Device {
	if len(b) < 12 || b[2]&0x80 == 0 {
		return nil
	}
	u16 := func(i int) int { return int(binary.BigEndian.Uint16(b[i:])) }
	type rec struct {
		service string
		port    int
		txt     map[string]string
	}
	recs := map[string]*rec{} // by instance name
	get := func(name string) *rec {
		r := recs[name]
		if r == nil {
			r = &rec{}
			recs[name] = r
		}
		return r
	}
	i, ok := 12, true
	for range u16(4) {
		if _, i, ok = dnsName(b, i); !ok || i+4 > len(b) {
			return nil
		}
		i += 4
	}
	for range u16(6) + u16(8) + u16(10) {
		var labels []string
		if labels, i, ok = dnsName(b, i); !ok || i+10 > len(b) {
			break
		}
		typ, n := u16(i), u16(i+8)
		i += 10
		if i+n > len(b) {
			break
		}
		name := strings.Join(labels, "\x00")
		switch typ {
		case typePTR:
			svc := strings.ToLower(strings.Join(labels, "."))
			if inst, _, ok := dnsName(b, i); ok && len(inst) > 1 && services[svc].kind != "" {
				get(strings.Join(inst, "\x00")).service = svc
			}
		case typeSRV:
			if n >= 6 {
				get(name).port = u16(i + 4)
			}
		case typeTXT:
			m := map[string]string{}
			for j := i; j < i+n; {
				l := int(b[j])
				j++
				if j+l > i+n {
					break
				}
				k, v, _ := strings.Cut(string(b[j:j+l]), "=")
				m[strings.ToLower(k)] = v
				j += l
			}
			get(name).txt = m
		}
		i += n
	}
	var out []Device
	for name, r := range recs {
		inst, _, _ := strings.Cut(name, "\x00")
		svc, ok := services[r.service]
		if !ok {
			// Records of a service answered without its PTR.
			_, rest, _ := strings.Cut(name, "\x00")
			if svc, ok = services[strings.ToLower(strings.ReplaceAll(rest, "\x00", "."))]; !ok {
				continue
			}
		}
		d := Device{Name: inst, Kind: svc.kind}
		key := inst
		port := svc.port
		if r.port > 0 {
			port = r.port
		}
		if svc.kind == Cast {
			// The instance name is the model and an id; fn is the name.
			if r.txt["fn"] == "" {
				continue
			}
			d.Name, d.Model = r.txt["fn"], r.txt["md"]
			key = cmp.Or(r.txt["id"], inst)
		}
		if fp := r.txt["fp"]; svc.kind == FCast && parseKey(fp) != nil {
			d.Key = fp
		}
		d.Name = clean(d.Name)
		d.Model = clean(d.Model)
		sum := sha256.Sum256([]byte(key))
		d.ID = svc.kind + "-" + hex.EncodeToString(sum[:8])
		d.Addr = net.JoinHostPort(host, strconv.Itoa(port))
		out = append(out, d)
	}
	return out
}

// clean drops control characters from a name the network gave and shortens it.
func clean(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == 0xfffd {
			return -1
		}
		return r
	}, s))
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	return s
}

// dnsName reads the name at i, following compression pointers, and returns
// the offset after it.
func dnsName(b []byte, i int) (labels []string, next int, ok bool) {
	for jumps := 0; ; {
		if i >= len(b) {
			return nil, 0, false
		}
		l := int(b[i])
		switch {
		case l == 0:
			if next == 0 {
				next = i + 1
			}
			return labels, next, true
		case l >= 0xc0:
			if i+1 >= len(b) || jumps > 20 {
				return nil, 0, false
			}
			if next == 0 {
				next = i + 2
			}
			i = int(binary.BigEndian.Uint16(b[i:]) & 0x3fff)
			jumps++
		default:
			if l > 63 || i+1+l > len(b) || len(labels) > 30 {
				return nil, 0, false
			}
			labels = append(labels, string(b[i+1:i+1+l]))
			i += 1 + l
		}
	}
}
