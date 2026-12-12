package database

import (
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestMigrateResourcePermissions(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx := db.db
	gone := int64(1)
	for _, row := range []any{
		&models.Agent{ID: "public-agent", WorkspaceID: "team", UserID: "alice", Visibility: "workspace"},
		&models.Agent{ID: "hidden", WorkspaceID: "team", UserID: "alice", Visibility: "private"},
		&models.Agent{ID: "gone", WorkspaceID: "team", UserID: "alice", Visibility: "workspace", DeletedAt: &gone},
		&models.Device{ID: "shared-device", WorkspaceID: "team", UserID: "alice", Visibility: "workspace"},
		&models.Asset{ID: "shared-asset", WorkspaceID: "team", Owner: "alice", Visibility: "workspace"},
		&models.Asset{ID: "inherited", WorkspaceID: "team", Owner: "alice", Visibility: "workspace", ConversationID: "c"},
	} {
		if err := tx.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := migratePermissions(tx); err != nil {
			t.Fatal(err)
		}
	}
	var grants []models.ResourcePermission
	if err := tx.Where("workspace_id=?", "team").Find(&grants).Error; err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"agents": "public-agent", "devices": "shared-device", "assets": "shared-asset"}
	for _, g := range grants {
		if want[g.ResourceType] != g.ResourceID || g.SubjectType != "NamespaceMembers" || g.SubjectID != "team" || g.Role != "user" || g.CreatedBy != "alice" {
			t.Fatalf("unexpected grant %+v", g)
		}
		delete(want, g.ResourceType)
	}
	if len(want) > 0 {
		t.Fatal("missing grants", want)
	}
}
