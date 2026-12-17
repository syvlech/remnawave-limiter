package ipaddr

import (
	"net"
	"strings"
)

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

func Normalize(s string) string {
	if ip := Parse(s); ip != nil {
		return ip.String()
	}
	return s
}

func Prefix64(ip net.IP) string {
	if ip == nil || ip.To4() != nil {
		return ""
	}
	return (&net.IPNet{IP: ip.Mask(net.CIDRMask(64, 128)), Mask: net.CIDRMask(64, 128)}).String()
}
