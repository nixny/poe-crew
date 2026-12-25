package main

import (
	"net"
	"testing"
)

// The exchange listens on Tailscale's address only: other networks hand out 100.64.0.0/10 as well.
func TestTailscaleAddr(t *testing.T) {
	for _, x := range []struct {
		name  string
		addrs []string
		want  string
	}{
		{"utun5", []string{"fe80::1/64", "100.69.1.2/32", "fd7a:115c:a1e0::5/48"}, "100.69.1.2"},
		{"utun5", []string{"fd7a:115c:a1e0::5/48", "100.69.1.2/32"}, "100.69.1.2"},
		{"Tailscale", []string{"100.69.1.2/32"}, "100.69.1.2"}, // Windows with IPv6 switched off
		{"tailscale0", []string{"100.69.1.2/32"}, "100.69.1.2"},
		{"en0", []string{"100.69.1.2/10", "fe80::1/64"}, ""},   // a phone's or a hotel's network
		{"utun3", []string{"100.96.0.7/32", "fd00::7/64"}, ""}, // another VPN
		{"utun5", []string{"fd7a:115c:a1e0::5/48"}, ""},
		{"Tailscale", []string{"192.168.1.5/24", "169.254.1.1/16"}, ""},
		{"en0", nil, ""},
	} {
		var addrs []net.Addr
		for _, s := range x.addrs {
			ip, n, err := net.ParseCIDR(s)
			if err != nil {
				t.Fatal(err)
			}
			addrs = append(addrs, &net.IPNet{IP: ip, Mask: n.Mask})
		}
		if got := tailscaleAddr(x.name, addrs); got != x.want {
			t.Errorf("%s %v: %q, want %q", x.name, x.addrs, got, x.want)
		}
	}
}
