package conversation

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

const conversationFields = "v2_conversations.*,v2_conversations.namespace AS workspace_id,linked.item_id,linked.status AS item_status"

// Workspace members can read every conversation. Participation is checked separately for writes.
func conversationQuery(ctx context.Context, db *gorm.DB) *gorm.DB {
	return db.WithContext(ctx).Model(&models.Conversation{}).Select(conversationFields).
		Where("v2_conversations.namespace=?", workspace.ID(ctx)).
		Joins("LEFT JOIN v2_items linked ON linked.conversation_id=v2_conversations.id AND linked.namespace=v2_conversations.namespace AND linked.deleted_at IS NULL")
}

func pendingMessageTargets(db *gorm.DB, conversation string) *gorm.DB {
	targets := database.MessageTargets(db, "m", "t")
	return db.Table(targets.From).Select("1").
		Where("m.conversation_id=?", conversation).Where(targets.Pending)
}

func nextMessageSeq(tx *gorm.DB, conversation string) (int64, error) {
	var seq int64
	err := tx.Model(&models.Message{}).Where("conversation_id=?", conversation).Select("COALESCE(MAX(seq),0)+1").Scan(&seq).Error
	return seq, err
}

type messageRow struct {
	models.Message
	AuthorName string
}

func messageQuery(ctx context.Context, db *gorm.DB, conversation string) *gorm.DB {
	return db.WithContext(ctx).Model(&models.Message{}).Where("conversation_id=?", conversation).
		Select(`v2_messages.*,CASE WHEN author_role='agent' THEN (SELECT name FROM v2_agent_versions WHERE id=v2_messages.author_agent_version_id)
 WHEN author_role='external' THEN v2_messages.external_sender_name
 WHEN author_role='child_conversation' THEN (SELECT title FROM v2_conversations WHERE id=v2_messages.author_conversation_id)
 ELSE (SELECT name FROM v2_users WHERE id=v2_messages.author_user_id) END AS author_name`)
}

func optionalID(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}

func valueOrZero[T any](p *T) T {
	if p != nil {
		return *p
	}
	var zero T
	return zero
}

func (row messageRow) view() (sdk.Message, error) {
	m := sdk.Message{
		ExternalMessageID: valueOrZero(row.ExternalMessageID), ExternalCreatedAt: valueOrZero(row.ExternalCreatedAt),
		ExternalSenderID: valueOrZero(row.ExternalSenderID), ExternalSenderName: string(valueOrZero(row.ExternalSenderName)),
		Source: row.Source, VoiceCallID: valueOrZero(row.VoiceCallID), VoiceItemID: valueOrZero(row.VoiceItemID), WorkspaceID: row.Namespace, ID: row.ID, ConversationID: row.ConversationID, Seq: row.Seq, AuthorRole: row.AuthorRole,
		AuthorName: row.AuthorName, AuthorAgentID: valueOrZero(row.AuthorAgentID), AuthorUserID: valueOrZero(row.AuthorUserID),
		AuthorAgentVersionID: valueOrZero(row.AuthorAgentVersionID), AuthorConversationID: valueOrZero(row.AuthorConversationID),
		AuthorRoundSeq: valueOrZero(row.AuthorRoundSeq), ReplyToMessageID: valueOrZero(row.ReplyToMessageID),
		Content: string(row.Content), CreatedAt: row.CreatedAt}
	if err := json.Unmarshal([]byte(row.ToAgentIDs), &m.ToAgentIDs); err != nil {
		return m, err
	}
	if err := json.Unmarshal([]byte(row.ToUserIDs), &m.ToUserIDs); err != nil {
		return m, err
	}
	if err := json.Unmarshal([]byte(row.Attachments), &m.Attachments); err != nil {
		return m, err
	}
	var metadata map[string]struct {
		Error *sdk.MessageError `json:"error"`
	}
	if err := json.Unmarshal([]byte(row.AgentTargets), &metadata); err != nil {
		return m, err
	}
	for agent, target := range metadata {
		if target.Error != nil {
			if m.AgentErrors == nil {
				m.AgentErrors = map[string]sdk.MessageError{}
			}
			m.AgentErrors[agent] = *target.Error
		}
	}
	return m, nil
}

func readMessages(q *gorm.DB) ([]sdk.Message, error) {
	var rows []messageRow
	if err := q.Order("seq").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]sdk.Message, len(rows))
	for i, row := range rows {
		m, err := row.view()
		if err != nil {
			return nil, err
		}
		out[i] = m
	}
	return out, nil
}
