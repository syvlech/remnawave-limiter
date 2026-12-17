package monitor

import (
	"testing"
	"time"

	"github.com/remnawave/limiter/internal/api"
)

func TestDedupeIPs_SameAddressInSeveralForms(t *testing.T) {
	now := time.Now()
	got := dedupeIPs([]api.ActiveIP{
		{IP: "[2001:db8:a:b::1]", LastSeen: now.Add(-time.Minute)},
		{IP: "2001:db8:a:b::1", LastSeen: now},
		{IP: "198.51.100.80:5000", LastSeen: now},
		{IP: "198.51.100.80", LastSeen: now},
	})
	if len(got) != 2 {
		t.Fatalf("адресов %d, ожидалось 2: %+v", len(got), got)
	}
	for _, ip := range got {
		if ip.IP != "2001:db8:a:b::1" && ip.IP != "198.51.100.80" {
			t.Errorf("адрес не приведён к канонической форме: %q", ip.IP)
		}
	}
}

func TestCountASNGroups_PrivacyAddressesOfOneProvider(t *testing.T) {
	const asnA, asnB = 64496, 64497
	ips := []api.ActiveIP{
		{IP: "198.51.100.80", ASN: asnA},
		{IP: "203.0.113.178", ASN: asnB},
	}
	for _, s := range []string{"1", "2", "3", "4", "5"} {
		ips = append(ips, api.ActiveIP{IP: "2001:db8:a:b:" + s + "::1", ASN: asnA})
	}
	if got := countASNGroups(ips); got != 2 {
		t.Errorf("групп %d, ожидалось 2", got)
	}
}

func TestCountASNGroups_ProviderUnknown(t *testing.T) {
	cases := []struct {
		name string
		ips  []string
		want int
	}{
		{"v6_one_subnet_64", []string{"2001:db8:a:b:1::1", "2001:db8:a:b:2::1", "2001:db8:a:b:3::1"}, 1},
		{"v6_two_subnets_64", []string{"2001:db8:a:b::1", "2001:db8:a:c::1"}, 2},
		{"v4_each_own", []string{"192.0.2.1", "192.0.2.2"}, 2},
		{"v4_and_v6", []string{"192.0.2.1", "2001:db8::1", "2001:db8::2"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var ips []api.ActiveIP
			for _, s := range tc.ips {
				ips = append(ips, api.ActiveIP{IP: s})
			}
			if got := countASNGroups(ips); got != tc.want {
				t.Errorf("групп %d, ожидалось %d", got, tc.want)
			}
		})
	}
}
