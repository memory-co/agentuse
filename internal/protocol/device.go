package protocol

import (
	"fmt"
	"net/netip"
	"strings"
	"unicode"
)

const MaxLocalIPs = 64

var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")

// ParsePublicIP returns the zero address for an invalid, scoped, private or shared address.
func ParsePublicIP(value string) netip.Addr {
	ip, err := netip.ParseAddr(value)
	if err != nil || ip.Zone() != "" || ip.Is4In6() || !ip.IsGlobalUnicast() || ip.IsPrivate() || sharedAddressSpace.Contains(ip) {
		return netip.Addr{}
	}
	return ip
}

func ValidHostname(name string) bool {
	return len(name) <= 255 && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (m *Message) validateDeviceNetwork() error {
	if !ValidHostname(m.Hostname) {
		return fmt.Errorf("invalid device hostname")
	}
	if len(m.LocalIP) > MaxLocalIPs {
		return fmt.Errorf("too many device addresses")
	}
	for _, value := range m.LocalIP {
		ip, err := netip.ParseAddr(value)
		if err != nil || ip.Zone() != "" || !ip.Unmap().IsGlobalUnicast() {
			return fmt.Errorf("invalid local IP")
		}
	}
	if m.PublicIPv4 != "" && !ParsePublicIP(m.PublicIPv4).Is4() {
		return fmt.Errorf("invalid public IPv4")
	}
	if m.PublicIPv6 != "" && !ParsePublicIP(m.PublicIPv6).Is6() {
		return fmt.Errorf("invalid public IPv6")
	}
	return nil
}
