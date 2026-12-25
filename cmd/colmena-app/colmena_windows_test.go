package main

import (
	"net/netip"
	"testing"
)

func TestReachesLoopbackV4(t *testing.T) {
	for raw, want := range map[string]bool{
		"0.0.0.0":          true,
		"::":               true,
		"127.0.0.1":        true,
		"::ffff:127.0.0.1": true,
		"127.0.0.2":        false,
		"::1":              false,
		"192.168.1.5":      false,
	} {
		ip := netip.MustParseAddr(raw)
		if got := reachesLoopbackV4(ip.AsSlice()); got != want {
			t.Errorf("%s = %v, se esperaba %v", raw, got, want)
		}
	}
}
