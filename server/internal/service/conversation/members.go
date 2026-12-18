package conversation

import (
	"context"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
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

func activeMembers(ctx context.Context, db *gorm.DB, c sdk.Conversation) *gorm.DB {
	return db.WithContext(ctx).Table("v2_conversation_member cm").
		Joins("JOIN v2_namespace_members wm ON wm.namespace=cm.namespace AND wm.user_id=cm.user_id").
		Where("cm.namespace=? AND cm.conversation_id=?", c.WorkspaceID, conversationRoot(c))
}

func conversationMemberIDs(ctx context.Context, q *gorm.DB, conversation sdk.Conversation) ([]string, error) {
	var ids []string
	err := activeMembers(ctx, q, conversation).Pluck("cm.user_id", &ids).Error
	return ids, err
}

func (s *Service) ConversationMembers(ctx context.Context, user sdk.User, id string) ([]sdk.ConversationMember, error) {
	members := []sdk.ConversationMember{}
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		conversation, err := s.LookupConversation(ctx, tx, user, id)
		if err != nil {
			return err
		}
		return activeMembers(ctx, tx, conversation).Joins("JOIN v2_users u ON u.id=cm.user_id").
			Select("cm.user_id,u.name,cm.role,cm.joined_at").
			Order("CASE WHEN cm.role='owner' THEN 0 ELSE 1 END,u.name,cm.user_id").Scan(&members).Error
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
		return database.WorkspaceUsers(ctx, tx).Select("u.id AS user_id,u.name").
			Where("NOT EXISTS (SELECT 1 FROM v2_conversation_member cm WHERE cm.namespace=m.namespace AND cm.conversation_id=? AND cm.user_id=u.id)", id).
			Order("u.name,u.id").Scan(&candidates).Error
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
		where := "namespace=? AND conversation_id=? AND user_id=?"
		args := []any{workspace.ID(ctx), id, memberID}
		if !add {
			result := tx.Where(where, args...).Delete(&models.ConversationMember{})
			if result.Error != nil {
				return result.Error
			}
			changed = result.RowsAffected > 0
			return s.InboxService.RemoveMember(ctx, tx, memberID, inboxRef(id))
		}
		var count int64
		if err := tx.Model(&models.NamespaceMember{}).Where("namespace=? AND user_id=?", conversation.WorkspaceID, memberID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return database.ErrNotFound
		}
		if err := tx.Model(&models.ConversationMember{}).Where(where, args...).Count(&count).Error; err != nil || count > 0 {
			return err
		}
		changed = true
		return s.addMember(ctx, tx, conversation, memberID, "member")
	})
	if err == nil && changed {
		s.publishConversationChange(ctx, conversation, "conversation_members", false, memberID)
	}
	return err
}

func (s *Service) addMember(ctx context.Context, tx *gorm.DB, conversation sdk.Conversation, id, role string) error {
	now := s.Now()
	if err := tx.Create(&models.ConversationMember{Namespace: conversation.WorkspaceID, ConversationID: conversation.ID,
		UserID: id, Role: role, JoinedAt: now.Unix()}).Error; err != nil {
		return err
	}
	return s.InboxService.Touch(ctx, tx, id, inboxRef(conversation.ID))
}
