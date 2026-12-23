package screens

import (
	"bufio"
	"errors"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"
)

// A TV in standby may sleep so deeply that it neither answers a search nor
// takes a connection, or only now and then. A magic packet (Wake-on-LAN) wakes
// it. That turns on its screen too, so it is only for starting a title.

const (
	wakeFor   = 20 * time.Second // how long a TV gets to wake up
	wakeEvery = time.Second      // packets get lost, or come too early
)

// sendWake is replaced by tests.
var sendWake = magicPackets

// DialAwake is Dial for starting a title: it wakes the TV if d.MAC is known.
func DialAwake(d Device, on func(Status)) (Conn, error) {
	mac, err := net.ParseMAC(d.MAC)
	if err != nil || len(mac) != 6 {
		return Dial(d, on)
	}
	send, stop := sendWake, make(chan struct{})
	defer close(stop)
	go func() {
		t := time.NewTicker(wakeEvery)
		defer t.Stop()
		for {
			send(d.Addr, mac)
			select {
			case <-stop:
				return
			case <-t.C:
			}
		}
	}()
	for end := time.Now().Add(wakeFor); ; time.Sleep(wakeEvery / 2) {
		conn, err := Dial(d, on)
		// Anything but an unreachable TV is its own answer.
		var fault net.Error
		if !errors.As(err, &fault) || errors.Is(err, syscall.ECONNREFUSED) || time.Now().After(end) {
			return conn, err
		}
	}
}

// magicPackets sends one to the TV's networks, as it may have another address
// by now, and one to its last address.
func magicPackets(addr string, mac net.HardwareAddr) {
	c, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return
	}
	defer c.Close()
	host, _, _ := net.SplitHostPort(addr)
	ip := net.ParseIP(host).To4()
	if ip == nil {
		return
	}
	packet := slices.Concat(slices.Repeat([]byte{0xff}, 6), slices.Repeat([]byte(mac), 16))
	for _, to := range append(broadcasts(ip), ip) {
		c.WriteToUDP(packet, &net.UDPAddr{IP: to, Port: 9})
	}
}

// broadcasts are the broadcast addresses of this machine's networks with ip.
func broadcasts(ip net.IP) []net.IP {
	var out []net.IP
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && n.Contains(ip) {
			out = append(out, broadcast(n))
		}
	}
	return out
}

func broadcast(n *net.IPNet) net.IP {
	ip, mask := slices.Clone(n.IP.To4()), n.Mask[len(n.Mask)-4:]
	for i := range ip {
		ip[i] |= ^mask[i]
	}
	return ip
}

// MAC is the hardware address of a device just spoken to, or "" when it isn't
// known: the device is on another network, or this isn't Linux.
func MAC(addr string) string {
	host, _, _ := net.SplitHostPort(addr)
	f, err := os.Open("/proc/net/arp")
	if err != nil {
		return ""
	}
	defer f.Close()
	return arpMAC(f, host)
}

func arpMAC(table io.Reader, ip string) string {
	for s := bufio.NewScanner(table); s.Scan(); {
		// IP address, HW type, flags, HW address, mask, device
		f := strings.Fields(s.Text())
		if len(f) >= 4 && f[0] == ip && f[3] != "00:00:00:00:00:00" {
			if mac, err := net.ParseMAC(f[3]); err == nil && len(mac) == 6 {
				return mac.String()
			}
		}
	}
	return ""
}
