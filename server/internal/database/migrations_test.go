package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/internal/testdb"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func backendConfig(t *testing.T) Config {
	t.Helper()
	driver, dsn := testdb.Config(t)
	if driver == "sqlite" {
		dsn = filepath.Join(t.TempDir(), "metadata.db")
	}
	return Config{Driver: driver, DSN: dsn}
}

func TestConcurrentOpenMigratesOnceAndReopenPreservesData(t *testing.T) {
	config := backendConfig(t)
	const count = 4
	var group sync.WaitGroup
	results := make(chan *DB, count)
	errors := make(chan error, count)
	for range count {
		group.Add(1)
		go func() { defer group.Done(); db, err := OpenConfig(config); results <- db; errors <- err }()
	}
	group.Wait()
	close(results)
	close(errors)
	for err := range errors {
		if err != nil {
			t.Error(err)
		}
	}
	for db := range results {
		if db != nil {
			db.Close()
		}
	}
	if t.Failed() {
		return
	}
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.db.Create(&models.User{ID: "persisted", Name: "persisted", Email: "persisted@example.test", TokenHash: identity.HashSecret("token"), CreatedAt: 1}).Error; err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var records, versions int64
	if err = db.db.Model(&models.User{}).Count(&records).Error; err != nil || records != 1 {
		t.Fatal(records, err)
	}
	if err = db.db.Table("schema_migrations").Count(&versions).Error; err != nil || versions != int64(len(migrations())) {
		t.Fatal(versions, err)
	}
}

func TestBrowserJWTMigrationPreservesUsersAndRemovesSessions(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	account := models.User{ID: "account", Name: "account", Email: "account@example.test", TokenHash: identity.HashSecret("token"), CreatedAt: 1}
	if err := db.db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"ALTER TABLE users DROP COLUMN auth_version",
		"CREATE TABLE browser_sessions (token_hash VARCHAR(64) PRIMARY KEY)",
		"DELETE FROM schema_migrations WHERE id = '0002_v4_browser_jwt'",
	} {
		if err := db.db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var saved models.User
	if err := db.db.Take(&saved, "id=?", account.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Email != account.Email || saved.TokenHash != account.TokenHash || saved.AuthVersion != 1 {
		t.Fatal("the migration should retain the account and initialize its JWT version")
	}
	if db.db.Migrator().HasTable("browser_sessions") {
		t.Fatal("the legacy browser sessions table was not removed")
	}
}

func TestVersionedMigrationPreservesDataAndRejectsUnknownVersions(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.db.Create(&models.User{ID: "u", Name: "original", Email: "u@example.test", TokenHash: identity.HashSecret("token"), CreatedAt: 1}).Error; err != nil {
		t.Fatal(err)
	}
	steps := append(migrations(), &gormigrate.Migration{ID: "0003_test_column", Migrate: func(tx *gorm.DB) error {
		return tx.Exec("ALTER TABLE users ADD COLUMN migration_test_value INTEGER NOT NULL DEFAULT 0").Error
	}})
	options := *gormigrate.DefaultOptions
	options.TableName = "schema_migrations"
	options.ValidateUnknownMigrations = true
	for range 2 {
		if err = gormigrate.New(db.db, &options, steps).Migrate(); err != nil {
			t.Fatal(err)
		}
	}
	var name string
	if err = db.db.Model(&models.User{}).Select("name").Where("id=?", "u").Row().Scan(&name); err != nil || name != "original" {
		t.Fatal(name, err)
	}
	db.Close()
	if reopened, err := OpenConfig(config); err == nil {
		reopened.Close()
		t.Fatal("older binary accepted an unknown migration")
	} else if !errors.Is(err, gormigrate.ErrUnknownPastMigration) {
		t.Fatal(err)
	}
}

func TestUserTableRequiresAnEmail(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	user := models.User{ID: "member", Name: "Member", Role: "user", TokenHash: identity.HashSecret("token"), CreatedAt: 1}
	if err := db.db.Create(&user).Error; err == nil {
		t.Fatal("empty email was accepted")
	}
	user.Email = "member@example.test"
	if err := db.db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if db.db.Migrator().HasColumn(&models.User{}, "workspace_id") {
		t.Fatal("workspace membership must remain outside the user table")
	}
}

func TestBackendConstraintsPreserveNullsCaseAndRoundUniqueness(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, name := range []string{"Alice", "alice"} {
		if err = db.db.Create(&models.User{ID: name, Name: name, Email: name + "@example.test", TokenHash: identity.HashSecret(name), CreatedAt: 1}).Error; err != nil {
			t.Fatal("case-sensitive identities changed", err)
		}
	}
	for _, id := range []string{"first", "second"} {
		if err = db.db.Create(&models.Message{ID: id, Seq: int64(len(id)), ConversationID: "root", AuthorRole: "user", Content: "note", CreatedAt: 1}).Error; err != nil {
			t.Fatal("NULL child authors collided", err)
		}
	}
	round := models.ConversationRound{ConversationID: "root", Seq: 1, StartMessageSeq: 1, CreatedAt: 1}
	if err = db.db.Create(&round).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.db.Create(&models.ConversationRound{ConversationID: "root", Seq: 2, StartMessageSeq: 2, CreatedAt: 1}).Error; !errors.Is(err, gorm.ErrDuplicatedKey) {
		t.Fatal("multiple active rounds accepted", err)
	}
	if err = db.db.Model(&models.ConversationRound{}).Where("conversation_id=? AND seq=?", "root", 1).Updates(map[string]any{"end_message_seq": 1, "finished_at": 2}).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.db.Create(&models.ConversationRound{ConversationID: "root", Seq: 2, StartMessageSeq: 2, CreatedAt: 2}).Error; err != nil {
		t.Fatal("closed round blocked next round", err)
	}
	path := strings.Repeat("路径/", 500) + "file.txt"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("x")))
	if err := db.db.Create(&models.File{WorkspaceID: "default", SHA256: digest, SizeBytes: 1, StorageBackend: "local", StoragePath: models.Text("/tmp/blobs/" + digest)}).Error; err != nil {
		t.Fatal(err)
	}
	attachment := models.FileUse{ID: "long-path", WorkspaceID: "default", ScopeKind: "conversation", ScopeID: "root", Path: models.Text(path), PathHash: fmt.Sprintf("%x", sha256.Sum256([]byte(path))), Version: 1, Filename: "file.txt", ContentType: "text/plain", FileSHA256: &digest, CreatedBy: "Alice", CreatedAt: 1}
	if err = db.db.Create(&attachment).Error; err != nil {
		t.Fatal("long Unicode path was truncated or rejected", err)
	}
	attachment.ID = "duplicate-path"
	if err = db.db.Create(&attachment).Error; !errors.Is(err, gorm.ErrDuplicatedKey) {
		t.Fatal("duplicate canonical path accepted", err)
	}
	attachment.ID, attachment.WorkspaceID = "cross-workspace", "another"
	if err = db.db.Create(&attachment).Error; err == nil {
		t.Fatal("file use can reference another workspace's blob")
	}
	if err = db.db.Create(&models.File{WorkspaceID: "another", SHA256: digest, SizeBytes: 1, StorageBackend: "local", StoragePath: models.Text("/tmp/another/" + digest)}).Error; err != nil {
		t.Fatal("cannot store the same digest in a separate workspace", err)
	}
	if err = db.db.Create(&attachment).Error; err != nil {
		t.Fatal("local workspace reference failed", err)
	}

}

func TestProjectionErrorsRemainErrors(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var value int
	if err = db.db.WithContext(ctx).Model(&models.User{}).Select("COUNT(*)").Scan(&value).Error; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestInvalidDatabaseConfigurationDoesNotEchoCredentials(t *testing.T) {
	for _, config := range []Config{
		{Driver: "mysql", DSN: "private-test-password"},
		{Driver: "postgres", DSN: "postgres://user:private-test-password@bad%host/database"},
	} {
		if db, err := OpenConfig(config); err == nil {
			db.Close()
			t.Fatal("invalid DSN accepted")
		} else if strings.Contains(err.Error(), "private-test-password") {
			t.Fatal("database error exposed credentials")
		}
	}
	if db, err := OpenConfig(Config{Driver: "unsupported"}); err == nil {
		db.Close()
		t.Fatal("unknown driver accepted")
	}
}

func TestUnversionedDatabaseIsRejectedWithoutChangingItsData(t *testing.T) {
	config := backendConfig(t)
	driver := map[string]string{"sqlite": "sqlite3", "mysql": "mysql", "postgres": "pgx"}[config.Driver]
	legacy, err := sql.Open(driver, config.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	table := "preserved_data"
	if config.Driver != "sqlite" {
		table = "sqlite_preserved_data"
	}
	if _, err = legacy.Exec("CREATE TABLE " + table + " (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	if _, err = legacy.Exec("INSERT INTO " + table + "(id) VALUES(1)"); err != nil {
		t.Fatal(err)
	}
	if db, err := OpenConfig(config); err == nil {
		db.Close()
		t.Fatal("unversioned data accepted")
	} else if !strings.Contains(err.Error(), "unsupported database schema") {
		t.Fatal(err)
	}
	var count int
	if err = legacy.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 1 {
		t.Fatal("legacy data changed", count, err)
	}
}

func TestRoutingJSONProjectionHandlesAliasesAndReceiptFlags(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	message := models.Message{ID: "m", ConversationID: "conversation", Seq: 1, AuthorRole: "user", Content: "body", CreatedAt: 1}
	if err = db.db.Create(&message).Error; err != nil {
		t.Fatal(err)
	}
	target := MessageTargets(db.db, "source", "route")
	for _, test := range []struct {
		json                string
		pending, dispatched bool
		uncertain           int
	}{
		{`{"coder":{"agent_version_id":"v","device_id":"d","harness":"h"}}`, true, false, 0},
		{`{"coder":{"agent_version_id":"v","device_id":"d","harness":"h","dispatch":{},"error":{"error":"lost","uncertain":true}}}`, true, true, 1},
		{`{"coder":{"agent_version_id":"v","device_id":"d","harness":"h","error":{"error":"rejected","uncertain":false}}}`, false, false, 0},
	} {
		if err = db.db.Model(&models.Message{}).Where("id=?", "m").Update("agent_targets", models.JSON(test.json)).Error; err != nil {
			t.Fatal(err)
		}
		var id, conversation, key, version, device, harness, model, content, dispatch, receipt string
		if err = db.db.Table(target.From).Select(target.Columns()).Row().Scan(&id, &conversation, &key, &version, &device, &harness, &model, &content, &dispatch, &receipt); err != nil {
			t.Fatal(err)
		}
		if id != "m" || conversation != "conversation" || key != "coder" || version != "v" || device != "d" || harness != "h" || content != "body" {
			t.Fatal("routing projection changed", key, version, device, harness)
		}
		var pending, dispatched bool
		var uncertain int
		query := db.db.Table(target.From).Select("(" + target.Pending + ")," + target.Dispatched + "," + target.Uncertain)
		if err = query.Row().Scan(&pending, &dispatched, &uncertain); err != nil || pending != test.pending || dispatched != test.dispatched || uncertain != test.uncertain {
			t.Fatal(pending, dispatched, uncertain, err)
		}
	}
}

func TestV4RejectsPreviousDatabaseWithoutChangingRows(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.db.Create(&models.User{ID: "old", Name: "old", Email: "old@example.test", TokenHash: "legacy-test", CreatedAt: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.db.Exec("UPDATE schema_migrations SET id=? WHERE id=?", "0003_email_login", InitialMigration).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrate(db.db); !errors.Is(err, gormigrate.ErrUnknownPastMigration) || !strings.Contains(err.Error(), "requires an empty database") {
		t.Fatal(err)
	}
	var count int64
	if err := db.db.Model(&models.User{}).Where("id=?", "old").Count(&count).Error; err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestCustomHarnessMigrationKeepsWorkspaceReleases(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := db.db.Migrator()
	for _, index := range []string{"harness_name", "harness_workspace"} {
		if err := m.DropIndex(&models.Harness{}, index); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.db.Exec("CREATE UNIQUE INDEX harness_scope_name ON harnesses (scope_id, name)").Error; err != nil {
		t.Fatal(err)
	}
	type pick struct {
		WorkspaceID string `gorm:"size:128;primaryKey"`
		Name        string `gorm:"size:63;primaryKey"`
		VersionID   string `gorm:"size:36;not null"`
	}
	legacy := db.db.Table("workspace_harnesses")
	if err := legacy.AutoMigrate(&pick{}); err != nil {
		t.Fatal(err)
	}
	records := []models.Harness{
		{ID: "server-codex", WorkspaceID: "_platform-harnesses", Name: "codex", SelectedVersionID: "old-codex"},
		{ID: "workspace-abc", WorkspaceID: "default", Name: "abc", SelectedVersionID: "abc-v1"},
	}
	releases := []models.HarnessVersion{
		{ID: "old-codex", HarnessID: "server-codex", Version: "0.4.4"},
		{ID: "abc-v1", HarnessID: "workspace-abc", Version: "1.0"},
		{ID: "abc-v2", HarnessID: "workspace-abc", Version: "2.0"},
	}
	if err := db.db.Create(&records).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.db.Create(&releases).Error; err != nil {
		t.Fatal(err)
	}
	if err := legacy.Create(&pick{WorkspaceID: "default", Name: "abc", VersionID: "abc-v2"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateCustomHarnessNames(db.db); err != nil {
		t.Fatal(err)
	}
	var got []models.Harness
	if err := db.db.Find(&got).Error; err != nil || len(got) != 1 || got[0].SelectedVersionID != "abc-v2" {
		t.Fatalf("migrated harnesses = %+v, %v", got, err)
	}
	if err := db.db.Order("id").Find(&releases).Error; err != nil || len(releases) != 2 || releases[0].ID != "abc-v1" || releases[1].ID != "abc-v2" {
		t.Fatalf("migrated releases = %+v, %v", releases, err)
	}
	if db.db.Migrator().HasTable("workspace_harnesses") {
		t.Fatal("former selection table still exists")
	}
	duplicate := models.Harness{ID: "other-abc", WorkspaceID: "other", Name: "abc"}
	if err := db.db.Create(&duplicate).Error; err == nil {
		t.Fatal("database accepted a duplicate name in another workspace")
	}
}
