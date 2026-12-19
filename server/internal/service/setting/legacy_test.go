package setting

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/server/internal/security"
)

func TestSecurityKeyRequiredForExternalDatabases(t *testing.T) {
	t.Setenv("AGENTUSE_SECURITY_KEY", "")
	if err := os.Unsetenv("AGENTUSE_SECURITY_KEY"); err != nil {
		t.Fatal(err)
	}
	if key, err := securityKey("sqlite"); err != nil || len(key) != 0 {
		t.Fatal("SQLite should work with only its database file", err)
	}
	for _, driver := range []string{"mysql", "postgres"} {
		if _, err := securityKey(driver); err == nil {
			t.Fatalf("%s accepted a missing encryption key", driver)
		}
	}
}

func TestLegacySecurityFilesAreImportedWithoutChanges(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "security")
	identity, err := securews.NewIdentity(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(identity)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "identity.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	jwtKey, accessKey := security.RandomKey(), security.RandomKey()
	settingsPath := filepath.Join(root, "settings.yaml")
	settings := []byte("jwtKey: " + base64.RawURLEncoding.EncodeToString(jwtKey) + "\n")
	if err := os.WriteFile(settingsPath, settings, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "access-signing.key"), accessKey, 0600); err != nil {
		t.Fatal(err)
	}
	imported, err := loadLegacySecurity(root)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(imported.Identity.CA, identity.CA) || !bytes.Equal(imported.BrowserKey, jwtKey) || !bytes.Equal(imported.ExecutionKey, accessKey) {
		t.Fatal("legacy material changed on import")
	}
	if data, err := os.ReadFile(settingsPath); err != nil || !bytes.Equal(data, settings) {
		t.Fatal("legacy settings were rewritten", err)
	}
	if err := os.WriteFile(settingsPath, []byte("jwtKey: short\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadLegacySecurity(root); err == nil {
		t.Fatal("invalid legacy JWT key accepted")
	}
}
