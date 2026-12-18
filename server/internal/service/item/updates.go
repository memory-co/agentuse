package item

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/run"
)

func (s *Service) SaveUpdate(ctx context.Context, u sdk.User, source *run.AgentSource, id int64, updateID string, req sdk.IssueUpdateRequest) (sdk.IssueUpdate, error) {
	if source == nil {
		return sdk.IssueUpdate{}, run.ErrAccess
	}
	req.Summary = strings.TrimSpace(req.Summary)
	if req.Summary == "" || !utf8.ValidString(req.Summary) || len(req.MessageIDs) > 100 {
		return sdk.IssueUpdate{}, fmt.Errorf("需要有效的摘要及 1–100 条会话消息引用")
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.IssueUpdate{}, err
	}
	defer tx.Rollback()
	item, v, err := s.lookup(ctx, tx, u, source, id)
	if err != nil {
		return sdk.IssueUpdate{}, err
	}
	ids, err := sourceIDs(ctx, tx, v.ID, req.MessageIDs)
	if err != nil {
		return sdk.IssueUpdate{}, err
	}
	if len(ids) == 0 {
		return sdk.IssueUpdate{}, fmt.Errorf("Update 至少引用一条会话消息")
	}
	now := s.Now().Unix()
	var record models.IssueUpdate
	if updateID == "" {
		record = models.IssueUpdate{Namespace: workspace.ID(ctx), UpdateID: uuid.NewString(), IssueID: id, Summary: models.Text(req.Summary), PublishedBy: source.AgentID, UpdatedBy: source.AgentID, PublishedAt: now, UpdatedAt: now}
		if err := insertActivity(ctx, tx, &record); err != nil {
			return sdk.IssueUpdate{}, err
		}
	} else {
		if err := tx.Take(&record, "issue_id=? AND update_id=? AND kind='update'", id, updateID).Error; err != nil {
			return sdk.IssueUpdate{}, notFound(err)
		}
		if string(record.Summary) == req.Summary && record.UpdatedBy == source.AgentID {
			current := []sdk.IssueUpdate{updateView(record)}
			if err := loadSources(ctx, tx, v.ID, current); err != nil {
				return sdk.IssueUpdate{}, err
			}
			unchanged := slices.EqualFunc(current[0].Sources, ids, func(source sdk.IssueUpdateSource, id string) bool {
				return source.MessageID == id
			})
			if unchanged {
				return current[0], tx.Commit().Error
			}
		}
		record.Summary, record.UpdatedBy, record.UpdatedAt = models.Text(req.Summary), source.AgentID, now
		if err := tx.Model(&record).Select("summary", "updated_by", "updated_at").Updates(&record).Error; err != nil {
			return sdk.IssueUpdate{}, err
		}
		if err := tx.Delete(&models.IssueUpdateMessage{}, "update_id=?", updateID).Error; err != nil {
			return sdk.IssueUpdate{}, err
		}
	}
	refs := make([]models.IssueUpdateMessage, 0, len(ids))
	for i, msg := range ids {
		refs = append(refs, models.IssueUpdateMessage{Namespace: workspace.ID(ctx), UpdateID: record.UpdateID, MessageID: msg, Position: i})
	}
	if err := tx.Create(&refs).Error; err != nil {
		return sdk.IssueUpdate{}, err
	}
	out := []sdk.IssueUpdate{updateView(record)}
	if err := loadSources(ctx, tx, v.ID, out); err != nil {
		return sdk.IssueUpdate{}, err
	}
	if err := s.recordUpdateActivity(ctx, tx, id); err != nil {
		return sdk.IssueUpdate{}, err
	}
	if err := tx.Commit().Error; err != nil {
		return sdk.IssueUpdate{}, err
	}
	s.notify(ctx, item)
	return out[0], nil
}

func updateView(row models.IssueUpdate) sdk.IssueUpdate {
	kind := row.Kind
	if kind == "" {
		kind = "update"
	}
	out := sdk.IssueUpdate{Kind: kind, WorkspaceID: row.Namespace, ID: row.UpdateID, Seq: row.Seq, Summary: string(row.Summary), PublishedBy: row.PublishedBy, UpdatedBy: row.UpdatedBy, PublishedAt: row.PublishedAt, UpdatedAt: row.UpdatedAt, Sources: []sdk.IssueUpdateSource{}}
	if row.ConversationMessageID != nil {
		out.ConversationMessageID = *row.ConversationMessageID
	}
	return out
}

func insertActivity(ctx context.Context, tx *gorm.DB, record *models.IssueUpdate) error {
	if err := tx.WithContext(ctx).Model(&models.IssueUpdate{}).Select("COALESCE(MAX(seq),0)+1").
		Where("namespace=? AND issue_id=?", record.Namespace, record.IssueID).Scan(&record.Seq).Error; err != nil {
		return err
	}
	return tx.Create(record).Error
}

func (s *Service) ListUpdates(ctx context.Context, u sdk.User, source *run.AgentSource, id, before int64) (sdk.IssueUpdatePage, error) {
	page := sdk.IssueUpdatePage{Items: []sdk.IssueUpdate{}}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	_, v, err := s.lookup(ctx, tx, u, source, id)
	if err != nil {
		return page, err
	}
	q := tx.Where("issue_id=?", id)
	if before != 0 {
		q = q.Where("seq<?", before)
	}
	var rows []models.IssueUpdate
	if err := q.Order("seq DESC").Limit(pageSize + 1).Find(&rows).Error; err != nil {
		return page, err
	}
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		page.NextCursor = rows[pageSize-1].Seq
	}
	for _, row := range rows {
		page.Items = append(page.Items, updateView(row))
	}
	if err := s.loadActivity(ctx, tx, v, page.Items); err != nil {
		return page, err
	}
	return page, tx.Commit().Error
}

func (s *Service) GetUpdate(ctx context.Context, u sdk.User, source *run.AgentSource, id int64, updateID string) (sdk.IssueUpdate, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.IssueUpdate{}, err
	}
	defer tx.Rollback()
	_, v, err := s.lookup(ctx, tx, u, source, id)
	if err != nil {
		return sdk.IssueUpdate{}, err
	}
	var row models.IssueUpdate
	if err := tx.Take(&row, "issue_id=? AND update_id=?", id, updateID).Error; err != nil {
		return sdk.IssueUpdate{}, notFound(err)
	}
	out := []sdk.IssueUpdate{updateView(row)}
	if err := s.loadActivity(ctx, tx, v, out); err != nil {
		return sdk.IssueUpdate{}, err
	}
	return out[0], tx.Commit().Error
}

func loadSources(ctx context.Context, db *gorm.DB, conv string, items []sdk.IssueUpdate) error {
	if conv == "" || len(items) == 0 {
		return nil
	}
	ids := make([]string, 0, len(items))
	index := make(map[string]int, len(items))
	for i, item := range items {
		ids = append(ids, item.ID)
		index[item.ID] = i
	}
	var rows []struct{ UpdateID, MessageID, AuthorName, Preview string }
	err := db.WithContext(ctx).Table("v2_issue_update_messages r").
		Select(`r.update_id,r.message_id,COALESCE(substr(m.content,1,240),'') AS preview,
     CASE m.author_role WHEN 'agent' THEN COALESCE(a.name,'') WHEN 'child_conversation' THEN COALESCE(child.title,'') ELSE COALESCE(u.name,'') END AS author_name`).
		Joins("LEFT JOIN v2_messages m ON m.id=r.message_id AND m.conversation_id=?", conv).
		Joins("LEFT JOIN v2_agent_versions a ON a.id=m.author_agent_version_id").
		Joins("LEFT JOIN v2_conversations child ON child.id=m.author_conversation_id").
		Joins("LEFT JOIN v2_users u ON u.id=m.author_user_id").
		Where("r.update_id IN ?", ids).Order("r.update_id,r.position").Scan(&rows).Error
	if err != nil {
		return err
	}
	for _, r := range rows {
		i := index[r.UpdateID]
		items[i].Sources = append(items[i].Sources, sdk.IssueUpdateSource{MessageID: r.MessageID, AuthorName: r.AuthorName, Preview: r.Preview})
	}
	return nil
}
