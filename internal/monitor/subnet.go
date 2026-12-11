package monitor

import (
	"fmt"
	"net"

	"github.com/remnawave/limiter/internal/ipaddr"
)

func subnetPrefix(ipStr string, v4 int) string {
	ip := ipaddr.Parse(ipStr)
	if ip == nil {
		return ipStr
	}
	if ip4 := ip.To4(); ip4 != nil {
		return fmt.Sprintf("%s/%d", ip4.Mask(net.CIDRMask(v4, 32)), v4)
	}
	return ip.String()
}
