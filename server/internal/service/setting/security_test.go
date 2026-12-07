package setting

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/testdb"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/security"
)

func TestServerSecurityConcurrentInitialization(t *testing.T) {
	driver, dsn := testdb.Config(t)
	if driver == "sqlite" {
		dsn = filepath.Join(t.TempDir(), "server.db")
	}
	config := database.Config{Driver: driver, DSN: dsn}
	open := func() *database.DB {
		t.Helper()
		db, err := database.OpenConfig(config)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	first, second := open(), open()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	now, key := time.Now(), security.RandomKey()
	type result struct {
		material security.Material
		err      error
	}
	results := make(chan result, 2)
	for _, db := range []*database.DB{first, second} {
		go func() {
			material, err := (Service{DB: db}).LoadSecurity(ctx, now, SecurityOptions{Key: key})
			results <- result{material, err}
		}()
	}
	a, b := <-results, <-results
	if a.err != nil || b.err != nil {
		t.Fatal(a.err, b.err)
	}
	assertSameIdentity(t, a.material, b.material)
	readEncryptedSetting(t, first)
	if _, err := (Service{DB: second}).LoadSecurity(ctx, now, SecurityOptions{Key: security.RandomKey(), RecoverMissing: true}); err == nil {
		t.Fatal("wrong key must fail even during explicit recovery")
	}
	if _, err := (Service{DB: second}).LoadSecurity(ctx, now, SecurityOptions{}); err == nil {
		t.Fatal("encrypted state must require the original encryption key")
	}
	invalid := t.TempDir()
	if err := os.WriteFile(filepath.Join(invalid, "settings.yaml"), []byte("not valid YAML for settings"), 0o600); err != nil {
		t.Fatal(err)
	}
	reloaded, err := (Service{DB: second}).LoadSecurity(ctx, now, SecurityOptions{Key: key, ImportDir: invalid})
	if err != nil {
		t.Fatal(err)
	}
	assertSameIdentity(t, a.material, reloaded)
}

func TestServerSecurityImportsExistingInstallation(t *testing.T) {
	driver, dsn := testdb.Config(t)
	db, err := database.OpenConfig(database.Config{Driver: driver, DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.Connection().Create(&models.User{ID: "existing", Name: "existing", Email: "existing@example.test", TokenHash: "existing"}).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now()
	if _, err = (Service{DB: db}).LoadSecurity(ctx, now, SecurityOptions{}); err == nil {
		t.Fatal("an existing database must not silently generate missing security material")
	}
	legacy, err := security.NewMaterial(now)
	if err != nil {
		t.Fatal(err)
	}
	originalLeaf := append([]byte(nil), legacy.Identity.Certificate...)
	key := security.RandomKey()
	root := writeLegacyMaterial(t, legacy)
	imported, err := (Service{DB: db}).LoadSecurity(ctx, now, SecurityOptions{Key: key, ImportDir: root})
	if err != nil {
		t.Fatal(err)
	}
	assertSameIdentity(t, legacy, imported)
	if !bytes.Equal(originalLeaf, imported.Identity.Certificate) {
		t.Fatal("valid transport certificate changed on import")
	}
	rotated, err := (Service{DB: db}).LoadSecurity(ctx, now.AddDate(1, 0, -7), SecurityOptions{Key: key})
	if err != nil {
		t.Fatal(err)
	}
	assertSameIdentity(t, legacy, rotated)
	if bytes.Equal(originalLeaf, rotated.Identity.Certificate) {
		t.Fatal("expiring transport certificate was not renewed")
	}
	entry := readEncryptedSetting(t, db)
	if err = db.Connection().Model(&entry).UpdateColumn("value", []byte("corrupted")).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = (Service{DB: db}).LoadSecurity(ctx, now, SecurityOptions{Key: key, RecoverMissing: true}); err == nil {
		t.Fatal("corrupted state was silently replaced")
	}
	plaintext, err := sealSecurity(legacy, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Connection().Model(&entry).UpdateColumn("value", plaintext).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = (Service{DB: db}).LoadSecurity(ctx, now, SecurityOptions{Key: key}); err == nil {
		t.Fatal("plaintext replacement bypassed the configured encryption key")
	}
}

func assertSameIdentity(t *testing.T, original, current security.Material) {
	t.Helper()
	if securews.ServerID(original.Identity.CA) != securews.ServerID(current.Identity.CA) ||
		!bytes.Equal(original.Identity.CAKey, current.Identity.CAKey) ||
		!bytes.Equal(original.ExecutionKey, current.ExecutionKey) || !bytes.Equal(original.BrowserKey, current.BrowserKey) {
		t.Fatal("server identity or signing keys changed")
	}
}

func readEncryptedSetting(t *testing.T, db *database.DB) models.Setting {
	t.Helper()
	var entry models.Setting
	if err := db.Connection().Take(&entry, "setting_key=?", models.ServerSecuritySettingKey).Error; err != nil {
		t.Fatal(err)
	}
	var record security.Record
	if err := json.Unmarshal(entry.Value, &record); err != nil || !record.Encrypted {
		t.Fatal("expected an encrypted Server identity", err)
	}
	return entry
}

func writeLegacyMaterial(t *testing.T, material security.Material) string {
	t.Helper()
	root := t.TempDir()
	directory := filepath.Join(root, "security")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(material.Identity)
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string][]byte{
		filepath.Join(directory, "identity.json"):      raw,
		filepath.Join(directory, "access-signing.key"): material.ExecutionKey,
		filepath.Join(root, "settings.yaml"):           []byte("jwtKey: " + base64.RawURLEncoding.EncodeToString(material.BrowserKey) + "\n"),
	} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
