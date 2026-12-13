package conversation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	deviceservice "github.com/memory-co/agentuse/server/internal/service/device"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

func roundQuery(ctx context.Context, db *gorm.DB, conversation string) *gorm.DB {
	return db.WithContext(ctx).Model(&models.ConversationRound{}).Where("conversation_id=?", conversation).Select("conversation_id,seq,start_message_seq,end_message_seq,created_at,finished_at")
}

func lookupRound(q *gorm.DB) (agentuse.ConversationRound, error) {
	var r agentuse.ConversationRound
	err := q.Take(&r).Error
	return r, database.RecordError(err)
}

// Start a local round only for input with Agent recipients. All inputs arriving
// before quiescence join this interval, irrespective of native run boundaries.
func (s *Service) startRound(ctx context.Context, tx *gorm.DB, conversation string, messageSeq int64) (*agentuse.ConversationRound, error) {
	r, err := lookupRound(roundQuery(ctx, tx, conversation).Where("finished_at IS NULL"))
	if err == nil {
		return &r, nil
	}
	if !errors.Is(err, database.ErrNotFound) {
		return nil, err
	}
	r = agentuse.ConversationRound{ConversationID: conversation, StartMessageSeq: messageSeq, CreatedAt: s.Now().Unix()}
	if err = tx.Model(&models.ConversationRound{}).Select("COALESCE(MAX(seq),0)+1").Where("conversation_id=?", conversation).Scan(&r.Seq).Error; err != nil {
		return nil, err
	}
	err = tx.Create(&models.ConversationRound{WorkspaceID: workspace.ID(ctx), ConversationID: conversation, Seq: r.Seq, StartMessageSeq: messageSeq, CreatedAt: r.CreatedAt}).Error
	return &r, err
}

func pendingQuestions(tx *gorm.DB, conversation string) *gorm.DB {
	return tx.Model(&models.Decision{}).Select("1").Where("conversation_id=? AND deferred=? AND state='pending'", conversation, true)
}

func (s *Service) finishRound(ctx context.Context, tx *gorm.DB, conversation string, now int64) error {
	latest := tx.Model(&models.Message{}).Where("conversation_id=?", conversation).Select("MAX(seq)")
	active := tx.Model(&models.Run{}).Where("conversation_id=? AND status IN ('running','waiting')", conversation).Select("1")
	pending := pendingMessageTargets(tx, conversation)
	result := tx.Model(&models.ConversationRound{}).Where("conversation_id=? AND finished_at IS NULL", conversation).
		Where("NOT EXISTS (?)", active).Where("NOT EXISTS (?)", pending).Where("NOT EXISTS (?)", pendingQuestions(tx, conversation)).
		Updates(map[string]any{"end_message_seq": gorm.Expr("(?)", latest), "finished_at": now})
	if result.Error != nil || result.RowsAffected == 0 {
		return result.Error
	}
	return s.recordChildCompletion(ctx, tx, conversation)
}

func (s *Service) rounds(ctx context.Context, q *gorm.DB, conversation string) ([]agentuse.ConversationRound, error) {
	var out []agentuse.ConversationRound
	err := roundQuery(ctx, q, conversation).Order("seq").Find(&out).Error
	if err != nil {
		return nil, err
	}
	for i := range out {
		if err = s.projectRoundDelivery(ctx, q, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// These predicates use r for the round and c for its conversation. Only routed
// inputs from the creating Agent count, including when that Agent also executes
// work and writes results in the child.
func parentInputs(db *gorm.DB) *gorm.DB {
	targets := database.MessageTargets(db, "m", "t")
	return db.Table(targets.From).Select("1").
		Where("m.conversation_id=r.conversation_id").
		Where("m.seq BETWEEN r.start_message_seq AND r.end_message_seq").
		Where("m.author_role='agent' AND m.author_agent_id=c.parent_agent_id")
}

func pendingParentRounds(db *gorm.DB) *gorm.DB {
	report := db.Table("messages m").Select("1").
		Where("m.conversation_id=c.parent_conversation_id").
		Where("m.author_conversation_id=c.id AND m.author_round_seq=r.seq")
	return db.Table("conversation_rounds r").Joins("JOIN conversations c ON c.id=r.conversation_id").
		Where("r.finished_at IS NOT NULL").
		Where("EXISTS (?)", parentInputs(db)).Where("NOT EXISTS (?)", report)
}

func (s *Service) projectRoundDelivery(ctx context.Context, q *gorm.DB, r *agentuse.ConversationRound) error {
	if r.FinishedAt == nil {
		return nil
	}
	var parent, agent, owner string
	var hasParentInput bool
	if err := q.WithContext(ctx).Table("conversation_rounds r").Joins("JOIN conversations c ON c.id=r.conversation_id").
		Select("COALESCE(c.parent_conversation_id,''),COALESCE(c.parent_agent_id,''),c.user_id,EXISTS (?)", parentInputs(q)).
		Where("r.conversation_id=? AND r.seq=?", r.ConversationID, r.Seq).Row().Scan(&parent, &agent, &owner, &hasParentInput); err != nil {
		return err
	}
	if parent == "" {
		return nil
	}
	err := q.WithContext(ctx).Model(&models.Message{}).Select("id").Where("conversation_id=? AND author_role='child_conversation'", parent).
		Where("author_conversation_id=? AND author_round_seq=?", r.ConversationID, r.Seq).Row().Scan(&r.ParentMessageID)
	if err == nil {
		r.ParentDelivery = "delivered"
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !hasParentInput {
		return nil
	}
	r.ParentDelivery = "pending"
	var agentOwner string

	err = q.WithContext(ctx).Model(&models.Agent{}).Select("user_id").Where("id=? AND workspace_id=? AND deleted_at IS NULL", agent, workspace.ID(ctx)).Row().Scan(&agentOwner)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		r.ParentDelivery = "failed"
		r.ParentDeliveryError = "The creating parent Agent was deleted"
	case err != nil:
		return err
	default:
		allowed, e := s.Permissions.Can(ctx, q, owner, permission.Resource{Kind: permission.Agent, ID: agent, Owner: agentOwner}, permission.Use)
		if e != nil {
			return e
		}
		if allowed {
			return nil
		}
		r.ParentDelivery = "failed"
		r.ParentDeliveryError = "The creating parent Agent is private"
	}
	return nil
}

// ReconcileRoundNotifications calls this for finished rounds with parent input.
// Parent unavailability does not roll back an already committed child result.
func (s *Service) notifyFinishedRound(ctx context.Context, childID string, seq int64) error {
	var parentID string
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		r, err := lookupRound(roundQuery(ctx, tx, childID).Where("seq=? AND finished_at IS NOT NULL", seq))
		if err != nil {
			return err
		}
		child, err := s.LookupConversation(ctx, tx, agentuse.User{Role: agentuse.RoleAdmin}, childID)
		if err != nil {
			return err
		}
		if child.ParentConversationID == "" {
			return ErrConversationScope
		}
		parent, err := s.LookupConversation(ctx, tx, agentuse.User{Role: agentuse.RoleAdmin}, child.ParentConversationID)
		if err != nil {
			return err
		}
		if parent.Mode != "collaborative" || parent.ParentConversationID != "" || parent.UserID != child.UserID {
			return ErrConversationScope
		}
		var found int64
		if err = tx.Model(&models.Message{}).Where("conversation_id=? AND author_conversation_id=? AND author_round_seq=?", parent.ID, childID, seq).Count(&found).Error; err != nil {
			return err
		}
		if found > 0 {
			return nil
		}
		messageSeq, err := nextMessageSeq(tx, parent.ID)
		if err != nil {
			return err
		}
		recipients := []string{child.ParentAgentID}
		if parent.IssueStatus == "closed" {
			recipients = []string{}
		}
		targets, _ := json.Marshal(recipients)
		id := uuid.NewString()
		now := s.Now().Unix()
		text := fmt.Sprintf("Child conversation %q finished round %d. Review the results, questions, and failures against the child's original objective. Mark the child resolved if the objective is met. Send any follow-up for that same objective, and create a new child for an independent objective.", child.Title, r.Seq)
		err = tx.Create(&models.Message{WorkspaceID: workspace.ID(ctx), ID: id, Seq: messageSeq, ConversationID: parent.ID,
			AuthorRole: agentuse.RoleChildConversationMsg, AuthorConversationID: &childID, AuthorRoundSeq: &seq, ToAgentIDs: models.JSON(targets), Content: models.Text(text), CreatedAt: now}).Error
		if err != nil {
			return err
		}
		if err = tx.Model(&models.ConversationRunDelegation{}).Where("workspace_id=? AND child_conversation_id=? AND child_round_seq=?", workspace.ID(ctx), childID, seq).
			Update("report_message_id", id).Error; err != nil {
			return err
		}
		if err := s.recordInboxMessage(ctx, tx, parent, agentuse.Message{WorkspaceID: parent.WorkspaceID, ConversationID: parent.ID, Seq: messageSeq, AuthorRole: agentuse.RoleChildConversationMsg}); err != nil {
			return err
		}
		// Carry the originating round's authorization ceiling through delayed
		// notifications. A background reconciler must not mint a fresh root budget.
		rows, e := tx.Model(&models.Message{}).Select("agent_targets").Where("conversation_id=? AND seq BETWEEN ? AND ?", childID, r.StartMessageSeq, *r.EndMessageSeq).Rows()
		if e != nil {
			return e
		}
		var limit int64
		for rows.Next() {
			var raw string
			if e = rows.Scan(&raw); e != nil {
				rows.Close()
				return e
			}
			var entries map[string]struct {
				AccessLimit int64 `json:"access_limit"`
				Claims      *struct {
					Limit int64 `json:"access_limit"`
				} `json:"access_claims"`
			}
			if e = json.Unmarshal([]byte(raw), &entries); e != nil {
				rows.Close()
				return e
			}
			for _, entry := range entries {
				ceiling := entry.AccessLimit
				if entry.Claims != nil && (ceiling == 0 || entry.Claims.Limit < ceiling) {
					ceiling = entry.Claims.Limit
				}
				if ceiling > 0 && (limit == 0 || ceiling < limit) {
					limit = ceiling
				}
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		if limit > 0 {
			ctx = access.WithLimit(ctx, limit)
		}
		if err = s.setMessageTargets(ctx, tx, parent, parent.UserID, id, recipients, false); err != nil {
			return err
		}
		if len(recipients) > 0 {
			if _, err = s.startRound(ctx, tx, parent.ID, messageSeq); err != nil {
				return err
			}
		}
		if err = s.ProjectStatus(ctx, tx, parent.ID, s.Now().Unix()); err != nil {
			return err
		}
		parentID = parent.ID
		return nil
	})
	if err == nil && parentID != "" {
		s.NotifyConversation(ctx, childID)
		s.NotifyConversation(ctx, parentID)
		s.Notifier.KickAll()
	}
	return err
}

// The unique author/round key is the delivery receipt for a delegated round.
func (s *Service) ReconcileRoundNotifications(ctx context.Context) error {
	var pending []models.ConversationRound
	err := pendingParentRounds(s.DB.WithContext(ctx)).Select("r.conversation_id,r.seq,r.workspace_id").
		Joins("JOIN agents a ON a.id=c.parent_agent_id AND a.workspace_id=c.workspace_id AND a.deleted_at IS NULL").
		Where(permission.Allowed(s.DB, permission.Agent, "a", "user_id", clause.Column{Table: "c", Name: "user_id"}, permission.Use)).
		Order("r.finished_at,r.conversation_id,r.seq").Find(&pending).Error
	if err != nil {
		return err
	}
	var failures []error
	blocked := map[string]bool{}
	for _, v := range pending {
		if blocked[v.ConversationID] {
			continue
		}
		if err = s.notifyFinishedRound(workspace.WithID(ctx, v.WorkspaceID), v.ConversationID, v.Seq); err != nil {
			// Preserve round order for this child while allowing other children
			// to notify their coordinators independently.
			blocked[v.ConversationID] = true
			if !errors.Is(err, deviceservice.ErrRuntimeUnavailable) && !errors.Is(err, database.ErrNotFound) {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}

func (s *Service) ParentAgentDeleted(ctx context.Context, agent string) {
	var ids []string
	err := s.DB.WithContext(ctx).Model(&models.Conversation{}).Where("parent_agent_id=?", agent).Pluck("id", &ids).Error
	if err != nil {
		s.Log.Printf("parent Agent notification: %v", err)
		return
	}
	for _, id := range ids {
		s.NotifyConversation(ctx, id)
	}
}
