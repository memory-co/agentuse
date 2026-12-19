package nodequery

import (
	"testing"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/testdb"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func connection(t *testing.T) *gorm.DB {
	t.Helper()
	driver, dsn := testdb.Config(t)
	db, err := database.OpenConfig(database.Config{Driver: driver, DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db.Connection()
}

func TestClientInventoryAndRegistration(t *testing.T) {
	db := connection(t)
	id, key, sn := "active", "key", "host"
	other, otherKey := "other", "other-key"
	reset, target := "reset", "second"
	if err := db.Create(&[]models.Node{
		{Namespace: "a", ID: sn, Name: sn, Owner: "alice", ClientID: &id, ClientPublicKeyHash: &key, ClientStatus: "online"},
		{Namespace: "b", ID: sn, Name: sn, ClientID: &other, ClientPublicKeyHash: &otherKey},
		{Namespace: "a", ID: target, Name: target, ClientID: &reset},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]models.NodePending{
		{Namespace: "a", ClientID: reset, ClientPublicKeyHash: "new-key", TargetNodeID: &target, TargetLocked: true},
		{Namespace: "b", ClientID: "unbound", ClientPublicKeyHash: "unused"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	var rows []Client
	if err := Clients(db, "a").Order("id").Find(&rows).Error; err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	if rows[0].ID != id || rows[0].SN != sn || rows[0].UserID != "alice" {
		t.Fatal(rows[0])
	}
	if rows[1].ID != reset || rows[1].Status != "pending" || !rows[1].TargetLocked || rows[1].NodeID == nil || *rows[1].NodeID != target {
		t.Fatal(rows)
	}
	var enrolled []Client
	if err := RegisteredClient(db).Where("namespace=?", "a").Find(&enrolled).Error; err != nil || len(enrolled) != 1 || enrolled[0].ID != id || enrolled[0].Status != "online" {
		t.Fatal(enrolled, err)
	}
}

func TestPreviewRequiresMatchingProxyAndTarget(t *testing.T) {
	db := connection(t)
	if err := db.Create(&[]models.NodePort{
		{Namespace: "a", NodeID: "host", ID: "tcp", Protocol: "TCP", ContainerPort: 8080},
		{Namespace: "a", NodeID: "host", ID: "udp", Protocol: "UDP", ContainerPort: 8080},
	}).Error; err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ id, namespace, node, port, kind string }{
		{"valid", "a", "host", "tcp", "agentuse-proxy"},
		{"foreign", "b", "host", "tcp", "agentuse-proxy"},
		{"wrong-node", "a", "other", "tcp", "agentuse-proxy"},
		{"wrong-protocol", "a", "host", "udp", "agentuse-proxy"},
		{"other-kind", "a", "host", "tcp", "direct"},
		{"unbound", "a", "host", "tcp", "agentuse-proxy"},
	} {
		route := models.Ingress{ID: test.id, Name: test.id, Namespace: test.namespace, NodeID: test.node, PortID: test.port, Type: test.kind, DesiredState: "Open"}
		if test.id != "unbound" {
			route.PreviewID = &route.ID
		}
		if err := db.Create(&route).Error; err != nil {
			t.Fatal(err)
		}
	}
	var rows []models.PortPreview
	if err := Previews(db).Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].ID != "valid" || rows[0].TargetID != "tcp" || rows[0].Port != 8080 || !rows[0].Enabled {
		t.Fatal(rows, err)
	}
}
