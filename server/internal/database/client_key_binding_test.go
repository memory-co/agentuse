package database

import (
	"encoding/json"
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestRetireLegacyDispatches(t *testing.T) {
	store, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.db
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(db.Create(&models.Message{ID: "queued", AuthorRole: "user", AgentTargets: `{"legacy":{"dispatch":{},"access_claims":{"credential_generation":2}},"new":{"device_id":"client"}}`}).Error)
	check(retireLegacyDispatches(db))
	var msg models.Message
	check(db.Take(&msg, "id=?", "queued").Error)
	var targets map[string]map[string]json.RawMessage
	check(json.Unmarshal([]byte(msg.AgentTargets), &targets))
	if targets["legacy"]["error"] == nil || targets["legacy"]["access_claims"] != nil || targets["new"]["error"] != nil || targets["new"]["device_id"] == nil {
		t.Fatal("wrong retry handling", msg.AgentTargets)
	}
}
