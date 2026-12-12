package database

import (
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

// The original request ID remains both the public reply address and the
// decision key. The guards also allow a MySQL upgrade to resume after DDL.
func migrateDecisions(db *gorm.DB) error {
	m := db.Migrator()
	if m.HasTable("run_requests") {
		if err := m.RenameTable("run_requests", "decisions"); err != nil {
			return err
		}
	}
	d := &models.Decision{}
	for _, col := range []string{"RootID", "AgentID", "AnsweredAt"} {
		if !m.HasColumn(d, col) {
			if err := m.AddColumn(d, col); err != nil {
				return err
			}
		}
	}
	for _, name := range []string{"decisions_conversation", "decisions_run", "decisions_root_state"} {
		if !m.HasIndex(d, name) {
			if err := m.CreateIndex(d, name); err != nil {
				return err
			}
		}
	}
	if !m.HasColumn(&models.Inbox{}, "DecisionCount") {
		if err := m.AddColumn(&models.Inbox{}, "DecisionCount"); err != nil {
			return err
		}
	}
	// Every conversation member already has a root inbox entry. Backfill
	// only open requests. Historical requests have no reliable human identity.
	for _, sql := range []string{
		`UPDATE decisions SET root_id=COALESCE((SELECT parent_conversation_id FROM conversations c WHERE c.id=decisions.conversation_id),conversation_id),
 agent_id=COALESCE((SELECT agent_id FROM runs r WHERE r.id=decisions.run_id),''),
 answered_at=CASE WHEN state='replied' THEN updated_at ELSE NULL END WHERE root_id=''`,
		`UPDATE decisions SET state='expired' WHERE state='pending' AND NOT EXISTS (SELECT 1 FROM runs r WHERE r.id=decisions.run_id AND r.status IN ('waiting','running'))`,
		`UPDATE decisions SET state='submitting',answer=(SELECT rc.answer FROM run_controls rc
 WHERE rc.run_id=decisions.run_id AND rc.request_id=decisions.request_id AND rc.kind='answer' AND rc.state IN ('pending','unknown','delivered')
 ORDER BY rc.seq DESC LIMIT 1) WHERE state='pending' AND EXISTS (SELECT 1 FROM run_controls rc WHERE rc.run_id=decisions.run_id AND rc.request_id=decisions.request_id AND rc.kind='answer' AND rc.state IN ('pending','unknown','delivered'))`,
		`INSERT INTO inbox_notification (workspace_id,user_id,resource_type,resource_id,source_type,source_id,event_type,latest_seq,created_at,updated_at)
 SELECT i.workspace_id,i.user_id,i.resource_type,i.resource_id,'decision',d.request_id,'decision',1,d.created_at*1000,d.updated_at*1000
 FROM decisions d JOIN inbox i ON i.workspace_id=d.workspace_id AND i.resource_type='conversation' AND i.resource_id=d.root_id
 LEFT JOIN inbox_notification n ON n.workspace_id=i.workspace_id AND n.user_id=i.user_id
 AND n.resource_type=i.resource_type AND n.resource_id=i.resource_id
 AND n.source_type='decision' AND n.source_id=d.request_id AND n.event_type='decision'
 WHERE d.state IN ('pending','submitting') AND n.user_id IS NULL`,
		`UPDATE inbox SET decision_count=(SELECT COUNT(*) FROM inbox_notification n WHERE n.workspace_id=inbox.workspace_id AND n.user_id=inbox.user_id AND n.resource_type=inbox.resource_type AND n.resource_id=inbox.resource_id AND n.event_type='decision'),
 unread_count=(SELECT COUNT(*) FROM inbox_notification n WHERE n.workspace_id=inbox.workspace_id AND n.user_id=inbox.user_id AND n.resource_type=inbox.resource_type AND n.resource_id=inbox.resource_id)
 WHERE resource_type='conversation'`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			return err
		}
	}
	return nil
}
