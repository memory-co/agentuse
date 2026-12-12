package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"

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
