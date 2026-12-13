package setting

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestLoadStartupConfigurationPrecedence(t *testing.T) {
	for _, key := range []string{"AGENTUSE_ADDR", "AGENTUSE_DB_DRIVER", "AGENTUSE_DB", "AGENTUSE_PUBLIC_URL", "AGENTUSE_SECURITY_KEY"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	cfg, err := loadStartup(nil, dir)
	if err != nil || cfg.Addr != ":8080" || cfg.Database.Driver != "sqlite" || cfg.Database.DSN != filepath.Join(dir, "server.db") {
		t.Fatal("startup defaults were lost", err)
	}
	local := []byte("addr: ':8081'\npublic_url: https://example.test\ndatabase:\n  driver: sqlite\n  dsn: local.db\nsecurity:\n  prepare_timeout: 2m\n")
	if err := os.WriteFile(filepath.Join(dir, "settings.yaml"), local, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = loadStartup(nil, dir)
	if err != nil || cfg.Addr != ":8081" || cfg.PublicURL != "https://example.test" || cfg.Database.DSN != "local.db" || cfg.PrepareTimeout != 2*time.Minute {
		t.Fatal("startup did not use settings.yaml", err)
	}
	t.Setenv("AGENTUSE_DB", "from-env.db")
	t.Setenv("AGENTUSE_ADDR", ":8082")
	cfg, err = loadStartup([]string{"--addr=:8083", "--reset-admin-password", "--recover-server-security"}, dir)
	if err != nil || cfg.Addr != ":8083" || cfg.Database.DSN != "from-env.db" {
		t.Fatal("CLI and environment overrides were not applied", err)
	}
	if got := strings.Join(cfg.RestartArgs, " "); got != "start --addr=:8083" {
		t.Fatalf("unexpected restart arguments %q", got)
	}
	if _, err := loadStartup([]string{"--db-driver=postgres"}, dir); err == nil || !strings.Contains(err.Error(), "AGENTUSE_SECURITY_KEY") {
		t.Fatal("overridden external database driver must require the encryption key", err)
	}
}

func TestMetricStartup(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.yaml"), []byte("metric:\n  driver: remote\n  remote_write_url: https://store/write\n  tenant: file\n  query_url: https://store\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENTUSE_METRIC_TENANT", "env")
	t.Setenv("AGENTUSE_METRIC_TOKEN", "secret")
	t.Setenv("AGENTUSE_METRIC_REMOTE_WRITE_URL", "https://env/write")
	cfg, err := loadStartup([]string{"--metric-tenant", "flag"}, dir)
	if err != nil || cfg.Metric.Driver != "remote" || cfg.Metric.WriteURL != "https://env/write" || cfg.Metric.Tenant != "flag" || cfg.Metric.Token != "secret" || cfg.Metric.QueryURL != "https://store" || strings.Contains(strings.Join(cfg.RestartArgs, " "), "secret") {
		t.Fatal("invalid metric configuration", err)
	}
}

func TestPreviewSecurityPrecedence(t *testing.T) {
	t.Setenv("AGENTUSE_DB_DRIVER", "sqlite")
	for _, tc := range []struct {
		name, yaml, sandboxEnv, referrerEnv string
		args                                []string
		want                                PreviewSecurity
	}{
		{name: "default"},
		{name: "sandbox only", yaml: "sandbox: true", want: PreviewSecurity{Sandbox: true}},
		{name: "referrer only", yaml: "no_referrer: true", want: PreviewSecurity{NoReferrer: true}},
		{name: "environment overrides file", yaml: "sandbox: true", sandboxEnv: "false", referrerEnv: "true", want: PreviewSecurity{NoReferrer: true}},
		{name: "CLI overrides environment", sandboxEnv: "false", referrerEnv: "true", args: []string{"--security-preview-sandbox", "--security-preview-no-referrer=false"}, want: PreviewSecurity{Sandbox: true}},
		{name: "both", yaml: "sandbox: true\n    no_referrer: true", want: PreviewSecurity{Sandbox: true, NoReferrer: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("AGENTUSE_SECURITY_PREVIEW_SANDBOX", tc.sandboxEnv)
			t.Setenv("AGENTUSE_SECURITY_PREVIEW_NO_REFERRER", tc.referrerEnv)
			if tc.yaml != "" {
				if err := os.WriteFile(filepath.Join(dir, "settings.yaml"), []byte("security:\n  preview:\n    "+tc.yaml+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := loadStartup(tc.args, dir)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.PreviewSecurity != tc.want {
				t.Fatalf("preview security = %+v, want %+v", cfg.PreviewSecurity, tc.want)
			}
		})
	}
	for _, key := range []string{"AGENTUSE_SECURITY_PREVIEW_SANDBOX", "AGENTUSE_SECURITY_PREVIEW_NO_REFERRER"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "invalid")
			if _, err := loadStartup(nil, t.TempDir()); err == nil || !strings.Contains(err.Error(), key) {
				t.Fatal("invalid boolean should fail startup", err)
			}
		})
	}
}
