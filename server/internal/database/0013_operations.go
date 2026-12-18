package database

import (
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Also used when upgrading directly from the first node draft (0011).
// ColumnTypes avoids SQLite matching workspace_id inside management_workspace_id.
func renameNodeNamespaces(db *gorm.DB) error {
	m := db.Migrator()
	for _, table := range []string{"nodes", "ingresses"} {
		cols, err := m.ColumnTypes(table)
		if err != nil {
			return err
		}
		for _, c := range cols {
			if c.Name() == "workspace_id" {
				if err := db.Exec("ALTER TABLE " + table + " RENAME COLUMN workspace_id TO namespace").Error; err != nil {
					return err
				}
			}
		}
	}
	n := &models.Node{}
	if m.HasIndex(n, "nodes_workspace_name") {
		if !m.HasIndex(n, "nodes_namespace_name") {
			if err := m.CreateIndex(n, "nodes_namespace_name"); err != nil {
				return err
			}
		}
		return m.DropIndex(n, "nodes_workspace_name")
	}
	return nil
}

func migrateOperations(db *gorm.DB) error {
	if err := renameNodeNamespaces(db); err != nil {
		return err
	}
	if db.Dialector.Name() == "mysql" {
		db = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
	}
	m := db.Migrator()
	model := &models.Operation{}
	if !m.HasTable(model) {
		if err := m.CreateTable(model); err != nil {
			return err
		}
	} else {
		// Never export an unrelated table in a shared database.
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			return err
		}
		cols, err := m.ColumnTypes(model)
		if err != nil {
			return err
		}
		names := map[string]bool{}
		for _, c := range cols {
			names[c.Name()] = true
		}
		for _, name := range stmt.Schema.DBNames {
			if !names[name] {
				return fmt.Errorf("incompatible operations table: missing %s", name)
			}
		}
		if len(names) != len(stmt.Schema.DBNames) {
			return fmt.Errorf("unexpected columns in operations table")
		}
	}
	if !m.HasTable("node_operations") {
		return nil
	}
	if !m.HasIndex("node_operations", "node_operation_request") || !m.HasColumn("node_operations", "runtime_revision") || !m.HasColumn("node_operations", "ingress_id") {
		return fmt.Errorf("unexpected legacy node_operations schema")
	}
	// MySQL commits DDL separately. Empty the source in the same transaction
	// as the copy so an interrupted DROP can be retried without duplicates.
	if err := db.Transaction(func(tx *gorm.DB) error {
		var rows []legacyOperation
		return tx.Table("node_operations").FindInBatches(&rows, 200, func(_ *gorm.DB, _ int) error {
			ids := make([]string, 0, len(rows))
			for _, row := range rows {
				op, err := row.convert(tx)
				if err != nil {
					return err
				}
				if err := tx.Create(&op).Error; err != nil {
					return err
				}
				ids = append(ids, row.ID)
			}
			return tx.Exec("DELETE FROM node_operations WHERE id IN ?", ids).Error
		}).Error
	}); err != nil {
		return err
	}
	return db.Exec("DROP TABLE node_operations").Error
}

// The draft stored both the caller and the resource's original conversation.
// Preserve the complete original record even when the Run has been deleted.
type legacyOperation struct {
	ID, WorkspaceID, NodeID, IngressID, Action, Status, LastError       string
	ActorType, UserID, AgentID, RunID, ActorNodeID, ActorConversationID string
	ConversationID, ParentConversationID                                string
	Generation, RuntimeRevision                                         int64
	ActivationRevision                                                  *int64
	Snapshot, CleanupTarget, History                                    *models.JSON
	IdempotencyKey, RequestHash, LeaseOwner                             string
	NextAttemptAt, LeaseUntil, FinishedAt                               *int64
	Attempts                                                            int
	CreatedAt, UpdatedAt                                                int64
}

func (r legacyOperation) convert(tx *gorm.DB) (models.Operation, error) {
	op := models.Operation{ID: r.ID, Namespace: r.WorkspaceID, ResourceType: "node", ResourceID: r.NodeID, Action: r.Action, Status: r.Status, Error: models.Text(r.LastError), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, FinishedAt: r.FinishedAt}
	if r.IngressID != "" {
		op.ResourceType, op.ResourceID = "ingress", r.IngressID
	}
	switch r.ActorType {
	case "user", "human":
		op.ActorType, op.ActorID = "user", r.UserID
	case "system":
		op.ActorType, op.ActorID = "system", r.UserID
	case "agent", "ai":
		op.ActorType, op.ActorID, op.RunID = "agent", r.AgentID, r.RunID
		id := r.ActorConversationID
		if id == "" && r.RunID != "" {
			if err := tx.Model(&models.Run{}).Where("workspace_id=? AND id=?", r.WorkspaceID, r.RunID).Select("conversation_id").Scan(&id).Error; err != nil {
				return op, err
			}
		}
		if id != "" {
			var c models.Conversation
			if err := tx.Where("workspace_id=? AND id=?", r.WorkspaceID, id).Limit(1).Find(&c).Error; err != nil {
				return op, err
			}
			switch {
			case c.Mode == "collaborative" || id == r.ParentConversationID:
				op.CoordinatorConversationID = id
			case c.ParentConversationID != nil:
				op.CoordinatorConversationID, op.ExecutorConversationID = *c.ParentConversationID, id
			case id == r.ConversationID && r.ParentConversationID != "":
				op.CoordinatorConversationID, op.ExecutorConversationID = r.ParentConversationID, id
			case c.Mode == "single":
				op.ExecutorConversationID = id
			}
		}
	default:
		op.ActorType = "unknown" // 0011 recorded no actor. Never attribute it to a user.
	}
	raw, err := json.Marshal(map[string]any{"legacyNodeOperation": r})
	if err != nil {
		return op, err
	}
	request := models.JSON(raw)
	op.Request = &request
	return op, nil
}
