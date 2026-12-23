package screens

import (
	"net"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMACFromARP(t *testing.T) {
	table := `IP address       HW type     Flags       HW address            Mask     Device
192.0.2.7        0x1         0x0         00:00:00:00:00:00     *        eth0
192.0.2.70       0x1         0x2         02:00:00:00:00:70     *        eth0
192.0.2.8        0x1         0x2         02:00:00:00:00:08     *        eth0
`
	for ip, want := range map[string]string{"192.0.2.8": "02:00:00:00:00:08", "192.0.2.70": "02:00:00:00:00:70", "192.0.2.7": "", "192.0.2.9": ""} {
		if got := arpMAC(strings.NewReader(table), ip); got != want {
			t.Errorf("%s: %q, want %q", ip, got, want)
		}
	}
}

func TestBroadcast(t *testing.T) {
	for cidr, want := range map[string]string{"192.0.2.9/24": "192.0.2.255", "10.1.2.3/20": "10.1.15.255"} {
		ip, n, _ := net.ParseCIDR(cidr)
		n.IP = ip
		if got := broadcast(n).String(); got != want {
			t.Errorf("%s: %s, want %s", cidr, got, want)
		}
	}
}

// Only a TV whose hardware address is known gets packets, and one that says no
// isn't asked again.
func TestDialAwake(t *testing.T) {
	var sent atomic.Int32
	old := sendWake
	sendWake = func(string, net.HardwareAddr) { sent.Add(1) }
	defer func() { sendWake = old }()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	if _, err := DialAwake(Device{Kind: FCast, Addr: addr}, func(Status) {}); err == nil || sent.Load() != 0 {
		t.Errorf("without a hardware address: %v, %d packets", err, sent.Load())
	}
	if _, err := DialAwake(Device{Kind: FCast, Addr: addr, MAC: "02:00:00:00:00:01"}, func(Status) {}); err == nil {
		t.Error("connected to nothing")
	}
}
