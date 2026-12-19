package run

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/memory-co/agentuse/internal/protocol"
)

type deviceNetwork struct {
	once          sync.Once
	sn            string
	containerized bool
	hostname      string
	localIP       []string
	publicIPv4    string
	publicIPv6    string
}

// All endpoints share one startup snapshot, including an empty lookup result.
// A slow or unreachable public IP service must not delay the first connection.
func (s *Service) startDeviceNetwork(client *http.Client) {
	s.network.once.Do(func() {
		name, _ := os.Hostname()
		name = strings.TrimSpace(name)
		if protocol.ValidHostname(name) {
			s.network.hostname = name
		}
		s.network.localIP = localAddresses()
		s.network.containerized = runningInContainer()
		s.localWG.Go(func() {
			if s.network.containerized {
				return // The Server assigns a serial per authenticated registration.
			}
			detected, reason := machineSerial(s.localCtx)
			sn := deviceSerial(detected, os.Getenv("AGENTUSE_DEVICE_SN"))
			if sn == "" && s.log != nil {
				s.log.Printf("device SN unavailable: %s; check Client permissions or set AGENTUSE_DEVICE_SN to the machine serial", reason)
			}
			s.localMu.Lock()
			s.network.sn = sn
			s.localMu.Unlock()
		})
		lookup := func(dst *string, family func(netip.Addr) bool, urls ...string) {
			s.localWG.Go(func() {
				ip := firstPublicIP(s.localCtx, client, family, urls...)
				s.localMu.Lock()
				*dst = ip
				s.localMu.Unlock()
			})
		}
		lookup(&s.network.publicIPv4, netip.Addr.Is4, "https://api.ipify.org", "https://ipv4.icanhazip.com/", "https://v4.ident.me/")
		lookup(&s.network.publicIPv6, netip.Addr.Is6, "https://api6.ipify.org", "https://ipv6.icanhazip.com/", "https://v6.ident.me/")
	})
}

func localAddresses() []string {
	interfaces, _ := net.Interfaces()
	var addresses []netip.Addr
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			if network, ok := addr.(*net.IPNet); ok {
				if ip, ok := netip.AddrFromSlice(network.IP); ok {
					addresses = append(addresses, ip.Unmap())
				}
			}
		}
	}
	return localIPList(addresses)
}

func localIPList(addresses []netip.Addr) []string {
	// Keep IPv4 first and the order stable across restarts.
	slices.SortFunc(addresses, netip.Addr.Compare)
	var out []string
	for _, ip := range slices.Compact(addresses) {
		if ip.IsGlobalUnicast() && ip.Zone() == "" {
			out = append(out, ip.String())
			if len(out) == protocol.MaxLocalIPs {
				break
			}
		}
	}
	return out
}

var publicIPClient = &http.Client{
	Timeout:       2 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func firstPublicIP(ctx context.Context, client *http.Client, family func(netip.Addr) bool, urls ...string) string {
	for _, url := range urls {
		if ctx.Err() != nil {
			break
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "text/plain")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 65))
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK || len(body) > 64 {
			continue
		}
		ip := protocol.ParsePublicIP(strings.TrimSpace(string(body)))
		if family(ip) {
			return ip.String()
		}
	}
	return ""
}
