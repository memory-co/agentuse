package database

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestItemMigrationPreservesRelationsAndReservedNumbers(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	m := db.db.Migrator()
	if err := m.DropTable(&models.ItemRelation{}); err != nil {
		t.Fatal(err)
	}
	if err := m.DropIndex(&models.Issue{}, "issues_workspace_active"); err != nil {
		t.Fatal(err)
	}
	if err := m.DropColumn(&models.Issue{}, "deleted_at"); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"item_code", "item_name"} {
		if err := m.DropColumn(&models.Workspace{}, field); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		"ALTER TABLE issues ADD COLUMN parent_issue_id BIGINT",
		"CREATE INDEX issues_workspace_parent ON issues (workspace_id,parent_issue_id,issue_id)",
		"CREATE INDEX issues_parent_v4 ON issues (parent_issue_id)",
		"CREATE TABLE issue_numbers (issue_id BIGINT PRIMARY KEY, workspace_id VARCHAR(128))",
		"INSERT INTO issue_numbers VALUES (12345678,'default'), (12345679,'default'), (12345680,'default')",
		"INSERT INTO issues (issue_id,workspace_id,title,owner,status,version,created_at,updated_at,parent_issue_id) VALUES (12345678,'default','First','owner','open',1,1,1,NULL), (12345679,'default','Other','owner','open',1,1,1,12345678)",
		"DELETE FROM schema_migrations WHERE id='0004_v4_workspace_items'",
	} {
		if err := db.db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m = db.db.Migrator()
	if m.HasTable("issue_numbers") || m.HasColumn(&models.Issue{}, "parent_issue_id") {
		t.Fatal("legacy allocation or hierarchy schema still present")
	}
	var relation models.ItemRelation
	if err := db.db.Take(&relation).Error; err != nil || relation.WorkspaceID != "default" ||
		relation.ItemID != 12345678 || relation.RelatedItemID != 12345679 {
		t.Fatal(err, relation)
	}
	var removed models.Issue
	if err := db.db.Take(&removed, "issue_id=?", 12345680).Error; err != nil || removed.DeletedAt == nil {
		t.Fatal(err, removed)
	}
	var active models.Issue
	if err := db.db.Take(&active, "issue_id=?", 12345679).Error; err != nil || active.DeletedAt != nil || active.Title != "Other" {
		t.Fatal(err, active)
	}
	var workspace models.Workspace
	if err := db.db.Take(&workspace, "id=?", "default").Error; err != nil || workspace.ItemCode != "issue" || workspace.ItemName != "问题" {
		t.Fatal(err, workspace)
	}
}

func TestItemViewFilterMigration(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		before, after models.JSON
	}{
		{`{"layout":"list","execution":"waiting","conversation_member":"a","follower":"b"}`, `{"layout":"list","follower":"b"}`},
		{`{"layout":"board","filters":[[{"field":"conversation_member","value":"a"}],[{"field":"status","value":"open"},{"field":"execution","value":"waiting"}],[{"field":"follower","value":"b"}]]}`,
			`{"layout":"board","filters":[[{"field":"status","value":"open"}],[{"field":"follower","value":"b"}]]}`},
		{`{"layout":"list","filters":[[{"field":"execution","value":"waiting"}]]}`, `{"layout":"list"}`},
		{`{"layout":"list","filters":[[{"field":"created_by","value":"a"}]]}`, `{"layout":"list","filters":[[{"field":"created_by","value":"a"}]]}`},
	}
	for i, tc := range tests {
		row := models.View{WorkspaceID: "default", Kind: "issue", Owner: "a", ViewKey: string(rune('a' + i)), Name: "Example", Public: true, Config: tc.before}
		if err := db.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.db.Exec("DELETE FROM schema_migrations WHERE id='0018_v4_item_view_filters'").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var views []models.View
	if err := db.db.Order("view_key").Find(&views).Error; err != nil || len(views) != len(tests) {
		t.Fatal(err, views)
	}
	for i, view := range views {
		var got, want any
		if json.Unmarshal([]byte(view.Config), &got) != nil || json.Unmarshal([]byte(tests[i].after), &want) != nil ||
			!reflect.DeepEqual(got, want) || view.Name != "Example" || !view.Public {
			t.Fatalf("migrated view %d = %+v, want %s", i, view, tests[i].after)
		}
	}
}
