package cli

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestStartSettingsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.yaml")
	if settings, err := loadStartSettings(path); err != nil || settings.PublicURL != "" {
		t.Fatal("missing settings should use defaults", settings, err)
	}
	for _, test := range []struct {
		name, yaml, publicURL string
		invalid               bool
	}{
		{name: "empty"},
		{name: "security defaults", yaml: "security:\n  ws_encryption: true\n  prepare_timeout: 30m\n  run_timeout: 24h\n"},
		{name: "unknown security field", yaml: "security:\n  encrypted: true\n", invalid: true},
		{name: "proxy address", yaml: "public_url: https://agentuse.example.com\n", publicURL: "https://agentuse.example.com"},
		{name: "port and path", yaml: "public_url: https://agentuse.example.com:8443/agentuse/\n", publicURL: "https://agentuse.example.com:8443/agentuse/"},
		{name: "unknown field", yaml: "public_uri: https://agentuse.example.com\n", invalid: true},
		{name: "invalid JWT key", yaml: "jwtKey: short\n", invalid: true},
		{name: "invalid yaml", yaml: "public_url: [\n", invalid: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(test.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			settings, err := loadStartSettings(path)
			if test.invalid {
				if err == nil || !strings.Contains(err.Error(), path) {
					t.Fatal("invalid settings must report their file path", err)
				}
			} else if err != nil || settings.PublicURL != test.publicURL {
				t.Fatal(settings, err)
			}
		})
	}
}

func TestJWTKeyPersistsInServerSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.yaml")
	initial := "public_url: https://agentuse.example.com # keep the proxy address\nsecurity:\n  run_timeout: 12h\njwtKey: ''\n"
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	const starters = 6
	results := make(chan startSettings, starters)
	var group sync.WaitGroup
	for range starters {
		group.Go(func() {
			settings, err := loadStartSettings(path)
			if err != nil {
				t.Error(err)
				return
			}
			results <- settings
		})
	}
	group.Wait()
	close(results)
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(saved, []byte("# keep the proxy address")) || bytes.Count(saved, []byte("jwtKey:")) != 1 {
		t.Fatal("initialization should preserve comments and write one key")
	}
	settings, err := loadStartSettings(path)
	if err != nil || len(settings.JWTKey) != 32 {
		t.Fatal("the persisted JWT key should load on restart", err)
	}
	if !bytes.Contains(saved, []byte(base64.RawURLEncoding.EncodeToString(settings.JWTKey))) {
		t.Fatal("jwtKey should be stored in settings.yaml")
	}
	for result := range results {
		if !bytes.Equal(result.JWTKey, settings.JWTKey) || result.PublicURL != "https://agentuse.example.com" || result.Security.RunTimeout != "12h" {
			t.Fatal("concurrent starts should share one key and retain other settings")
		}
	}
	reloaded, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(saved, reloaded) {
		t.Fatal("reloading should leave the settings file as written", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("generated settings permissions: %04o", info.Mode().Perm())
	}
}
