package database

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestNodeClosureAndNamespaceScope(t *testing.T) {
	store, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.db
	for _, idx := range []string{"v2_tree_down", "v2_tree_up"} {
		if !db.Migrator().HasIndex(&models.NodeClosure{}, idx) {
			t.Fatal("missing index", idx)
		}
	}
	root, child := "machine", "group"
	host := models.Node{ID: root, Namespace: "dev", Name: "host", Type: "machine", Provider: "aliyun"}
	if err := db.Create(&host).Error; err != nil || host.Controllable || host.Schedulable {
		t.Fatal(host, err)
	}
	for _, n := range []models.Node{
		{ID: "second", Namespace: "ops", Name: "app", Type: "machine", Provider: "aws"},
		{ID: child, Namespace: "dev", Name: "app", Type: "container", Provider: "docker", ParentNodeID: &root, Controllable: true},
		{ID: "test", Namespace: "dev", Name: "test", Type: "container", Provider: "podman", ParentNodeID: &child},
	} {
		if err := db.Create(&n).Error; err != nil {
			t.Fatal(err)
		}
	}
	paths := []models.NodeClosure{
		{Namespace: "dev", AncestorID: root, DescendantID: root}, {Namespace: "dev", AncestorID: child, DescendantID: child}, {Namespace: "dev", AncestorID: "test", DescendantID: "test"},
		{Namespace: "dev", AncestorID: root, DescendantID: child, Depth: 1}, {Namespace: "dev", AncestorID: root, DescendantID: "test", Depth: 2}, {Namespace: "dev", AncestorID: child, DescendantID: "test", Depth: 1},
	}
	if err := db.Create(&paths).Error; err != nil {
		t.Fatal(err)
	}
	var ids []string
	if err := db.Table("v2_node_closure AS c").Joins("JOIN v2_nodes AS n ON n.namespace=c.namespace AND n.id=c.descendant_id").
		Where("c.ancestor_id=? AND c.depth>0 AND n.namespace=?", root, "dev").
		Order("c.depth").Pluck("c.descendant_id", &ids).Error; err != nil || !slices.Equal(ids, []string{child, "test"}) {
		t.Fatal(ids, err)
	}
	ids = nil
	if err := db.Model(&models.NodeClosure{}).Where("descendant_id=? AND depth>0", "test").Order("depth DESC").Pluck("ancestor_id", &ids).Error; err != nil || !slices.Equal(ids, []string{root, child}) {
		t.Fatal(ids, err)
	}
	for _, invalid := range []any{
		&models.NodeClosure{Namespace: "dev", AncestorID: root, DescendantID: child, Depth: 2},
		&models.NodeClosure{Namespace: "dev", AncestorID: child, DescendantID: root, Depth: 0},
		&models.NodeClosure{Namespace: "dev", AncestorID: "bad", DescendantID: "bad", Depth: 1},
		&models.Node{ParentNodeID: &root, ID: "machine", Namespace: "dev"},
		&models.Node{ID: "duplicate", Namespace: "dev", Name: "app", Type: "machine", Provider: "aws"},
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
		n := models.Node{ID: id, Name: id, Namespace: "dev", Type: "container", Status: models.NodeStatus{Ports: models.NodePorts{web}}}
		if err := db.Create(&n).Error; err != nil {
			t.Fatal(err)
		}
	}
	var got models.Node
	if err := db.First(&got, "id=?", "one").Error; err != nil || !slices.Equal(got.Status.Ports, models.NodePorts{web}) {
		t.Fatal(got, err)
	}
	for _, p := range []models.NodePort{
		{ID: "x", Name: "other", ContainerName: "sidecar", ContainerPort: 80},
		{ID: "x", Name: "web", ContainerPort: 81},
		{ID: "x", Name: "invalid", ContainerPort: 65536},
		{ID: "web", Name: "duplicate", ContainerPort: 82},
	} {
		if db.Model(&got).Update("status", models.NodeStatus{Ports: models.NodePorts{web, p}}).Error == nil {
			t.Fatalf("invalid port accepted: %+v", p)
		}
	}
	permanent := 0
	for _, r := range []models.Ingress{
		{ID: "proxy", Name: "preview", Type: "agentuse-proxy"},
		{ID: "public", Name: "public", Type: "node-public", TTLMinutes: &permanent},
	} {
		r.Namespace, r.NodeID, r.PortID = "dev", "one", "web"
		if err := db.Create(&r).Error; err != nil {
			t.Fatal(err)
		}
	}
	var ttl []int
	if err := db.Model(&models.Ingress{}).Order("ttl_minutes").Pluck("ttl_minutes", &ttl).Error; err != nil || !slices.Equal(ttl, []int{0, 60}) {
		t.Fatal(ttl, err)
	}
}

func TestNodeTypeMigration(t *testing.T) {
	store, err := openStaging(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.db
	if err := db.Exec("DELETE FROM v2_schema_migrations WHERE id=?", "0002_node_types").Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ old, provider string }{{"physical", "manual"}, {"vm", "aws"}, {"service", "gcp"}} {
		n := legacyNode{ID: tc.old, Namespace: "dev", Name: "old-" + tc.old, Type: tc.old, Provider: tc.provider}
		if tc.old != "vm" {
			spec := models.JSON(`{"type":"` + tc.old + `","extra":"preserved"}`)
			n.Spec = &spec
		}
		if tc.old != "physical" {
			key := models.JSON(`["` + tc.provider + `","account","region","` + tc.old + `","resource"]`)
			hash := identity.HashSecret(string(key))
			n.ExternalIdentity, n.IdentityHash = &key, &hash
		}
		if err := db.Create(&n).Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := migrateNodeTypes(db); err != nil {
			t.Fatal(err)
		}
		for old, kind := range map[string]string{"vm": "machine", "physical": "machine", "service": "container"} {
			var n legacyNode
			if err := db.Take(&n, "id=?", old).Error; err != nil || n.Type != kind || n.Name != "old-"+old {
				t.Fatal(n, err)
			}
			if old != "vm" {
				var spec map[string]string
				if n.Spec == nil || json.Unmarshal([]byte(*n.Spec), &spec) != nil || spec["type"] != kind || spec["extra"] != "preserved" {
					t.Fatal(spec)
				}
			}
			if old != "physical" {
				var parts []string
				want := []string{n.Provider, "account", "region", kind, "resource"}
				raw, _ := json.Marshal(want)
				if n.ExternalIdentity == nil || json.Unmarshal([]byte(*n.ExternalIdentity), &parts) != nil || !slices.Equal(parts, want) || n.IdentityHash == nil || *n.IdentityHash != identity.HashSecret(string(raw)) {
					t.Fatal(n, parts)
				}
			}
		}
	}
}

func openStaging(cfg Config) (*DB, error) {
	s, err := connect(cfg, false)
	if err != nil {
		return nil, err
	}
	if err = createSchema(s.db, legacyModels()); err == nil {
		err = s.db.Exec("CREATE TABLE v2_schema_migrations (id varchar(255) PRIMARY KEY)").Error
	}
	if err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}
