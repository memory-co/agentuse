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
	if err = db.db.Table("v2_schema_migrations").Count(&versions).Error; err != nil || versions != int64(len(migrations())) {
		t.Fatal(versions, err)
	}
}

func TestProviderInventoryMigration(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	row := models.Provider{ID: "test", Name: "test", Namespace: "default", Type: "aws", Account: "12345", AuthType: "ambient", Spec: "{}", Status: "{}"}
	if err := db.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.db.Migrator().DropColumn(&models.Provider{}, "Inventory"); err != nil {
		t.Fatal(err)
	}
	if err := db.db.Exec("DELETE FROM v2_schema_migrations WHERE id=?", "0004_provider_inventory").Error; err != nil {
		t.Fatal(err)
	}
	if err := migrate(db.db); err != nil {
		t.Fatal(err)
	}
	var got models.Provider
	if err := db.db.Select("account", "inventory").Where("id=?", row.ID).Take(&got).Error; err != nil || got.Inventory != nil || got.Account != row.Account {
		t.Fatal(err, got)
	}
}

func TestNodeRoutesPreserveCategoriesAndViews(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	path := "lab"
	route := models.Router{Namespace: "default", Module: "device", Category: "lab", Path: &path, Aliases: "[]", Name: "Lab"}
	view := models.View{Namespace: "default", Kind: "device", Category: "lab", ViewKey: "pending", Owner: "owner", Config: `{"filters":[[{"field":"status","value":"pending"}]]}`}
	if err := db.db.Create(&route).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.db.Create(&view).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.db.Exec("DELETE FROM v2_schema_migrations WHERE id=?", "0002_node_routes").Error; err != nil {
		t.Fatal(err)
	}
	if err := migrate(db.db); err != nil {
		t.Fatal(err)
	}
	var saved models.View
	if err := db.db.Take(&saved, "kind=? AND category=?", "node", "lab").Error; err != nil || saved.ViewKey != view.ViewKey || saved.Owner != view.Owner {
		t.Fatal(err, saved)
	}
	var category models.Router
	if err := db.db.Take(&category, "module=? AND category=?", "node", "lab").Error; err != nil || category.Path == nil || *category.Path != path {
		t.Fatal(err, category)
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
	steps := append(migrations(), &gormigrate.Migration{ID: "0002_test_column", Migrate: func(tx *gorm.DB) error {
		return tx.Exec("ALTER TABLE v2_users ADD COLUMN migration_test_value INTEGER NOT NULL DEFAULT 0").Error
	}})
	options := *gormigrate.DefaultOptions
	options.TableName = "v2_schema_migrations"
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
	if db.db.Migrator().HasColumn(&models.User{}, "namespace") {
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
	path := strings.Repeat("路径/", 500) + "v2_file.txt"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("x")))
	if err := db.db.Create(&models.File{Namespace: "default", SHA256: digest, SizeBytes: 1, StorageBackend: "local", StoragePath: models.Text("/tmp/blobs/" + digest)}).Error; err != nil {
		t.Fatal(err)
	}
	attachment := models.FileUse{ID: "long-path", Namespace: "default", ScopeKind: "conversation", ScopeID: "root", Path: models.Text(path), PathHash: fmt.Sprintf("%x", sha256.Sum256([]byte(path))), Version: 1, Filename: "v2_file.txt", ContentType: "text/plain", FileSHA256: &digest, CreatedBy: "Alice", CreatedAt: 1}
	if err = db.db.Create(&attachment).Error; err != nil {
		t.Fatal("long Unicode path was truncated or rejected", err)
	}
	attachment.ID = "duplicate-path"
	if err = db.db.Create(&attachment).Error; !errors.Is(err, gorm.ErrDuplicatedKey) {
		t.Fatal("duplicate canonical path accepted", err)
	}
	attachment.ID, attachment.Namespace = "cross-workspace", "another"
	if err = db.db.Create(&attachment).Error; err == nil {
		t.Fatal("file use can reference another workspace's blob")
	}
	if err = db.db.Create(&models.File{Namespace: "another", SHA256: digest, SizeBytes: 1, StorageBackend: "local", StoragePath: models.Text("/tmp/another/" + digest)}).Error; err != nil {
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
		json                            string
		pending, dispatched, createItem bool
		uncertain                       int
	}{
		{`{"coder":{"agent_version_id":"v","device_id":"d","harness":"h"}}`, true, false, false, 0},
		{`{"coder":{"agent_version_id":"v","device_id":"d","harness":"h","create_item":true,"dispatch":{},"error":{"error":"lost","uncertain":true}}}`, true, true, true, 1},
		{`{"coder":{"agent_version_id":"v","device_id":"d","harness":"h","create_item":false,"error":{"error":"rejected","uncertain":false}}}`, false, false, false, 0},
	} {
		if err = db.db.Model(&models.Message{}).Where("id=?", "m").Update("agent_targets", models.JSON(test.json)).Error; err != nil {
			t.Fatal(err)
		}
		var id, conversation, key, version, device, harness, model, content, dispatch, receipt string
		var createItem bool
		if err = db.db.Table(target.From).Select(target.Columns()).Row().Scan(&id, &conversation, &key, &version, &device, &harness, &model, &content, &dispatch, &receipt, &createItem); err != nil {
			t.Fatal(err)
		}
		if id != "m" || conversation != "conversation" || key != "coder" || version != "v" || device != "d" || harness != "h" || content != "body" || createItem != test.createItem {
			t.Fatal("routing projection changed", key, version, device, harness, createItem)
		}
		var pending, dispatched bool
		var uncertain int
		query := db.db.Table(target.From).Select("(" + target.Pending + ")," + target.Dispatched + "," + target.Uncertain)
		if err = query.Row().Scan(&pending, &dispatched, &uncertain); err != nil || pending != test.pending || dispatched != test.dispatched || uncertain != test.uncertain {
			t.Fatal(pending, dispatched, uncertain, err)
		}
	}
}

func TestRejectsPreviousBaselineWithoutChangingRows(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.db.Create(&models.User{ID: "old", Name: "old", Email: "old@example.test", TokenHash: "legacy-test", CreatedAt: 1}).Error; err != nil {
		t.Fatal(err)
	}
	// Reproduce a history containing only the previous baseline.
	if err := db.db.Exec("DELETE FROM v2_schema_migrations WHERE id<>?", InitialMigration).Error; err != nil {
		t.Fatal(err)
	}
	for _, previous := range []string{"0001_initial", "0001_v4_run_file_outputs", "0001_baseline"} {
		if err := db.db.Exec("UPDATE v2_schema_migrations SET id=?", previous).Error; err != nil {
			t.Fatal(err)
		}
		if err := migrate(db.db); !errors.Is(err, gormigrate.ErrUnknownPastMigration) || !strings.Contains(err.Error(), "requires an empty database") {
			t.Fatalf("unexpected result for %s: %v", previous, err)
		}
		var ids []string
		if err := db.db.Table("v2_schema_migrations").Pluck("id", &ids).Error; err != nil || len(ids) != 1 || ids[0] != previous {
			t.Fatal("migration history changed", ids, err)
		}
	}
	var count int64
	if err := db.db.Model(&models.User{}).Where("id=?", "old").Count(&count).Error; err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestRejectPreviewClientSchema(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.db.Exec("CREATE TABLE v2_devices (id VARCHAR(128) PRIMARY KEY)").Error; err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	if reopened, err := OpenConfig(config); err == nil {
		reopened.Close()
		t.Fatal("accepted incompatible preview v2 schema")
	} else if !strings.Contains(err.Error(), "unsupported preview v2 schema") {
		t.Fatal(err)
	}
}

func TestProviderMigrationDoesNotGrantLegacyProfile(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ref := "prod"
	n := models.Node{Namespace: "default", ID: "machine-1", Name: "old", Owner: "admin", Provider: "aws", ProviderID: &ref, Type: "machine"}
	if err := db.db.Create(&n).Error; err != nil {
		t.Fatal(err)
	}
	m := db.db.Migrator()
	if err := m.DropTable(&models.Provider{}); err != nil {
		t.Fatal(err)
	}
	if err := m.RenameColumn("v2_nodes", "provider_id", "cloud_profile_ref"); err != nil {
		t.Fatal(err)
	}
	if err := db.db.Exec("DELETE FROM v2_schema_migrations WHERE id=?", "0003_providers").Error; err != nil {
		t.Fatal(err)
	}
	if err := migrate(db.db); err != nil {
		t.Fatal(err)
	}
	var got models.Node
	if err := db.db.Take(&got, "id=?", n.ID).Error; err != nil || got.ProviderID != nil || !m.HasTable(&models.Provider{}) || !m.HasColumn("v2_nodes", "provider_id") {
		t.Fatal(err, got)
	}
}

func TestRemoveSQLViews(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	q := db.db
	views := map[string]string{
		"sqlite":   "SELECT name FROM sqlite_master WHERE type='view'",
		"postgres": "SELECT table_name FROM information_schema.views WHERE table_schema=current_schema()",
		"mysql":    "SELECT table_name FROM information_schema.views WHERE table_schema=DATABASE()",
	}[q.Dialector.Name()]
	var names []string
	if err := q.Raw(views).Scan(&names).Error; err != nil || len(names) != 0 {
		t.Fatalf("fresh schema views %v, error %v", names, err)
	}

	saved := models.View{Namespace: "default", Kind: "node", ViewKey: "active", Owner: "user", Config: "{}"}
	if err := q.Create(&saved).Error; err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE VIEW v2_client_inventory AS SELECT client_id FROM v2_nodes",
		"CREATE VIEW v2_port_previews AS SELECT id FROM v2_ingresses",
		"CREATE VIEW unrelated_view AS SELECT view_key FROM v2_views",
		"DELETE FROM v2_schema_migrations WHERE id='0005_remove_sql_views'",
	} {
		if err := q.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(q); err != nil {
		t.Fatal(err)
	}
	if err := q.Raw(views).Scan(&names).Error; err != nil || len(names) != 1 || names[0] != "unrelated_view" {
		t.Fatalf("upgraded schema views %v, error %v", names, err)
	}
	var key string
	if err := q.Table("unrelated_view").Select("view_key").Row().Scan(&key); err != nil || key != saved.ViewKey {
		t.Fatal(key, err)
	}
}
