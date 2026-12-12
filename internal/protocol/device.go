package protocol

import (
	"fmt"
	"math"
	"net/netip"
	"strings"
	"unicode"
	"unicode/utf8"

	sdk "github.com/memory-co/agentuse/sdk/golang"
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

// Serial numbers are optional inventory data, never authentication material.
func SerialNumber(raw string) string {
	value := strings.TrimSpace(raw)
	if len(value) > 128 || !utf8.ValidString(value) || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return ""
	}
	switch strings.ToLower(strings.TrimRight(value, ".")) {
	case "none", "unknown", "not specified", "to be filled by o.e.m", "to be filled by oem", "system serial number", "default string", "not applicable", "n/a", "invalid", "not available", "123456789", "0123456789":
		return ""
	}
	if strings.Trim(value, "0-fF ") == "" {
		return ""
	}
	return value
}

func (m Message) validateDeviceMetrics() error {
	v := m.Metrics
	if v == nil {
		return nil
	}
	if v.SampledAt <= 0 || v.SampledAt > 253402300799 {
		return fmt.Errorf("invalid device sample time")
	}
	if l := v.Load; l != nil {
		for _, avg := range []float64{l.One, l.Five, l.Fifteen} {
			if avg < 0 || math.IsNaN(avg) || math.IsInf(avg, 0) {
				return fmt.Errorf("invalid load average")
			}
		}
	}
	if c := v.CPU; c != nil && (c.TotalCores <= 0 || !(c.UsedCores >= 0 && c.UsedCores <= float64(c.TotalCores))) {
		return fmt.Errorf("invalid CPU usage")
	}
	for _, b := range []*sdk.DeviceBytes{v.Memory, v.Disk} {
		if b != nil && (b.Total == 0 || b.Used > b.Total) {
			return fmt.Errorf("invalid memory or disk usage")
		}
	}
	return nil
}
