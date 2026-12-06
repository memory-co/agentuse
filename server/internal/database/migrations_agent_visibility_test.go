package database

import (
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestAgentVisibilityMigrationKeepsExistingAgentsPrivate(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.db.Create(&models.Agent{ID: "existing", UserID: "owner", CurrentVersionID: "v1"}).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.db.Exec("ALTER TABLE agents DROP COLUMN visibility").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.db.Exec("DELETE FROM schema_migrations WHERE id='0006_v4_agent_visibility'").Error; err != nil {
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
	var agent models.Agent
	if err = upgraded.db.First(&agent, "id=?", "existing").Error; err != nil || agent.Visibility != "private" || agent.CurrentVersionID != "v1" {
		t.Fatal("existing Agent was not kept private", agent, err)
	}
}
