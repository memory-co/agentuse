package database

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Build a minimal legacy fixture without shipping the retired v1 migrator.
func legacyFixture(t *testing.T, cfg Config) {
	t.Helper()
	s, err := openStaging(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	db := s.db
	hash := "test-hash"
	declared := models.JSON(`[{"id":"web","name":"http","protocol":"TCP","containerPort":8080}]`)

	for _, record := range []any{
		&models.Namespace{ID: "other", Name: "Other"},
		&models.View{Kind: "navigation", Owner: "u", Namespace: "other", ViewKey: "desktop", Config: `{"items":["agents","devices"]}`},
		&models.NamespaceMember{Namespace: "other", UserID: "u", Role: "admin"},
		&models.User{ID: "u", Name: "user", Email: "user@example.com", PasswordHash: &hash, TokenHash: "token"},
		&models.Item{ItemID: 12345678, Title: "legacy item", Namespace: "other", Owner: "u", Version: 1},
		&models.ItemVersion{ItemID: 12345678, Namespace: "other", Version: 1, Body: "body"},
		&models.View{Namespace: "other", Kind: "issue", ViewKey: "test", Owner: "u", Config: `{"layout":"list","filters":[]}`},
		&models.View{Namespace: "other", Kind: "navigation", ViewKey: "mobile", Owner: "u", Config: `{"items":["issues"]}`},
		&legacyClient{ID: "d", Status: "offline", SN: "host-d", Namespace: "other", UserID: "u", PublicKeyHash: &hash},
		&legacyDeviceCapability{DeviceID: "d", Namespace: "other", Capability: "node-docker"},
		&legacyDevicePort{ID: "preview", Namespace: "other", DeviceID: "d", Port: 8080, Name: "site", Enabled: true, TTLMinutes: 30},
		&legacyDevicePortEvent{Namespace: "other", DeviceID: "d", PortID: "preview", Port: 8080, Action: "open", ActorType: "ai", AgentID: "bot", ActorConversationID: "child", ParentConversationID: "parent", ConversationID: "child"},
		&legacyNode{Ports: &declared, ID: "imported-vm", Namespace: "other", Name: "host", Type: "vm", Provider: "aws"},
		&models.ConversationVoiceCall{ID: "voice", Namespace: "other", DeviceID: "d", Messages: "{}"},
		&models.Harness{ID: "h", Name: "team", Namespace: "other"},
		&models.ConversationRound{Namespace: "other", ConversationID: "c", Seq: 1, StartMessageSeq: 1},
		&models.Setting{Key: models.ServerSecuritySettingKey, Value: []byte{0, 1, 255, 0}},
		&models.MetricSeries{ID: 77, Namespace: "other", Name: "cpu", Labels: "{}", Fingerprint: "s"},
	} {
		if err := db.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	do := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	do("CREATE TABLE schema_migrations (id varchar(255) PRIMARY KEY)")
	for _, id := range legacyMigrations {
		do("INSERT INTO schema_migrations(id) VALUES (?)", id)
	}
	tables, err := transferTables(db)
	if err != nil {
		t.Fatal(err)
	}
	stmt := &gorm.Statement{DB: db}
	for _, table := range tables {
		var cols []string
		if table.source == "workspaces" {
			cols = []string{"id", "name", "'ticket' AS item_code", "'工单' AS item_name", "'list-checks' AS item_icon", `'[{"id":"devices","code":"hosts","name":"devices"}]' AS navigation`, "created_by", "created_at"}
		} else {
			for _, col := range table.columns {
				if table.source == "devices" && col == "id" {
					cols = append(cols, "2 AS credential_generation")
				}
				if table.source == "conversation_voice_calls" && col == "public_key_hash" {
					cols = append(cols, "2 AS generation")
					continue
				}
				if table.source == "nodes" && col == "status" {
					cols = append(cols, "7 AS runtime_revision", `'{"operationID":"in-flight"}' AS runtime`)
					continue
				}
				cols = append(cols, stmt.Quote(col)+" AS "+stmt.Quote(table.oldColumns[len(cols)]))
			}
		}
		do("CREATE TABLE " + stmt.Quote(table.source) + " AS SELECT " + strings.Join(cols, ",") + " FROM " + stmt.Quote(table.target))
	}
	for i := len(tables) - 1; i >= 0; i-- {
		do("DROP TABLE " + stmt.Quote(tables[i].target))
	}
	do("DROP TABLE v2_routers")
	do("DROP TABLE v2_store_locks")
	do("DROP TABLE v2_schema_migrations")
	do("CREATE INDEX users_name ON users(name)")
}

func corruptTransfer(t *testing.T, path string) string {
	t.Helper()
	input, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	target := path + ".bad"
	out, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(out)
	for _, file := range input.File {
		if file.Name != "server_exports.jsonl" {
			if err := z.Copy(file); err != nil {
				t.Fatal(err)
			}
			continue
		}
		w, err := z.Create(file.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, "\n"); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	return target
}

func TestOfflineV1Transfer(t *testing.T) {
	cfg := backendConfig(t)
	legacyFixture(t, cfg)
	ctx := context.Background()
	if db, err := OpenConfig(cfg); err == nil {
		db.Close()
		t.Fatal("v1 silently initialized as v2")
	} else if !strings.Contains(err.Error(), "export-v1") {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "transfer.zip")
	if err := ExportV1(ctx, cfg, path); err != nil {
		t.Fatal(err)
	}
	if err := ExportV1(ctx, cfg, path); !os.IsExist(err) {
		t.Fatal("overwrote archive", err)
	}
	if err := ImportV2(ctx, cfg, corruptTransfer(t, path)); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatal("bad archive", err)
	}
	if db, err := OpenConfig(cfg); err == nil {
		db.Close()
		t.Fatal("started after incomplete import")
	}
	if err := ImportV2(ctx, cfg, path); err != nil {
		t.Fatal(err)
	}
	if err := ImportV2(ctx, cfg, path); err == nil {
		t.Fatal("overwrote v2")
	}
	s, err := OpenConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	db := s.db
	for _, stage := range []string{"v2_import_clients", "v2_import_nodes", "v2_import_node_closure"} {
		if db.Migrator().HasTable(stage) {
			t.Fatalf("staging table left behind: %s", stage)
		}
	}
	var voice models.ConversationVoiceCall
	if err := db.Take(&voice, "id=?", "voice").Error; err != nil || voice.PublicKeyHash != "test-hash" {
		t.Fatal("voice key binding", voice, err)
	}
	var node models.Node
	if err := db.Take(&node, "id=?", "imported-vm").Error; err != nil || node.Status.RuntimeRevision != 7 || node.Status.OperationID != "in-flight" {
		t.Fatal("node status", node.Status, err)
	}
	var preview models.Ingress
	if err := db.Take(&preview, "id=?", "preview").Error; err != nil || preview.NodeID != "machine-host-d" || preview.TTLMinutes == nil || *preview.TTLMinutes != 30 || preview.DesiredState != "Open" || preview.PreviewID == nil || *preview.PreviewID != preview.ID {
		t.Fatal(preview, err)
	}
	var target models.NodePort
	if err := db.Take(&target, "id=?", "web").Error; err != nil || !target.Declared || target.NodeID != node.ID {
		t.Fatal(target, err)
	}
	var op models.Operation
	if err := db.Take(&op, "resource_type=?", "node_port").Error; err != nil || op.ResourceID != preview.PortID || op.ActorType != "agent" || op.ExecutorConversationID != "child" || op.CoordinatorConversationID != "parent" {
		t.Fatal(op, err)
	}
	var client models.Node
	if err := db.Take(&client, "client_id=?", "d").Error; err != nil || client.Capabilities != `["node-docker"]` {
		t.Fatal(client, err)
	}
	var nodeMenu models.Router
	if err := db.Take(&nodeMenu, "namespace=? AND module=?", "other", "node").Error; err != nil || nodeMenu.Name != "devices" || nodeMenu.Path == nil || *nodeMenu.Path != "hosts" {
		t.Fatal("namespace alias", nodeMenu, err)
	}
	var desktop models.View
	if err := db.Take(&desktop, "kind=? AND view_key=?", "navigation", "desktop").Error; err != nil || strings.ReplaceAll(string(desktop.Config), " ", "") != `{"items":["agents","node"]}` {
		t.Fatal("user navigation", desktop, err)
	}
	var count int
	if err := db.Raw(`SELECT count(*) FROM workspace_members old JOIN v2_namespace_members m ON m.namespace=old.workspace_id AND m.user_id=old.user_id
 JOIN v2_nodes n ON n.namespace=m.namespace AND n.type='machine' JOIN nodes legacy ON legacy.id=n.id AND legacy.type='vm'
 JOIN v2_harnesses h ON h.namespace=m.namespace JOIN v2_nodes d ON d.namespace=m.namespace
 JOIN v2_users u ON u.id=m.user_id JOIN v2_conversation_rounds r ON r.namespace=m.namespace
 WHERE m.namespace='other' AND d.client_public_key_hash='test-hash' AND u.password_hash='test-hash' AND u.token_hash='token' AND r.active_marker=1`).Row().Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	var route models.Router
	if err := db.Take(&route, "namespace=? AND module=?", "other", "item").Error; err != nil || route.Path == nil || *route.Path != "ticket" {
		t.Fatal("missing item route", route, err)
	}
	var imported models.Item
	if err := db.Take(&imported, "item_id=?", 12345678).Error; err != nil || imported.Category != "" || imported.Title != "legacy item" {
		t.Fatal(imported, err)
	}
	var view models.View
	if err := db.Take(&view, "kind=?", "item").Error; err != nil || view.ViewKey != "test" {
		t.Fatal(view, err)
	}
	var nav models.View
	if err := db.Take(&nav, "kind=? AND view_key=?", "navigation", "mobile").Error; err != nil || !strings.Contains(string(nav.Config), `"items"]`) {
		t.Fatal(nav, err)
	}
	var setting models.Setting
	if err := db.Take(&setting, "setting_key=?", models.ServerSecuritySettingKey).Error; err != nil || !bytes.Equal(setting.Value, []byte{0, 1, 255, 0}) {
		t.Fatal("server identity lost", err)
	}
	next := models.MetricSeries{Namespace: "other", Name: "memory", Fingerprint: "s2", Labels: "{}"}
	if err := db.Create(&next).Error; err != nil || next.ID <= 77 {
		t.Fatal("sequence", next.ID, err)
	}
}
