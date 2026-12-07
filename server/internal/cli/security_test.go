package cli

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/server/internal/security"
)

func TestLegacySecurityFilesAreImportedWithoutChanges(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "security")
	identity, err := securews.LoadIdentity(directory, time.Now())
	if err != nil {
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
