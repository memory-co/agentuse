package conversation

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

const conversationFields = "conversations.*,linked.issue_id,linked.status AS issue_status"

// The linked item is unique per conversation. Child access follows the root.
func conversationQuery(ctx context.Context, db *gorm.DB) *gorm.DB {
	return db.WithContext(ctx).Model(&models.Conversation{}).Select(conversationFields).
		Joins("LEFT JOIN issues linked ON linked.conversation_id=conversations.id AND linked.workspace_id=conversations.workspace_id AND linked.deleted_at IS NULL")
}

func readableConversations(ctx context.Context, db *gorm.DB, u sdk.User, allowLinkedReader bool) *gorm.DB {
	q := conversationQuery(ctx, db).Where("conversations.workspace_id=?", workspace.ID(ctx))
	if u.IsAdmin() {
		return q
	}
	if allowLinkedReader {
		return q.Where(clause.And(clause.Or(
			gorm.Expr(database.ConversationMembership, u.ID),
			gorm.Expr(database.ConversationLinkedItem),
		)))
	}
	return q.Where(database.ConversationMembership, u.ID)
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
		Select(`messages.*,CASE WHEN author_role='agent' THEN (SELECT name FROM agent_versions WHERE id=messages.author_agent_version_id)
 WHEN author_role='child_conversation' THEN (SELECT title FROM conversations WHERE id=messages.author_conversation_id)
 ELSE (SELECT name FROM users WHERE id=messages.author_user_id) END AS author_name`)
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
	m := sdk.Message{WorkspaceID: row.WorkspaceID, ID: row.ID, ConversationID: row.ConversationID, Seq: row.Seq, AuthorRole: row.AuthorRole,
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
