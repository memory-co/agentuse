package database

import (
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestPageOriginMigration(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := models.Page{ID: "existing", WorkspaceID: "default", Name: "report", Title: "Report", Owner: "author", Visibility: "private", Version: 3, Published: 2}
	if err = db.db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	m := db.db.Migrator()
	if err = m.DropIndex(&models.Page{}, "ConversationID"); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"ConversationID", "RunID"} {
		if err = m.DropColumn(&models.Page{}, field); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.db.Exec("DELETE FROM schema_migrations WHERE id='0029_page_origin'").Error; err != nil {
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
	var got models.Page
	if err = upgraded.db.First(&got, "id=?", old.ID).Error; err != nil || got != old || !upgraded.db.Migrator().HasIndex(&models.Page{}, "ConversationID") {
		t.Fatal(got, err)
	}
}
