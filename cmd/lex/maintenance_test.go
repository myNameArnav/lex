package main

import "testing"

func TestMaintenanceWaitsAndCoalesces(t *testing.T) {
	var m maintenance
	m.request(false)
	m.run(true, func(bool) { t.Fatal("ran while busy") })
	var got []bool
	m.run(false, func(sweep bool) {
		got = append(got, sweep)
		m.request(true)
		m.request(false)
	})
	for range 2 {
		m.run(false, func(sweep bool) { got = append(got, sweep) })
	}
	if len(got) != 2 || got[0] || !got[1] {
		t.Fatalf("sweeps %v, want [false true]", got)
	}
}
