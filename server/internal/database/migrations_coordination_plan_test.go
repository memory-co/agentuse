package database

import (
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestCoordinationPlanMigration(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := models.ConversationAgentBinding{WorkspaceID: "default", ConversationID: "c", AgentID: "a", AgentVersionID: "v", DeviceID: "d", Harness: "codex"}
	if err = db.db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.db.Migrator().DropColumn(&old, "CoordinationPlan"); err != nil {
		t.Fatal(err)
	}
	if err = db.db.Exec("DELETE FROM schema_migrations WHERE id='0002_coordination_plan'").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	var got models.ConversationAgentBinding
	if err = upgraded.db.First(&got).Error; err != nil || got != old || !upgraded.db.Migrator().HasColumn(&got, "CoordinationPlan") {
		t.Fatal(got, err)
	}
}
