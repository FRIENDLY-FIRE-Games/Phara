package main

import (
	"net"
	"testing"
)

func TestPresencePrivateListenerExactDedicatedAddress(t *testing.T) {
	a := &net.IPNet{IP: net.ParseIP("172.29.244.2").To4(), Mask: net.CIDRMask(29, 32)}
	b := &net.IPNet{IP: net.ParseIP("172.29.244.2").To4(), Mask: net.CIDRMask(24, 32)}
	for _, v := range []struct {
		ip, sub string
		addrs   []net.Addr
		ok      bool
	}{
		{"172.29.244.2", "172.29.244.0/29", []net.Addr{a}, true},
		{"0.0.0.0", "172.29.244.0/29", []net.Addr{a}, false},
		{"127.0.0.1", "127.0.0.0/29", []net.Addr{a}, false},
		{"8.8.8.2", "8.8.8.0/29", []net.Addr{a}, false},
		{"172.29.244.0", "172.29.244.0/29", []net.Addr{a}, false},
		{"172.29.244.1", "172.29.244.0/29", []net.Addr{a}, false},
		{"172.29.244.7", "172.29.244.0/29", []net.Addr{a}, false},
		{"172.29.244.2", "172.29.244.2/29", []net.Addr{a}, false},
		{"172.29.244.2", "172.29.244.0/24", []net.Addr{b}, false},
		{"172.29.244.2", "172.29.244.0/29", []net.Addr{b}, false},
		{"172.29.244.2", "172.29.244.0/29", nil, false},
		{"172.29.244.2", "172.29.244.0/29", []net.Addr{a, a}, false},
	} {
		got, e := presencePrivateBindAddress(v.ip, v.sub, v.addrs)
		if (e == nil) != v.ok || v.ok && got != "172.29.244.2:8443" || !v.ok && got != "" {
			t.Fatalf("bad listener admission: %s %s", v.ip, v.sub)
		}
	}
}
