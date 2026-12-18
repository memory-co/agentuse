package database

import (
	"encoding/json"
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestInlineNodeDetailsUpgrade(t *testing.T) {
	cfg := backendConfig(t)
	store, err := OpenConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	db := store.db
	m := db.Migrator()
	if err := m.DropIndex(&models.Device{}, "devices_node_workspace"); err != nil {
		t.Fatal(err)
	}
	if err := m.DropIndex(&models.Node{}, "nodes_external_identity"); err != nil {
		t.Fatal(err)
	}
	if err := m.DropIndex(&models.Node{}, "nodes_workspace_name"); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"ALTER TABLE node_operations DROP COLUMN actor_type",
		"ALTER TABLE node_operations DROP COLUMN history",
		"CREATE TABLE node_events (id bigint primary key, actor_conversation_id varchar(128))",
		"CREATE TABLE ingress_events (id bigint primary key, actor_conversation_id varchar(128))",
		"CREATE TABLE ingress_bindings (ingress_id varchar(128), activation_revision bigint)",
		"CREATE TABLE node_runtimes (node_id varchar(128), runtime_revision bigint)",
		"CREATE TABLE node_identities (node_id varchar(128), identity_hash varchar(64))",
		"CREATE TABLE node_ports (id varchar(128), node_id varchar(128), name varchar(63), container_port integer, protocol varchar(16))",
		"INSERT INTO node_ports VALUES ('p-web','host','web',80,'TCP')",
		"ALTER TABLE nodes DROP COLUMN cloud_profile_ref",
		"ALTER TABLE nodes ADD COLUMN provider_id varchar(128)",
		"CREATE INDEX idx_nodes_provider_id ON nodes(provider_id)",
		`CREATE TABLE node_providers (
        id varchar(128) primary key, workspace_id varchar(128),name varchar(253),provider varchar(32),
        account varchar(191),region varchar(128),credential_ref varchar(255), config text, owner varchar(128),
        last_sync_at bigint, created_at bigint,updated_at bigint)`,
		"CREATE UNIQUE INDEX node_provider_name ON node_providers(workspace_id,name)",
		"INSERT INTO node_providers (id,workspace_id,name,provider,credential_ref) VALUES ('p1','qa','demo','aliyun','ref')",
		"ALTER TABLE nodes DROP COLUMN workspace_id",
		"ALTER TABLE nodes DROP COLUMN name",
		"ALTER TABLE nodes DROP COLUMN owner",
		"ALTER TABLE nodes ADD COLUMN management_workspace_id varchar(128)",
		"CREATE INDEX idx_nodes_management_workspace_id ON nodes(management_workspace_id)",
		"CREATE TABLE node_workspaces (node_id varchar(128),workspace_id varchar(128),name varchar(253),owner varchar(128))",
		"CREATE UNIQUE INDEX node_workspace_target ON node_workspaces(workspace_id,node_id)",
		"INSERT INTO node_workspaces VALUES ('host','qa','worker','owner')",
		"ALTER TABLE devices DROP COLUMN node_id",
		"ALTER TABLE nodes DROP COLUMN components",
		"ALTER TABLE nodes DROP COLUMN containers",
		`CREATE TABLE node_containers (
            node_id varchar(128), runtime_revision bigint, name varchar(63), attempt int,
            role varchar(16), init_order int, image text, image_digest varchar(128), container_id varchar(255),
            state varchar(32), ready boolean, started boolean, exit_code int, reason text,
            log_file_use_id varchar(128), started_at bigint, finished_at bigint, observed_at bigint,
            PRIMARY KEY (node_id, runtime_revision, name, attempt)
        )`,
		`INSERT INTO node_containers(node_id,runtime_revision,name,attempt,role,state,exit_code,log_file_use_id) VALUES
            ('host',2,'app',2,'app','Running',NULL,'current'),
            ('host',2,'app',1,'app','Terminated',0,'previous')`,
		`CREATE TABLE node_components (
   id varchar(128) PRIMARY KEY, node_id varchar(128) NOT NULL,
   installation_id varchar(128) NOT NULL, kind varchar(16) NOT NULL, container_name varchar(63),
   installed boolean, running boolean, version varchar(128), source varchar(64), observed_at bigint
  )`,
		"CREATE UNIQUE INDEX node_installation ON node_components(node_id,installation_id)",
		"CREATE TABLE node_connections (device_id varchar(128) PRIMARY KEY, component_id varchar(128) NOT NULL, created_at bigint)",
		"CREATE INDEX idx_node_connections_component_id ON node_connections(component_id)",
		`INSERT INTO node_components VALUES
   ('a','host','first','client','app',true,false,'1','heartbeat',123),
   ('b','host','second','client','',true,true,'2','local',124),
   ('c','host','third','server','',NULL,NULL,'','',NULL)`,
		"INSERT INTO node_connections VALUES ('reg-one','a',42),('reg-two','a',43)",
		"DELETE FROM schema_migrations WHERE id = '0012_node_details'",
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := db.Omit("CloudProfileRef", "Components", "Containers", "Name", "Owner", "WorkspaceID").Create(&models.Node{ID: "host", Type: "vm", Provider: "aliyun", UpdatedAt: 10}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE nodes SET provider_id='p1'").Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"reg-one", "reg-two", "unbound"} {
		if err := db.Omit("NodeID").Create(&models.Device{ID: id, WorkspaceID: "qa", CredentialGeneration: 3}).Error; err != nil {
			t.Fatal(err)
		}
	}
	store.Close()

	store, err = OpenConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db = store.db
	m = db.Migrator()
	if m.HasTable("node_providers") || m.HasTable("node_workspaces") || m.HasColumn(&models.Node{}, "management_workspace_id") || !m.HasIndex(&models.Node{}, "nodes_workspace_name") || m.HasTable("node_containers") || m.HasTable("node_connections") || m.HasTable("node_components") || !m.HasIndex(&models.Device{}, "devices_node_workspace") {
		t.Fatal("legacy tables or missing device lookup index")
	}
	for _, table := range []string{"node_events", "ingress_events", "ingress_bindings", "node_runtimes", "node_identities", "node_ports"} {
		if m.HasTable(table) {
			t.Fatal("obsolete table", table)
		}
	}
	if !m.HasColumn(&models.NodeOperation{}, "actor_type") || !m.HasColumn(&models.NodeOperation{}, "history") {
		t.Fatal("missing audit columns")
	}
	var n models.Node
	if err := db.First(&n, "id = ?", "host").Error; err != nil || n.Components == nil || n.UpdatedAt != 10 || n.WorkspaceID != "qa" || n.Owner != "owner" || n.Name != "worker" {
		t.Fatal(n, err)
	}
	if len(n.Ports) != 1 || n.Ports[0].ID != "p-web" || n.Ports[0].ContainerPort != 80 {
		t.Fatal(n.Ports)
	}
	if n.CloudProfileRef == nil || *n.CloudProfileRef != "p1" {
		t.Fatal(n.CloudProfileRef)
	}
	var profiles models.Setting
	if err := db.First(&profiles, "setting_key=?", "node.cloudProfiles").Error; err != nil || !json.Valid(profiles.Value) {
		t.Fatal(profiles, err)
	}
	var got []componentSnapshot
	if err := json.Unmarshal([]byte(*n.Components), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].InstallationID != "first" || got[0].ContainerName != "app" || got[0].Running == nil || *got[0].Running || got[1].Running == nil || !*got[1].Running || got[2].Installed != nil || got[2].Running != nil {
		t.Fatal(*n.Components)
	}
	var attempts []containerSnapshot
	if n.Containers == nil {
		t.Fatal("missing container snapshots")
	}
	if err := json.Unmarshal([]byte(*n.Containers), &attempts); err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 2 || attempts[0].Attempt != 1 || attempts[0].ExitCode == nil || *attempts[0].ExitCode != 0 || attempts[1].ExitCode != nil || attempts[0].LogFileUseID == nil || *attempts[0].LogFileUseID != "previous" {
		t.Fatal(*n.Containers)
	}
	var devices []models.Device
	if err := db.Order("id").Find(&devices).Error; err != nil || len(devices) != 3 {
		t.Fatal(devices, err)
	}
	for _, d := range devices {
		if d.CredentialGeneration != 3 || (d.ID == "unbound" && d.NodeID != nil) || (d.ID != "unbound" && (d.NodeID == nil || *d.NodeID != "host")) {
			t.Fatal(d)
		}
	}
}
