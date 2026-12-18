package conversation

import (
	"context"
	"fmt"
	"slices"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/notification"
	"github.com/memory-co/agentuse/server/internal/service/inbox"
)

const (
	inboxKind      = "conversation"
	messageEvent   = "message"
	completedEvent = "completed"
)

func inboxRef(id string) inbox.Ref {
	return inbox.Ref{Type: inboxKind, ID: id}
}

func (s *Service) DecisionAudience(ctx context.Context, tx *gorm.DB, id string) (string, []string, error) {
	var c sdk.Conversation
	if err := conversationQuery(ctx, tx).Where("v2_conversations.id=?", id).Take(&c).Error; err != nil {
		return "", nil, err
	}
	members, err := conversationMemberIDs(ctx, tx, c)
	return conversationRoot(c), members, err
}

func (s *Service) Inbox(ctx context.Context, user sdk.User, limit int) ([]sdk.InboxEntry, error) {
	rows, err := s.InboxService.List(ctx, user.ID, inboxKind, limit)
	if err != nil {
		return nil, err
	}
	entries := make([]sdk.InboxEntry, 0, len(rows))
	if len(rows) == 0 {
		return entries, nil
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ResourceID
	}
	// Hydrate only this page of roots. Notification details are loaded on demand.
	var conversations []sdk.Conversation
	err = conversationQuery(ctx, s.DB).Where("v2_conversations.id IN ?", ids).
		Where(database.ConversationMembership, user.ID).Find(&conversations).Error
	if err != nil {
		return nil, err
	}
	byID := make(map[string]sdk.Conversation, len(conversations))
	for _, c := range conversations {
		byID[c.ID] = c
	}
	for _, row := range rows {
		if c, ok := byID[row.ResourceID]; ok {
			entries = append(entries, sdk.InboxEntry{Conversation: c, LastActivityAt: row.LastActivityAt,
				DecisionCount: row.DecisionCount, Unread: row.UnreadCount > 0, UnreadCount: row.UnreadCount})
		}
	}
	return entries, nil
}

func (s *Service) UnreadChildren(ctx context.Context, user sdk.User, id string) ([]string, error) {
	if _, err := s.lookupConversation(ctx, s.DB, user, id, true); err != nil {
		return nil, err
	}
	pending, err := s.InboxService.ListNotifications(ctx, user.ID, inboxRef(id))
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, n := range pending {
		if n.SourceType == inboxKind && n.EventType == completedEvent {
			ids = append(ids, n.SourceID)
		}
	}
	return ids, nil
}

func (s *Service) MarkInboxRead(ctx context.Context, user sdk.User, id string, seq int64) error {
	if seq <= 0 {
		return fmt.Errorf("message_seq must be positive")
	}
	var changed bool
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		c, err := s.lookupConversation(ctx, tx, user, id, true)
		if err != nil {
			return err
		}
		event := messageEvent
		if c.ParentConversationID != "" {
			event = completedEvent
		}
		changed, err = s.InboxService.MarkRead(ctx, tx, user.ID, inboxRef(conversationRoot(c)), inboxRef(c.ID), event, seq)
		return err
	})
	if err == nil && changed {
		s.Changes.PublishUser(notification.Change{WorkspaceID: workspace.ID(ctx), Resource: "inbox"}, user.ID)
	}
	return err
}

func (s *Service) recordInboxMessage(ctx context.Context, tx *gorm.DB, conversation sdk.Conversation, message sdk.Message) error {
	// A child completion already has a notification. Its automatic report
	// to the manager must not create another unread message in the parent.
	if conversation.ParentConversationID == "" && message.AuthorRole != sdk.RoleChildConversationMsg {
		members, err := conversationMemberIDs(ctx, tx, conversation)
		if err != nil {
			return err
		}
		ref := inboxRef(conversation.ID)
		if i := slices.Index(members, message.AuthorUserID); i >= 0 {
			if err := s.InboxService.Touch(ctx, tx, members[i], ref); err != nil {
				return err
			}
			members = slices.Delete(members, i, i+1)
		}
		if err := s.InboxService.Deliver(ctx, tx, inbox.Delivery{
			UserIDs: members, Resource: ref, Source: ref, EventType: messageEvent, Seq: message.Seq,
		}); err != nil {
			return err
		}
	}
	if s.IssueLifecycle != nil {
		return s.IssueLifecycle.RecordConversationActivity(ctx, tx, message)
	}
	return nil
}

// Closing the round is the delivery boundary, including direct user follow-ups
// that don't send a report to the parent Agent.
func (s *Service) recordChildCompletion(ctx context.Context, tx *gorm.DB, id string) error {
	var round struct {
		ParentConversationID string
		EndMessageSeq        int64
	}
	ws := workspace.ID(ctx)
	err := tx.Table("v2_conversation_rounds r").
		Joins("JOIN v2_conversations c ON c.namespace=r.namespace AND c.id=r.conversation_id").
		Select("c.parent_conversation_id,r.end_message_seq").
		Where("r.namespace=? AND r.conversation_id=? AND c.parent_conversation_id IS NOT NULL", ws, id).
		Order("r.seq DESC").Limit(1).Scan(&round).Error
	if err != nil || round.ParentConversationID == "" {
		return err
	}
	members, err := conversationMemberIDs(ctx, tx, sdk.Conversation{WorkspaceID: ws, ID: round.ParentConversationID})
	if err != nil {
		return err
	}
	return s.InboxService.Deliver(ctx, tx, inbox.Delivery{
		UserIDs: members, Resource: inboxRef(round.ParentConversationID), Source: inboxRef(id),
		EventType: completedEvent, Seq: round.EndMessageSeq,
	})
}
