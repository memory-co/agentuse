package security

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/testdb"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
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
	now, key := time.Now(), RandomKey()
	type result struct {
		material Material
		err      error
	}
	results := make(chan result, 2)
	for _, db := range []*database.DB{first, second} {
		go func() {
			material, err := Load(ctx, db, now, Options{Key: key})
			results <- result{material, err}
		}()
	}
	a, b := <-results, <-results
	if a.err != nil || b.err != nil {
		t.Fatal(a.err, b.err)
	}
	assertSameIdentity(t, a.material, b.material)
	var records []models.ServerSecurity
	if err := first.Connection().Find(&records).Error; err != nil || len(records) != 1 || !records[0].Encrypted {
		t.Fatal("expected one encrypted Server identity", err)
	}
	if _, err := Load(ctx, second, now, Options{Key: RandomKey(), RecoverMissing: true}); err == nil {
		t.Fatal("wrong key must fail even during explicit recovery")
	}
	if _, err := Load(ctx, second, now, Options{}); err == nil {
		t.Fatal("encrypted state must require the original encryption key")
	}
	reloaded, err := Load(ctx, second, now, Options{Key: key, LoadLegacy: func() (Material, error) {
		return Material{}, errors.New("database should not read legacy files")
	}})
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
	if _, err = Load(ctx, db, now, Options{}); err == nil {
		t.Fatal("an existing database must not silently generate missing security material")
	}
	legacy, err := NewMaterial(now)
	if err != nil {
		t.Fatal(err)
	}
	originalLeaf := append([]byte(nil), legacy.Identity.Certificate...)
	key := RandomKey()
	imported, err := Load(ctx, db, now, Options{Key: key, LoadLegacy: func() (Material, error) { return legacy, nil }})
	if err != nil {
		t.Fatal(err)
	}
	assertSameIdentity(t, legacy, imported)
	if !bytes.Equal(originalLeaf, imported.Identity.Certificate) {
		t.Fatal("valid transport certificate changed on import")
	}
	rotated, err := Load(ctx, db, now.AddDate(1, 0, -7), Options{Key: key})
	if err != nil {
		t.Fatal(err)
	}
	assertSameIdentity(t, legacy, rotated)
	if bytes.Equal(originalLeaf, rotated.Identity.Certificate) {
		t.Fatal("expiring transport certificate was not renewed")
	}
	var record models.ServerSecurity
	if err = db.Connection().First(&record).Error; err != nil || !record.Encrypted {
		t.Fatal("import and renewal must keep the identity encrypted", err)
	}
	if err = db.Connection().Model(&record).UpdateColumn("payload", []byte("corrupted")).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = Load(ctx, db, now, Options{Key: key, RecoverMissing: true}); err == nil {
		t.Fatal("corrupted state was silently replaced")
	}
	plaintext, err := pack(legacy, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Connection().Model(&record).Updates(map[string]any{"encrypted": false, "payload": plaintext.Payload}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = Load(ctx, db, now, Options{Key: key}); err == nil {
		t.Fatal("plaintext replacement bypassed the configured encryption key")
	}
}

func assertSameIdentity(t *testing.T, original, current Material) {
	t.Helper()
	if securews.ServerID(original.Identity.CA) != securews.ServerID(current.Identity.CA) ||
		!bytes.Equal(original.Identity.CAKey, current.Identity.CAKey) ||
		!bytes.Equal(original.ExecutionKey, current.ExecutionKey) || !bytes.Equal(original.BrowserKey, current.BrowserKey) {
		t.Fatal("server identity or signing keys changed")
	}
}
