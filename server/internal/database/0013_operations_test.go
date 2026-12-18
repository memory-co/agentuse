package database

import (
	"github.com/memory-co/agentuse/server/internal/database/models"
	"strings"
	"testing"
)

func TestOperationsUpgrade(t *testing.T) {
	cfg := backendConfig(t)
	store, err := OpenConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	db := store.db
	m := db.Migrator()
	if err := db.Create(&models.Node{ID: "host", Name: "worker", Namespace: "qa"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Ingress{ID: "preview", NodeID: "host", Namespace: "qa", Name: "demo"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := m.DropTable(&models.Operation{}); err != nil {
		t.Fatal(err)
	}
	if err := m.DropIndex(&models.Node{}, "nodes_namespace_name"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"ALTER TABLE nodes RENAME COLUMN namespace TO workspace_id",
		"CREATE UNIQUE INDEX nodes_workspace_name ON nodes(workspace_id,name)",
		"ALTER TABLE ingresses RENAME COLUMN namespace TO workspace_id",
		`CREATE TABLE node_operations(id varchar(128) primary key, workspace_id varchar(128),node_id varchar(128),ingress_id varchar(128),runtime_revision bigint, actor_type varchar(16),user_id varchar(128),agent_id varchar(128),actor_conversation_id varchar(128),conversation_id varchar(128),parent_conversation_id varchar(128),run_id varchar(128),action varchar(32),status varchar(32),idempotency_key varchar(191),history text)`,
		"CREATE UNIQUE INDEX node_operation_request ON node_operations(workspace_id,idempotency_key)",
		`INSERT INTO node_operations VALUES
 ('1','qa','host','preview',4,'ai','someone','agent','child','child','parent','r1','open','Succeeded','a','[1,2]'),
 ('2','qa','host','preview',4,'ai','someone','agent','parent','child','parent','r2','close','Succeeded','b',NULL),
 ('3','qa','host',NULL,4,'human','owner',NULL,NULL,'child','parent',NULL,'stop','Succeeded','c',NULL)`,
		"DELETE FROM schema_migrations WHERE id='0013_operations'",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(q, err)
		}
	}
	store.Close()
	store, err = OpenConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db = store.db
	if db.Migrator().HasTable("node_operations") {
		t.Fatal("legacy table still present")
	}
	for _, table := range []string{"nodes", "ingresses"} {
		var count int64
		if err := db.Table(table).Where("namespace=?", "qa").Count(&count).Error; err != nil || count != 1 {
			t.Fatal(table, count, err)
		}
	}
	var ops []models.Operation
	if err := db.Where("namespace=?", "qa").Order("id").Find(&ops).Error; err != nil || len(ops) != 3 {
		t.Fatal(ops, err)
	}
	if o := ops[0]; o.ActorType != "agent" || o.ActorID != "agent" || o.CoordinatorConversationID != "parent" || o.ExecutorConversationID != "child" || o.ResourceType != "ingress" || o.ResourceID != "preview" || o.Request == nil || !strings.Contains(string(*o.Request), "[1,2]") {
		t.Fatal(o)
	}
	if o := ops[1]; o.CoordinatorConversationID != "parent" || o.ExecutorConversationID != "" || o.RunID != "r2" {
		t.Fatal(o)
	}
	if o := ops[2]; o.ActorType != "user" || o.ActorID != "owner" || o.CoordinatorConversationID != "" || o.ExecutorConversationID != "" || o.ResourceType != "node" || o.ResourceID != "host" {
		t.Fatal(o)
	}
}
