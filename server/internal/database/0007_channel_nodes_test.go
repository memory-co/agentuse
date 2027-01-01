package database

import (
	"encoding/json"
	"path/filepath"
	"testing"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestChannelNodesUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"DELETE FROM v2_schema_migrations WHERE id='0007_channel_nodes'",
		"DROP INDEX v2_channels_node",
		"ALTER TABLE v2_channels DROP COLUMN node_id",
		"ALTER TABLE v2_channels ADD COLUMN enabled numeric NOT NULL DEFAULT false",
		`INSERT INTO v2_channels(id, namespace, name, platform, app_id, credentials, sync_rules, enabled, created_by, created_at, updated_at)
         VALUES ('a', 'default', 'support', 'feishu', 'app1', X'11', '[]', true, 'u', 1, 2),
                ('b', 'default', 'sales', 'feishu', 'app2', X'11', '[]', false, 'u', 1, 2)`,
	} {
		if err := store.Connection().Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	store.Close()
	store, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.Connection()
	if db.Migrator().HasColumn(&models.Channel{}, "enabled") {
		t.Fatal("old desired state retained")
	}
	for _, index := range []string{"v2_channels_node", "v2_channels_app", "v2_channels_name"} {
		if !db.Migrator().HasIndex(&models.Channel{}, index) {
			t.Fatal(index)
		}
	}
	var host models.Node
	if err := db.Take(&host, "namespace=? AND created_by=? AND type=?", "default", "system", "machine").Error; err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"a": "Running", "b": "Stopped"} {
		var c models.Channel
		if err := db.Take(&c, "id=?", id).Error; err != nil || c.NodeID == "" || string(c.Credentials) != "\x11" || c.UpdatedAt != 2 {
			t.Fatal("channel lost during migration", id, err)
		}
		var n models.Node
		if err := db.Take(&n, "id=?", c.NodeID).Error; err != nil || n.Status.Process == nil || n.Status.Process.ID != id || n.ParentNodeID == nil || *n.ParentNodeID != host.ID {
			t.Fatal("incorrect node", id, err)
		}
		var sp rt.Spec
		if err := json.Unmarshal([]byte(*n.Spec), &sp); err != nil || sp.DesiredState != want {
			t.Fatal(sp, err)
		}
		var link models.NodeClosure
		if err := db.Take(&link, "ancestor_id=? AND descendant_id=? AND depth=1", host.ID, n.ID).Error; err != nil {
			t.Fatal(err)
		}
	}
}
