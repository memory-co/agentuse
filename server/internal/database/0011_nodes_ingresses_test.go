package database

import (
	"slices"
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestNodeUpgradePreservesDeviceRegistration(t *testing.T) {
	cfg := backendConfig(t)
	store, err := OpenConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	db := store.db
	device := models.Device{ID: "registration", Name: "local", UserID: "owner", CredentialGeneration: 7}
	cert := models.DeviceCertificate{Serial: "live", DeviceID: device.ID, Generation: 7, KeyHash: "fingerprint"}
	for _, m := range []any{&device, &cert} {
		if err := db.Create(m).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Simulate an existing installation and a partially applied DDL migration.
	if err := db.Migrator().DropTable(nodeModels()[1:]...); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("DELETE FROM schema_migrations WHERE id = ?", "0011_nodes_ingresses").Error; err != nil {
		t.Fatal(err)
	}
	store.Close()
	store, err = OpenConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db = store.db
	for _, table := range []string{"nodes", "node_closure", "ingresses", "node_operations"} {
		var count int64
		if err := db.Table(table).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("%s: %d rows, %v", table, count, err)
		}
	}
	for _, name := range []string{"node_events", "node_ports", "node_identities", "node_runtimes", "ingress_bindings", "ingress_events", "node_providers", "node_workspaces", "node_containers", "node_components", "node_connections", "resource_owner_references", "node_certificates", "node_harnesses"} {
		if db.Migrator().HasTable(name) {
			t.Errorf("unexpected duplicate table %s", name)
		}
	}
	var preserved models.DeviceCertificate
	if err := db.First(&preserved, "serial = ?", cert.Serial).Error; err != nil || preserved != cert {
		t.Fatal(preserved, err)
	}
	var enrollment models.Device
	if err := db.First(&enrollment, "id = ?", device.ID).Error; err != nil || enrollment.CredentialGeneration != 7 {
		t.Fatal(enrollment, err)
	}
}

func TestNodeClosureAndWorkspaceScope(t *testing.T) {
	store, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.db
	for _, idx := range []string{"node_closure_down", "node_closure_up"} {
		if !db.Migrator().HasIndex(&models.NodeClosure{}, idx) {
			t.Fatal("missing index", idx)
		}
	}
	root, child := "vm", "group"
	host := models.Node{ID: root, WorkspaceID: "dev", Name: "host", Type: "vm", Provider: "aliyun"}
	if err := db.Create(&host).Error; err != nil || host.DeletionPolicy != "restrict" || host.Management != "observed" {
		t.Fatal(host, err)
	}
	for _, n := range []models.Node{
		{ID: "second", WorkspaceID: "ops", Name: "app", Type: "vm", Provider: "aws"},
		{ID: child, WorkspaceID: "dev", Name: "app", Type: "container", Provider: "docker", ParentNodeID: &root, Management: "managed", DeletionPolicy: "cascade"},
		{ID: "test", WorkspaceID: "dev", Name: "test", Type: "container", Provider: "podman", ParentNodeID: &child},
	} {
		if err := db.Create(&n).Error; err != nil {
			t.Fatal(err)
		}
	}
	paths := []models.NodeClosure{
		{AncestorID: root, DescendantID: root}, {AncestorID: child, DescendantID: child}, {AncestorID: "test", DescendantID: "test"},
		{AncestorID: root, DescendantID: child, Depth: 1}, {AncestorID: root, DescendantID: "test", Depth: 2}, {AncestorID: child, DescendantID: "test", Depth: 1},
	}
	if err := db.Create(&paths).Error; err != nil {
		t.Fatal(err)
	}
	var ids []string
	if err := db.Table("node_closure AS c").Joins("JOIN nodes AS n ON n.id=c.descendant_id").
		Where("c.ancestor_id=? AND c.depth>0 AND n.workspace_id=?", root, "dev").
		Order("c.depth").Pluck("c.descendant_id", &ids).Error; err != nil || !slices.Equal(ids, []string{child, "test"}) {
		t.Fatal(ids, err)
	}
	ids = nil
	if err := db.Model(&models.NodeClosure{}).Where("descendant_id=? AND depth>0", "test").Order("depth DESC").Pluck("ancestor_id", &ids).Error; err != nil || !slices.Equal(ids, []string{root, child}) {
		t.Fatal(ids, err)
	}
	for _, invalid := range []any{
		&models.NodeClosure{AncestorID: root, DescendantID: child, Depth: 2},
		&models.NodeClosure{AncestorID: child, DescendantID: root, Depth: 0},
		&models.NodeClosure{AncestorID: "bad", DescendantID: "bad", Depth: 1},
		&models.Node{ID: "invalid", ParentNodeID: &root, DeletionPolicy: "cascade"},
		&models.Node{ID: "duplicate", WorkspaceID: "dev", Name: "app", Type: "vm", Provider: "aws"},
	} {
		if db.Create(invalid).Error == nil {
			t.Fatalf("invalid row accepted: %+v", invalid)
		}
	}
}

func TestNodeGroupPortsAndIngressLifetime(t *testing.T) {
	store, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.db
	web := models.NodePort{ID: "web", Name: "web", ContainerName: "nginx", Protocol: "TCP", ContainerPort: 80}
	for _, id := range []string{"one", "two"} {
		n := models.Node{ID: id, Name: id, WorkspaceID: "dev", Ports: models.NodePorts{web}}
		if err := db.Create(&n).Error; err != nil {
			t.Fatal(err)
		}
	}
	var got models.Node
	if err := db.First(&got, "id=?", "one").Error; err != nil || !slices.Equal(got.Ports, models.NodePorts{web}) {
		t.Fatal(got, err)
	}
	for _, p := range []models.NodePort{
		{ID: "x", Name: "other", ContainerName: "sidecar", ContainerPort: 80},
		{ID: "x", Name: "web", ContainerPort: 81},
		{ID: "x", Name: "invalid", ContainerPort: 65536},
		{ID: "web", Name: "duplicate", ContainerPort: 82},
	} {
		if db.Model(&got).Update("ports", models.NodePorts{web, p}).Error == nil {
			t.Fatalf("invalid port accepted: %+v", p)
		}
	}
	permanent := 0
	for _, r := range []models.Ingress{
		{ID: "proxy", Name: "preview", Type: "agentuse-proxy"},
		{ID: "public", Name: "public", Type: "node-public", TTLMinutes: &permanent},
	} {
		r.WorkspaceID, r.NodeID, r.PortID = "dev", "one", "web"
		if err := db.Create(&r).Error; err != nil {
			t.Fatal(err)
		}
	}
	var ttl []int
	if err := db.Model(&models.Ingress{}).Order("ttl_minutes").Pluck("ttl_minutes", &ttl).Error; err != nil || !slices.Equal(ttl, []int{0, 60}) {
		t.Fatal(ttl, err)
	}
}

func TestNodeOperationRetainsActorAcrossRetries(t *testing.T) {
	store, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.db
	route := "preview"
	actor := models.OperationActor{ActorType: "ai", ActorConversationID: "child", ConversationID: "child", ParentConversationID: "parent", RunID: "run-1"}
	open := models.NodeOperation{ID: "op1", WorkspaceID: "dev", NodeID: "web", IngressID: &route, Action: "open", OperationActor: actor, IdempotencyKey: "open-1", RequestHash: "req1", Status: "Succeeded", CreatedAt: 1}
	if err := db.Create(&open).Error; err != nil {
		t.Fatal(err)
	}
	actor.ActorConversationID, actor.RunID = "parent", "run-2"
	closeOp := models.NodeOperation{ID: "op2", WorkspaceID: "dev", NodeID: "web", IngressID: &route, Action: "close", OperationActor: actor, IdempotencyKey: "close-1", RequestHash: "req2", Status: "Pending", CreatedAt: 2}
	if err := db.Create(&closeOp).Error; err != nil {
		t.Fatal(err)
	}
	replay := closeOp
	replay.ID = "op3"
	if err := db.Create(&replay).Error; err == nil {
		t.Fatal("duplicate idempotency key accepted")
	}
	history := models.JSON(`[{"status":"Pending"},{"status":"Retrying"},{"status":"Succeeded"}]`)
	if err := db.Model(&closeOp).Updates(map[string]any{"status": "Succeeded", "attempts": 2, "history": history}).Error; err != nil {
		t.Fatal(err)
	}
	var ops []models.NodeOperation
	if err := db.Where("workspace_id=? AND ingress_id=?", "dev", route).Order("created_at").Find(&ops).Error; err != nil {
		t.Fatal(err)
	}
	if len(ops) != 2 || ops[0].OperationActor != open.OperationActor || ops[1].OperationActor != actor || ops[1].History == nil || ops[1].Attempts != 2 {
		t.Fatalf("lost operation history: %+v", ops)
	}
}
