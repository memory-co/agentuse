package database

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenRejectsOtherDatabaseSchemas(t *testing.T) {
	for _, revision := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 11} {
		for _, table := range []string{"sessions", "conversations"} {
			t.Run(fmt.Sprintf("%d/%s", revision, table), func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "unsupported.db")
				db, err := sql.Open("sqlite3", path)
				if err != nil {
					t.Fatal(err)
				}
				_, err = db.Exec(fmt.Sprintf("CREATE TABLE %s(id TEXT PRIMARY KEY); PRAGMA user_version=%d;", table, revision))
				db.Close()
				if err != nil {
					t.Fatal(err)
				}

				st, err := Open(path)
				if err == nil {
					st.Close()
					t.Fatal("unsupported database accepted")
				}
				if !strings.Contains(err.Error(), "unsupported database schema") || !strings.Contains(err.Error(), "preserve the existing data") {
					t.Fatal("missing database preservation instruction", err)
				}
			})
		}
	}
}

func TestConversationSchemaSeparatesConversationsAndNativeSessions(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var oldTables int
	var versions int64
	if err := st.db.Table("v2_schema_migrations").Where("id=?", InitialMigration).Count(&versions).Error; err != nil || versions != 1 {
		t.Fatal(versions, err)
	}
	if err := st.db.Raw("SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('sessions','works','work_run_tokens','run_notifications','message_agents','attachments')").Row().Scan(&oldTables); err != nil || oldTables != 0 {
		t.Fatal("old Server table exists", oldTables, err)
	}
	for _, table := range []string{"v2_messages", "v2_run_inputs", "v2_runs", "v2_run_events", "v2_decisions", "v2_run_controls"} {
		var ownership, native, legacy int
		wantOwnership := 1
		if table == "v2_run_inputs" {
			wantOwnership = 0
		}
		if err := st.db.Raw("SELECT count(*) FROM pragma_table_info(?) WHERE name='conversation_id'", table).Row().Scan(&ownership); err != nil || ownership != wantOwnership {
			t.Fatal("missing conversation ownership", table, err)
		}
		if err := st.db.Raw("SELECT count(*) FROM pragma_table_info(?) WHERE name='client_session_id'", table).Row().Scan(&legacy); err != nil || legacy != 0 {
			t.Fatal("old native session alias exists", table, err)
		}
		wantNative := 1
		if table == "v2_messages" || table == "v2_run_inputs" {
			wantNative = 0
		}
		if err := st.db.Raw("SELECT count(*) FROM pragma_table_info(?) WHERE name='session_id'", table).Row().Scan(&native); err != nil || native != wantNative {
			t.Fatal("incorrect Client session reference", table, err)
		}
	}
	var foreignKeys int
	if err := st.db.Raw(`SELECT count(*) FROM pragma_foreign_key_list('v2_file_use') WHERE "table"='v2_file' AND (("from"='namespace' AND "to"='namespace') OR ("from"='file_sha256' AND "to"='sha256'))`).Row().Scan(&foreignKeys); err != nil || foreignKeys != 2 {
		t.Fatal("missing file reference", foreignKeys, err)
	}

}
