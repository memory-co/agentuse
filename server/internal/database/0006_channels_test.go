package database

import (
	"path/filepath"
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestChannelsUpgradeExistingMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Reproduce the old role constraints, an existing row and both types of indexes.
	for _, query := range []string{
		"DELETE FROM v2_schema_migrations WHERE id='0006_channels'",
		"DROP TABLE v2_channels",
		"DROP INDEX v2_conversations_chat",
		"ALTER TABLE v2_conversations DROP COLUMN channel_id",
		"DROP TABLE v2_messages",
		`CREATE TABLE v2_messages (id text PRIMARY KEY,namespace text,conversation_id text,seq integer,source text,author_role text,author_user_id text,author_agent_id text,author_agent_version_id text,author_conversation_id text,author_round_seq integer,content text,CONSTRAINT v2_messages_role CHECK (author_role IN ('user','agent','child_conversation')),CONSTRAINT v2_messages_author_identity CHECK (author_role IN ('user','agent') OR author_conversation_id IS NOT NULL))`,
		"CREATE UNIQUE INDEX v2_messages_conversation ON v2_messages (conversation_id,seq)",
		"CREATE INDEX v2_messages_namespace_conversation ON v2_messages (namespace,conversation_id,seq)",
		"INSERT INTO v2_messages(id,namespace,conversation_id,seq,source,author_role,content) VALUES('old','default','c',1,'text','user','preserve')",
	} {
		if err := store.Connection().Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	store.Close()
	store, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.Connection()
	for _, idx := range []string{"v2_messages_conversation", "v2_messages_namespace_conversation", "v2_messages_external"} {
		if !db.Migrator().HasIndex(&models.Message{}, idx) {
			t.Fatal(idx)
		}
	}
	var old models.Message
	if err := db.Take(&old, "id=?", "old").Error; err != nil || old.Content != "preserve" {
		t.Fatal(old, err)
	}
	if err := db.Exec("INSERT INTO v2_messages(id,namespace,conversation_id,seq,source,author_role,external_message_id,external_sender_id) VALUES('new','default','c',2,'channel','external','1','2')").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE v2_messages SET author_user_id='admin' WHERE id='new'").Error; err == nil {
		t.Fatal("external message impersonated user")
	}
}
