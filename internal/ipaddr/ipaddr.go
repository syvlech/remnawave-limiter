// Package ipaddr brings addresses received from the panel to one form.
//
// The panel returns IPv6 in brackets ("[2001:db8::1]"), sometimes with a port; net.ParseIP
// does not parse such a string, so each form counted as a separate device and the address
// was lost from the per-provider count.
package ipaddr

import (
	"net"
	"strings"
)

// Parse parses an address in any form: "192.0.2.4", "192.0.2.4:80", "2001:db8::1",
// "[2001:db8::1]", "[2001:db8::1]:80". Unrecognised input gives nil.
func Parse(s string) net.IP {
	s = strings.TrimSpace(s)
	if ip := net.ParseIP(s); ip != nil {
		return ip
	}
	if strings.HasPrefix(s, "[") {
		if host, _, err := net.SplitHostPort(s); err == nil {
			return net.ParseIP(host)
		}
		return net.ParseIP(strings.Trim(s, "[]"))
	}
	if strings.Count(s, ":") == 1 {
		if host, _, err := net.SplitHostPort(s); err == nil {
			return net.ParseIP(host)
		}
	}
	return nil
}

// Normalize returns the canonical form of an address; an unrecognised string is
// returned as is, so no data is lost on it.
func Normalize(s string) string {
	if ip := Parse(s); ip != nil {
		return ip.String()
	}
	return s
}

// Prefix64 is the /64 subnet of an IPv6 address as CIDR; empty for IPv4 and nil.
// IPv6 privacy addresses rotate inside one /64: that is one device.
func Prefix64(ip net.IP) string {
	if ip == nil || ip.To4() != nil {
		return ""
	}
	return (&net.IPNet{IP: ip.Mask(net.CIDRMask(64, 128)), Mask: net.CIDRMask(64, 128)}).String()
}
