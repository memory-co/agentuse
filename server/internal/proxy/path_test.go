package proxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	sdk "github.com/memory-co/agentuse/sdk/golang"

	"github.com/memory-co/agentuse/server/internal/service"
)

func TestPreviewMode(t *testing.T) {
	const id = "1234567890abcdef1234567890abcdef"
	for _, tt := range []struct {
		name, publicURL, domain, want string
	}{
		{"default", "", "", "/proxy/" + id + "/"},
		{"http", "http://localhost:8080", "", "http://localhost:8080/proxy/" + id + "/"},
		{"public", "https://app.example.org:443/", " ", "https://app.example.org/proxy/" + id + "/"},
		{"base path", "https://app.example.org/app/", "", "https://app.example.org/app/proxy/" + id + "/"},
		{"domain", "https://app.example.org", "preview.example.net", "https://" + id + ".preview.example.net/"},
		{"invalid domain", "https://app.example.org", "preview.example.org", ""},
		{"domain without TLS", "http://app.example.org", "preview.example.net", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, err := New(t.Context(), Config{PublicURL: tt.publicURL, Domain: tt.domain, WindowMiB: 4, MaxStreams: 16}, &service.Service{}, nil)
			if tt.want == "" {
				if err == nil {
					t.Fatal("invalid domain configuration fell back to path mode")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := s.portURL(id); got != tt.want {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
			r := httptest.NewRequest(http.MethodGet, "https://app.example.org/proxy/"+id+"/", nil)
			w := httptest.NewRecorder()
			handled := s.ServePreview(w, r)
			if handled != (s.domain == "") || (handled && w.Code != http.StatusUnauthorized) {
				t.Fatalf("unexpected path dispatch %v, status %d", handled, w.Code)
			}
		})
	}
}

func TestManagedPreviewDeadlineCancelsStreamsWithoutSweep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, err := New(t.Context(), Config{WindowMiB: 4, MaxStreams: 16}, &service.Service{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		key := deviceKey{"default", "device", true}
		deadline := time.Now().Add(time.Minute)
		if err := s.applyPortsLocked(key, "owner", []sdk.DevicePort{{ID: "app", Port: 7788, ExpiresAt: deadline.Unix()}, {ID: "api", Port: 7789}}, nil); err != nil {
			t.Fatal(err)
		}
		p := s.previews["app"]
		if !p.allows("owner") {
			t.Fatal("preview not accessible before deadline")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if p.allows("owner") || !errors.Is(p.ctx.Err(), context.DeadlineExceeded) || !s.previews["api"].allows("owner") {
			t.Fatal("expiry failed to cancel only the expired preview")
		}
	})
}

func TestPathSandboxPolicy(t *testing.T) {
	for _, tc := range []struct {
		name                string
		sandbox, noReferrer bool
		referrer            string
	}{
		{"default", false, false, "same-origin"},
		{"sandbox", true, false, "same-origin"},
		{"no referrer", false, true, "no-referrer"},
		{"both", true, true, "no-referrer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := New(t.Context(), Config{PathSandbox: tc.sandbox, PathNoReferrer: tc.noReferrer, WindowMiB: 4, MaxStreams: 16}, &service.Service{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodPost, "https://app.example.org/", nil)
			h := make(http.Header)
			h.Set("Referrer-Policy", "no-referrer")
			h.Add("Content-Security-Policy", "default-src 'self'")
			h.Add("Content-Security-Policy", "frame-ancestors 'none'")
			s.scopeResponse(h, r, "test")
			policies := h.Values("Content-Security-Policy")
			if !slices.Contains(policies, "default-src 'self'") || !slices.Contains(policies, "frame-ancestors 'none'") || slices.Contains(policies, "sandbox allow-scripts allow-forms") != tc.sandbox || h.Get("Referrer-Policy") != tc.referrer {
				t.Fatalf("unexpected preview headers: %v", h)
			}
			for _, origin := range []string{"null", "https://other.example.org", "https://app.example.org"} {
				r.Header.Set("Origin", origin)
				if s.allowedOrigin(r) != (origin == "https://app.example.org") {
					t.Fatalf("unexpected origin policy for %q", origin)
				}
			}
		})
	}
}
