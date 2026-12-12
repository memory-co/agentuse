package database

import (
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestRunEventArchiveMigration(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := models.Run{WorkspaceID: "default", ID: "run", ConversationID: "c", Status: "completed", Output: "ok"}
	if err = db.db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	indexes := []string{"runs_event_source", "runs_archive_pending"}
	for _, name := range indexes {
		if err = db.db.Migrator().DropIndex(&old, name); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		"ALTER TABLE runs DROP COLUMN event_archive_id",
		"ALTER TABLE runs DROP COLUMN event_min_seq",
		"ALTER TABLE runs DROP COLUMN event_max_seq",
		"DELETE FROM schema_migrations WHERE id='0004_run_event_archive'",
	} {
		if err = db.db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	var got models.Run
	if err = upgraded.db.First(&got).Error; err != nil || got != old {
		t.Fatal(got, err)
	}
	for _, name := range indexes {
		if !upgraded.db.Migrator().HasIndex(&got, name) {
			t.Fatal(name)
		}
	}
}
