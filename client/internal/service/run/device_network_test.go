package run

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/memory-co/agentuse/internal/protocol"
)

func TestLocalIPList(t *testing.T) {
	var addresses []netip.Addr
	for _, value := range []string{
		"127.0.0.1", "::1", "0.0.0.0", "::", "224.0.0.1", "169.254.1.1", "fe80::1",
		"fd00::3", "192.168.1.5", "10.0.0.1", "192.168.1.5",
	} {
		addresses = append(addresses, netip.MustParseAddr(value))
	}
	if got := localIPList(addresses); !slices.Equal(got, []string{"10.0.0.1", "192.168.1.5", "fd00::3"}) {
		t.Fatal(got)
	}
	for i := 0; i < protocol.MaxLocalIPs; i++ {
		addresses = append(addresses, netip.AddrFrom4([4]byte{10, 1, 0, byte(i)}))
	}
	if got := len(localIPList(addresses)); got != protocol.MaxLocalIPs {
		t.Fatal(got)
	}
}

func TestPublicIPFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Accept") != "text/plain" {
			t.Error("expected plain IP request")
		}
		switch r.URL.Path {
		case "/error":
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte("203.0.113.6"))
		case "/long":
			w.Write([]byte("203.0.113.1" + strings.Repeat(" ", 80)))
		case "/malformed":
			w.Write([]byte("203.0.113.1, 203.0.113.2"))
		case "/private":
			w.Write([]byte("192.168.1.5"))
		case "/shared":
			w.Write([]byte("100.64.0.1"))
		case "/ipv6":
			w.Write([]byte("  2001:db8::5\n"))
		case "/ipv4":
			w.Write([]byte("203.0.113.2\n"))
		default:
			t.Error("unnecessary lookup")
		}
	}))
	defer server.Close()
	base := server.URL
	urls := []string{base + "/error", base + "/long", base + "/malformed", base + "/private", base + "/shared"}
	if got := firstPublicIP(t.Context(), server.Client(), netip.Addr.Is4, urls...); got != "" {
		t.Fatal("expected empty IP", got)
	}
	if got := firstPublicIP(t.Context(), server.Client(), netip.Addr.Is6, base+"/ipv4", base+"/ipv6", base+"/extra"); got != "2001:db8::5" {
		t.Fatal("IPv6 fallback", got)
	}
	if got := firstPublicIP(t.Context(), server.Client(), netip.Addr.Is4, base+"/ipv6", base+"/ipv4", base+"/extra"); got != "203.0.113.2" {
		t.Fatal("IPv4 fallback", got)
	}
}

type ipTransport func(*http.Request) (*http.Response, error)

func (f ipTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestDeviceNetworkOnceAcrossEndpoints(t *testing.T) {
	for _, tc := range []struct {
		v4, v6   string
		requests int32
	}{
		{"203.0.113.2", "2001:db8::2", 2},
		{"203.0.113.2", "", 4},
		{"", "2001:db8::2", 4},
		{"", "", 6},
	} {
		s, err := openFileServices(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		var lookups atomic.Int32
		release := make(chan struct{})
		client := &http.Client{Transport: ipTransport(func(req *http.Request) (*http.Response, error) {
			lookups.Add(1)
			select {
			case <-release:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
			var address string
			switch req.URL.Host {
			case "api.ipify.org":
				address = tc.v4
			case "api6.ipify.org":
				address = tc.v6
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(address))}, nil
		})}
		first := &endpointConnection{cfg: Config{RunService: s}}
		second := &endpointConnection{cfg: Config{RunService: s}}
		s.startDeviceNetwork(client)
		s.startDeviceNetwork(client)
		before := first.heartbeat()
		if before.PublicIPv4 != "" || before.PublicIPv6 != "" {
			t.Fatal("lookup should still be pending")
		}
		close(release)
		s.localWG.Wait()
		s.startDeviceNetwork(client)
		s.localWG.Wait()
		for _, conn := range []*endpointConnection{first, second, first} {
			got := conn.heartbeat()
			if got.PublicIPv4 != tc.v4 || got.PublicIPv6 != tc.v6 || got.Hostname != before.Hostname || !slices.Equal(got.LocalIP, before.LocalIP) {
				t.Fatal("inconsistent snapshot across heartbeats")
			}
		}
		if lookups.Load() != tc.requests {
			t.Fatalf("got %d public IP queries, want %d", lookups.Load(), tc.requests)
		}
	}
}

func TestSerialFallbackAndHeartbeat(t *testing.T) {
	for _, dmi := range []string{"", "To be filled by O.E.M."} {
		serial, _ := linuxSerial(func(path string) ([]byte, error) {
			if strings.HasSuffix(path, "product_serial") {
				if dmi == "" {
					return nil, os.ErrPermission
				}
				return []byte(dmi), nil
			}
			return []byte("ARM-test-123\x00\n"), nil
		})
		if serial != "ARM-test-123" {
			t.Fatal("device tree fallback failed")
		}
		s := &Service{}
		s.network.sn = serial
		conn := endpointConnection{cfg: Config{RunService: s}}
		if conn.heartbeat().SN != serial {
			t.Fatal("serial missing from heartbeat")
		}
	}
	sn, reason := linuxSerial(func(path string) ([]byte, error) {
		if strings.HasSuffix(path, "product_serial") {
			return nil, os.ErrPermission
		}
		return nil, os.ErrNotExist
	})
	if sn != "" || !strings.Contains(reason, "permission denied") {
		t.Fatal("missing permission diagnostic", reason)
	}
	sn, reason = linuxSerial(func(path string) ([]byte, error) {
		if strings.HasPrefix(path, "/proc/") {
			return []byte("ARM-fallback"), nil
		}
		return nil, os.ErrNotExist
	})
	if sn != "ARM-fallback" || reason != "" {
		t.Fatal("missing proc device tree fallback", reason)
	}
}

func TestSerialFallbackConfiguration(t *testing.T) {
	if deviceSerial("native", "configured") != "native" || deviceSerial("", " configured\n") != "configured" || deviceSerial("", "System Serial Number") != "" {
		t.Fatal("configured fallback must respect native serial and reject placeholders")
	}
}

func TestContainerSerialIsolation(t *testing.T) {
	for _, marker := range []string{"/.dockerenv", "/run/.containerenv", "/run/systemd/container", "/var/run/secrets/kubernetes.io/serviceaccount"} {
		if !linuxContainer(func(path string) bool { return path == marker }, nil) {
			t.Fatal("missed container marker", marker)
		}
	}
	for _, cg := range []string{"0::/docker/123", "0::/kubepods.slice/pod", "0::/user.slice/libpod-123.scope", "0::/system.slice/cri-containerd-123.scope", "0::/system.slice/agentuse.service"} {
		got := linuxContainer(func(string) bool { return false }, func(string) ([]byte, error) { return []byte(cg), nil })
		if got == strings.Contains(cg, "agentuse.service") {
			t.Fatal(cg, got)
		}
	}
	t.Setenv("AGENTUSE_CONTAINER", "1")
	t.Setenv("AGENTUSE_DEVICE_SN", "shared-host")
	s := &Service{localCtx: t.Context()}
	s.startDeviceNetwork(&http.Client{Transport: ipTransport(func(*http.Request) (*http.Response, error) { return nil, os.ErrNotExist })})
	s.localWG.Wait()
	conn := endpointConnection{cfg: Config{RunService: s}}
	m := conn.heartbeat()
	if !m.Containerized || m.SN != "" {
		t.Fatal("container exposed host serial")
	}
}
