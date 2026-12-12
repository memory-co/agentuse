package item

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/notification"
)

const commentKind = "comment"

var ErrCommentConflict = errors.New("该评论 ID 已用于另一条评论")

func (s *Service) CreateComment(ctx context.Context, user sdk.User, itemID int64, request sdk.CreateItemCommentRequest) (sdk.IssueUpdate, error) {
	request.Body = strings.TrimSpace(request.Body)
	if request.Body == "" || len(request.Body) > 256<<10 || !utf8.ValidString(request.Body) {
		return sdk.IssueUpdate{}, errors.New("评论需要最多 256 KiB 的 UTF-8 正文")
	}
	targets := make([]string, 0, len(request.ToAgentIDs))
	for _, target := range request.ToAgentIDs {
		target = strings.TrimSpace(target)
		if target != "" && !slices.Contains(targets, target) {
			targets = append(targets, target)
		}
	}
	request.ToAgentIDs = targets
	id := request.ID
	if id == "" {
		id = uuid.NewString()
	} else if uuid.Validate(id) != nil {
		return sdk.IssueUpdate{}, errors.New("invalid comment id")
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.IssueUpdate{}, err
	}
	defer tx.Rollback()
	item, conversation, err := s.lookup(ctx, tx, user, nil, itemID)
	if err != nil {
		return sdk.IssueUpdate{}, err
	}
	var record models.IssueUpdate
	err = tx.Take(&record, "workspace_id=? AND update_id=?", item.WorkspaceID, id).Error
	if err == nil {
		return s.replayComment(ctx, tx, user, item, conversation, record, request)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return sdk.IssueUpdate{}, err
	}

	now := s.Now().Unix()
	record = models.IssueUpdate{WorkspaceID: item.WorkspaceID, IssueID: itemID, UpdateID: id, Kind: commentKind,
		Summary: models.Text(request.Body), PublishedBy: user.ID, UpdatedBy: user.ID, PublishedAt: now, UpdatedAt: now}
	if len(request.ToAgentIDs) != 0 {
		if conversation.ID == "" {
			return sdk.IssueUpdate{}, errors.New("请先绑定对话再提及智能体")
		}
		reply, err := s.Conversations.SendItemCommentIn(ctx, tx, user, conversation, request.Body, request.ToAgentIDs)
		if err != nil {
			return sdk.IssueUpdate{}, err
		}
		record.ConversationMessageID = &reply.Message.ID
	}
	if err := insertActivity(ctx, tx, &record); err != nil {
		return sdk.IssueUpdate{}, err
	}
	if _, err := database.Exec(ctx, tx, `UPDATE item_followers SET updates_at=?,updates_seq=updates_seq+1 WHERE workspace_id=? AND item_id=? AND user_id<>?`,
		s.Now().UnixMilli(), item.WorkspaceID, itemID, user.ID); err != nil {
		return sdk.IssueUpdate{}, err
	}
	out := []sdk.IssueUpdate{updateView(record)}
	if err := s.loadComments(ctx, tx, conversation, out); err != nil {
		return sdk.IssueUpdate{}, err
	}
	if err := tx.Commit().Error; err != nil {
		return sdk.IssueUpdate{}, err
	}
	if record.ConversationMessageID != nil {
		s.Conversations.MessageCommitted(ctx, conversation.ID)
	}
	s.Changes.PublishWorkspace(notification.Change{WorkspaceID: item.WorkspaceID, Resource: "issues", IssueID: itemID})
	return out[0], nil
}

func (s *Service) replayComment(ctx context.Context, tx *gorm.DB, user sdk.User, item models.Issue, conversation sdk.Conversation, record models.IssueUpdate, request sdk.CreateItemCommentRequest) (sdk.IssueUpdate, error) {
	if record.Kind != commentKind || record.IssueID != item.IssueID || record.PublishedBy != user.ID {
		return sdk.IssueUpdate{}, ErrCommentConflict
	}
	var targets []string
	if record.ConversationMessageID != nil {
		var raw string
		if err := database.Row(ctx, tx, "SELECT to_agent_ids FROM messages WHERE workspace_id=? AND conversation_id=? AND id=?",
			item.WorkspaceID, conversation.ID, *record.ConversationMessageID).Scan(&raw); err != nil {
			return sdk.IssueUpdate{}, err
		}
		if err := json.Unmarshal([]byte(raw), &targets); err != nil {
			return sdk.IssueUpdate{}, err
		}
	}
	if string(record.Summary) != request.Body || !slices.Equal(targets, request.ToAgentIDs) {
		return sdk.IssueUpdate{}, ErrCommentConflict
	}
	out := []sdk.IssueUpdate{updateView(record)}
	if err := s.loadComments(ctx, tx, conversation, out); err != nil {
		return sdk.IssueUpdate{}, err
	}
	return out[0], tx.Commit().Error
}

func (s *Service) loadActivity(ctx context.Context, tx *gorm.DB, conversation sdk.Conversation, items []sdk.IssueUpdate) error {
	if err := loadSources(ctx, tx, conversation.ID, items); err != nil {
		return err
	}
	return s.loadComments(ctx, tx, conversation, items)
}

func (s *Service) loadComments(ctx context.Context, tx *gorm.DB, conversation sdk.Conversation, items []sdk.IssueUpdate) error {
	authors := []string{}
	origins := []string{}
	positions := map[string]int{}
	for i, item := range items {
		if item.Kind != commentKind {
			continue
		}
		authors = append(authors, item.PublishedBy)
		if item.ConversationMessageID != "" {
			origins = append(origins, item.ConversationMessageID)
			positions[item.ConversationMessageID] = i
		}
	}
	if len(authors) == 0 {
		return nil
	}
	names := []struct{ ID, Name string }{}
	if err := tx.WithContext(ctx).Table("users").Select("id,name").Where("id IN ?", authors).Scan(&names).Error; err != nil {
		return err
	}
	byAuthor := make(map[string]string, len(names))
	for _, user := range names {
		byAuthor[user.ID] = user.Name
	}
	for i := range items {
		if items[i].Kind == commentKind {
			items[i].AuthorName = byAuthor[items[i].PublishedBy]
		}
	}
	if len(origins) == 0 {
		return nil
	}
	return s.loadCommentReplies(ctx, tx, conversation, items, origins, positions)
}
