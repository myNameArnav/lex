package screens

import "testing"

func TestAsks(t *testing.T) {
	for _, c := range []struct {
		app, version string
		want         bool
	}{{"Plonk", "0.1.4", true}, {"Plonk", "0.1.10", true}, {"Plonk", "1.0", true}, {"Plonk", "0.1.3", false}, {"Plonk", "", false}, {"FCast Receiver", "3.0.0", false}, {"", "", false}} {
		if got := (&fcast4Conn{app: c.app, version: c.version}).Asks(); got != c.want {
			t.Errorf("%s %s: %v", c.app, c.version, got)
		}
	}
}
