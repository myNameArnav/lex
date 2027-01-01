package screens

import (
	"strconv"
	"strings"
)

// Plonk asks "Are you still watching?" by itself when its queue has gone on
// for long enough, since this version also when a server feeds the queue.
const (
	asksApp     = "Plonk"
	asksVersion = "0.1.4"
)

func (k *castConn) Asks() bool  { return false }
func (k *fcastConn) Asks() bool { return false }

func (k *fcast4Conn) Asks() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.app == asksApp && !older(k.version, asksVersion)
}

// older compares versions like 0.1.4. Anything else counts as 0.
func older(v, than string) bool {
	a, b := strings.Split(v, "."), strings.Split(than, ".")
	for i := range b {
		x, y := 0, 0
		if i < len(a) {
			x, _ = strconv.Atoi(a[i])
		}
		y, _ = strconv.Atoi(b[i])
		if x != y {
			return x < y
		}
	}
	return false
}
