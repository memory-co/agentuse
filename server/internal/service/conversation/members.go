package conversation

import (
	"context"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

func conversationRoot(conversation sdk.Conversation) string {
	if conversation.ParentConversationID != "" {
		return conversation.ParentConversationID
	}
	return conversation.ID
}

// CanManage preserves administrative access and the existing execution owner.
func CanManage(user sdk.User, conversation sdk.Conversation) bool {
	return user.IsAdmin() || user.ID == conversation.UserID
}

const activeMembers = `FROM conversation_member cm
	JOIN workspace_members wm ON wm.workspace_id=cm.workspace_id AND wm.user_id=cm.user_id`

func conversationMemberIDs(ctx context.Context, q *gorm.DB, conversation sdk.Conversation) ([]string, error) {
	var ids []string
	err := q.WithContext(ctx).Raw(`SELECT cm.user_id `+activeMembers+`
		WHERE cm.workspace_id=? AND cm.conversation_id=?`, conversation.WorkspaceID, conversationRoot(conversation)).Scan(&ids).Error
	return ids, err
}

func (s *Service) ConversationMembers(ctx context.Context, user sdk.User, id string) ([]sdk.ConversationMember, error) {
	members := []sdk.ConversationMember{}
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		conversation, err := s.LookupConversation(ctx, tx, user, id)
		if err != nil {
			return err
		}
		return tx.Raw(`SELECT cm.user_id,u.name,cm.role,cm.joined_at `+activeMembers+`
			JOIN users u ON u.id=cm.user_id WHERE cm.workspace_id=? AND cm.conversation_id=?
			ORDER BY CASE WHEN cm.role='owner' THEN 0 ELSE 1 END,u.name,cm.user_id`, conversation.WorkspaceID, conversationRoot(conversation)).Scan(&members).Error
	})
	return members, err
}

func (s *Service) MemberCandidates(ctx context.Context, user sdk.User, id string) ([]sdk.ConversationPerson, error) {
	candidates := []sdk.ConversationPerson{}
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		conversation, err := s.LookupConversation(ctx, tx, user, id)
		if err != nil {
			return err
		}
		if user.ID != conversation.UserID || conversation.ParentConversationID != "" {
			return ErrConversationOwner
		}
		return tx.Raw(`SELECT u.id AS user_id,u.name FROM users u JOIN workspace_members wm ON wm.user_id=u.id
			WHERE wm.workspace_id=? AND NOT EXISTS (SELECT 1 FROM conversation_member cm
			WHERE cm.workspace_id=wm.workspace_id AND cm.conversation_id=? AND cm.user_id=u.id)
			ORDER BY u.name,u.id`, conversation.WorkspaceID, id).Scan(&candidates).Error
	})
	return candidates, err
}

func (s *Service) SetMember(ctx context.Context, user sdk.User, id, memberID string, add bool) error {
	var conversation sdk.Conversation
	var changed bool
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		var err error
		conversation, err = s.LookupConversation(ctx, tx, user, id)
		if err != nil {
			return err
		}
		if user.ID != conversation.UserID || conversation.ParentConversationID != "" || memberID == conversation.UserID {
			return ErrConversationOwner
		}
		where := "workspace_id=? AND conversation_id=? AND user_id=?"
		args := []any{workspace.ID(ctx), id, memberID}
		if !add {
			result := tx.Where(where, args...).Delete(&models.ConversationMember{})
			if result.Error != nil {
				return result.Error
			}
			changed = result.RowsAffected > 0
			return tx.Where(where, args...).Delete(&models.Inbox{}).Error
		}
		var count int64
		if err := tx.Model(&models.WorkspaceMember{}).Where("workspace_id=? AND user_id=?", conversation.WorkspaceID, memberID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return database.ErrNotFound
		}
		if err := tx.Model(&models.ConversationMember{}).Where(where, args...).Count(&count).Error; err != nil || count > 0 {
			return err
		}
		var seq int64
		if err := database.Row(ctx, tx, `SELECT COALESCE(MAX(seq),0) FROM messages WHERE workspace_id=? AND conversation_id=?`, conversation.WorkspaceID, id).Scan(&seq); err != nil {
			return err
		}
		changed = true
		return s.addMember(tx, conversation, memberID, "member", seq)
	})
	if err == nil && changed {
		s.publishConversationChange(ctx, conversation, "conversation_members", false, memberID)
	}
	return err
}

func (s *Service) addMember(tx *gorm.DB, conversation sdk.Conversation, id, role string, seq int64) error {
	now := s.Now()
	if err := tx.Create(&models.ConversationMember{WorkspaceID: conversation.WorkspaceID, ConversationID: conversation.ID,
		UserID: id, Role: role, JoinedAt: now.Unix()}).Error; err != nil {
		return err
	}
	return tx.Create(&models.Inbox{WorkspaceID: conversation.WorkspaceID, ConversationID: conversation.ID,
		UserID: id, LastActivityAt: now.UnixMilli(), LastIncomingSeq: seq, LastReadSeq: seq}).Error
}
