package main

import "testing"

func TestStandIn(t *testing.T) {
	for _, c := range [][4]string{ // listen, public URL → listens at, found at
		{"127.0.0.1:", "", "127.0.0.1", "127.0.0.1"},
		{"192.0.2.1:8098", "", "192.0.2.1", "192.0.2.1"},
		{":8098", "http://192.0.2.1:8098", "", "192.0.2.1"}, // from a virtual machine, for example
		{"0.0.0.0:8098", "", "0.0.0.0", "127.0.0.1"},
		{"[::1]:8098", "", "::1", "::1"},
	} {
		if host, public := standIn(c[0], c[1]); host != c[2] || public != c[3] {
			t.Errorf("%q %q: %q %q", c[0], c[1], host, public)
		}
	}
}
