package conversation

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// ChannelMessage comes from a verified channel connection, never a user message request.
type ChannelMessage struct {
	ChatID, ChatName, ChatType              string
	ID, SenderID, SenderName, Text, ReplyTo string
	SentAt                                  int64
}

// ReceiveChannelMessageIn owns the chat mapping and the ordinary conversation
// timeline. The caller checks rules and authorizes the channel in this same
// metadata transaction. An empty result means the event was already received.
func (s *Service) ReceiveChannelMessageIn(ctx context.Context, tx *gorm.DB, owner sdk.User, channelID string, msg ChannelMessage) (string, error) {
	ns := workspace.ID(ctx)
	var c sdk.Conversation
	err := conversationQuery(ctx, tx).Where("v2_conversations.channel_id=? AND v2_conversations.external_chat_id=?", channelID, msg.ChatID).Take(&c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		title := msg.ChatName
		if title == "" {
			title = msg.ChatID
		}
		c, _, err = s.CreateConversationIn(ctx, tx, owner, "", title, "", nil, nil, sdk.ConversationModeSingle, 0, nil)
		if err != nil {
			return "", err
		}
		err = tx.Model(&models.Conversation{}).Where("namespace=? AND id=?", ns, c.ID).Updates(map[string]any{
			"channel_id": channelID, "external_chat_id": msg.ChatID, "external_chat_type": msg.ChatType, "external_chat_name": msg.ChatName,
		}).Error
	}
	if err != nil {
		return "", err
	}
	external := func(id string) (string, error) {
		var prior models.Message
		err := tx.Select("id").Where("namespace=? AND conversation_id=? AND external_message_id=?", ns, c.ID, id).Take(&prior).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return prior.ID, err
	}
	if id, err := external(msg.ID); err != nil || id != "" {
		return "", err
	}
	var reply string
	if msg.ReplyTo != "" {
		if reply, err = external(msg.ReplyTo); err != nil {
			return "", err
		}
	}
	seq, err := nextMessageSeq(tx, c.ID)
	if err != nil {
		return "", err
	}
	now := s.Now().Unix()
	name := models.Text(msg.SenderName)
	m := models.Message{
		Namespace: ns, ID: uuid.NewString(), ConversationID: c.ID, Seq: seq, CreatedAt: now,
		Source: "channel", AuthorRole: sdk.RoleExternalMsg, Content: models.Text(msg.Text), ReplyToMessageID: optionalID(reply),
		ExternalMessageID: &msg.ID, ExternalSenderID: &msg.SenderID, ExternalSenderName: &name, ExternalCreatedAt: &msg.SentAt,
	}
	if err = tx.Create(&m).Error; err != nil {
		return "", err
	}
	changes := map[string]any{"updated_at": now}
	if msg.ChatName != "" && msg.ChatName != c.ExternalChatName {
		changes["external_chat_name"] = msg.ChatName
		// Keep manual titles when the chat changes its name.
		if c.Title == c.ExternalChatName || c.Title == msg.ChatID {
			changes["title"] = msg.ChatName
		}
	}
	if err = tx.Model(&models.Conversation{}).Where("namespace=? AND id=?", ns, c.ID).Updates(changes).Error; err != nil {
		return "", err
	}
	// External text never creates targets, rounds or runs.
	err = s.recordInboxMessage(ctx, tx, c, sdk.Message{WorkspaceID: ns, ID: m.ID, ConversationID: c.ID, Seq: seq, Source: "channel", AuthorRole: sdk.RoleExternalMsg})
	return c.ID, err
}
