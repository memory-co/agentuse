// Package item owns workspace items, body revisions and published Updates.
package item

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/notification"
	"github.com/memory-co/agentuse/server/internal/service/conversation"
	"github.com/memory-co/agentuse/server/internal/service/router"
	"github.com/memory-co/agentuse/server/internal/service/run"
)

const pageSize = 20

var ErrConflict = errors.New("问题正文版本已变化，请重新读取")

type Service struct {
	DB            *gorm.DB
	Now           func() time.Time
	Conversations interface {
		CreateConversationIn(context.Context, *gorm.DB, sdk.User, string, string, string, []string, []string, string, int, *run.AgentSource) (sdk.Conversation, *sdk.Reply, error)
		LookupConversation(context.Context, *gorm.DB, sdk.User, string) (sdk.Conversation, error)
		DeleteConversationIn(context.Context, *gorm.DB, sdk.User, string, bool) (*conversation.DeletedConversations, error)
		FinishDelete(context.Context, *conversation.DeletedConversations)
		NotifyConversation(context.Context, string)
		SendItemCommentIn(context.Context, *gorm.DB, sdk.User, sdk.Conversation, string, []string) (sdk.Reply, error)
		MessageCommitted(context.Context, string)
	}
	Runs interface {
		AccessForRequestIn(context.Context, *gorm.DB, string) (access.Principal, error)
		CheckItemCreation(context.Context, *gorm.DB, run.AgentSource) error
	}
	Changes *notification.Broker
	Log     *log.Logger
}

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return database.ErrNotFound
	}
	return err
}

var ErrBinding = errors.New("条目或会话已绑定")

func (s *Service) notify(ctx context.Context, record models.Item) {
	if record.ConversationID != "" {
		s.Conversations.NotifyConversation(ctx, record.ConversationID)
	}
	s.Changes.PublishWorkspace(notification.Change{WorkspaceID: record.Namespace, Resource: "items", ItemID: record.ItemID})
}

func (s *Service) Create(ctx context.Context, u sdk.User, source *run.AgentSource, req sdk.CreateItemRequest) (sdk.ItemDetail, error) {
	return s.CreateResource(ctx, u, source, req, nil)
}

func (s *Service) CreateResource(ctx context.Context, u sdk.User, source *run.AgentSource, req sdk.CreateItemRequest, meta *database.ResourceWrite) (sdk.ItemDetail, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return sdk.ItemDetail{}, fmt.Errorf("条目标题不能为空")
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.ItemDetail{}, err
	}
	defer tx.Rollback()
	if source != nil {
		if req.ConversationID == "" || req.ConversationID != source.ConversationID {
			return sdk.ItemDetail{}, run.ErrAccess
		}
		if err := s.Runs.CheckItemCreation(ctx, tx, *source); err != nil {
			return sdk.ItemDetail{}, err
		}
		if strings.TrimSpace(req.Body) == "" {
			return sdk.ItemDetail{}, fmt.Errorf("请提供会话摘要")
		}
	}
	id, err := allocateNumber(tx)
	if err != nil {
		return sdk.ItemDetail{}, err
	}
	now := s.Now().Unix()
	if err := router.ValidateCategory(tx, workspace.ID(ctx), "item", req.Category); err != nil {
		return sdk.ItemDetail{}, err
	}
	record := models.Item{Category: req.Category, Namespace: workspace.ID(ctx), ItemID: id, Title: models.Text(title), Owner: u.ID, Status: "open", Version: 1, CreatedAt: now, UpdatedAt: now}
	if req.ConversationID != "" {
		if _, err := s.checkBinding(ctx, tx, u, record, req.ConversationID); err != nil {
			return sdk.ItemDetail{}, err
		}
		record.ConversationID = req.ConversationID
	}
	insert := tx
	if record.ConversationID == "" {
		insert = insert.Omit("ConversationID")
	}
	if err := insert.Create(&record).Error; err != nil {
		return sdk.ItemDetail{}, err
	}
	version := models.ItemVersion{Namespace: workspace.ID(ctx), ItemID: id, Version: 1, Body: models.Text(req.Body), AuthorUserID: u.ID, MessageIDs: "[]", CreatedAt: now}
	if source != nil {
		version.AuthorUserID, version.AuthorAgentID = "", source.AgentID
	}
	if err := tx.Create(&version).Error; err != nil {
		return sdk.ItemDetail{}, err
	}
	if err := meta.Save(tx, workspace.ID(ctx), "items", fmt.Sprint(id)); err != nil {
		return sdk.ItemDetail{}, err
	}
	if err := tx.Commit().Error; err != nil {
		return sdk.ItemDetail{}, err
	}
	s.notify(ctx, record)
	body, err := versionView(version)
	return sdk.ItemDetail{Item: view(record), Body: body}, err
}

func (s *Service) checkBinding(ctx context.Context, tx *gorm.DB, u sdk.User, record models.Item, conversationID string) (sdk.Conversation, error) {
	v, err := s.Conversations.LookupConversation(ctx, tx, u, conversationID)
	if err != nil {
		return v, err
	}
	if record.ConversationID != "" || v.ItemID != 0 {
		return v, ErrBinding
	}
	if v.UserID != record.Owner {
		return v, conversation.ErrConversationScope
	}
	if record.Status == "closed" && v.Status != sdk.ConversationIdle && v.Status != sdk.ConversationResolved {
		return v, conversation.ErrConversationState
	}
	return v, nil
}

func (s *Service) Bind(ctx context.Context, u sdk.User, id int64, input sdk.BindItemConversation) (sdk.ItemDetail, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.ItemDetail{}, err
	}
	defer tx.Rollback()
	record, _, err := s.lookup(ctx, tx, u, nil, id)
	if err != nil {
		return sdk.ItemDetail{}, err
	}
	if !canManageItem(u, record) {
		return sdk.ItemDetail{}, ErrItemOwner
	}
	conversationID := input.ConversationID
	if input.CreateConversation {
		if conversationID != "" {
			return sdk.ItemDetail{}, fmt.Errorf("请选择已有会话或创建会话")
		}
		if record.ConversationID != "" {
			return sdk.ItemDetail{}, ErrBinding
		}
		owner := u
		owner.ID = record.Owner
		created, _, err := s.Conversations.CreateConversationIn(ctx, tx, owner, "", string(record.Title), "", nil, nil, sdk.ConversationModeCollaborative, 0, nil)
		if err != nil {
			return sdk.ItemDetail{}, err
		}
		conversationID = created.ID
	}
	if conversationID == "" {
		return sdk.ItemDetail{}, fmt.Errorf("会话 ID 不能为空")
	}
	// Retrying the same pair is idempotent. An existing pair cannot be changed.
	if record.ConversationID != conversationID {
		if _, err = s.checkBinding(ctx, tx, u, record, conversationID); err != nil {
			return sdk.ItemDetail{}, err
		}
		if err = tx.Model(&models.Item{}).Where("namespace=? AND item_id=?", workspace.ID(ctx), id).
			Updates(map[string]any{"conversation_id": conversationID, "updated_at": s.Now().Unix()}).Error; err != nil {
			return sdk.ItemDetail{}, err
		}
	}
	if err := tx.Commit().Error; err != nil {
		return sdk.ItemDetail{}, err
	}
	record.ConversationID = conversationID
	s.notify(ctx, record)
	return s.Get(ctx, u, nil, id)
}

func (s *Service) SetConversationClosed(ctx context.Context, u sdk.User, conversationID string, closed bool) (sdk.Conversation, bool, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Conversation{}, false, err
	}
	defer tx.Rollback()
	v, err := s.Conversations.LookupConversation(ctx, tx, u, conversationID)
	if err != nil || v.ItemID == 0 {
		return v, false, err
	}
	if !conversation.CanManage(u, v) {
		return v, true, conversation.ErrConversationOwner
	}
	status := "open"
	if closed {
		status = "closed"
	}
	if v.ItemStatus == status {
		return v, true, nil
	}
	if closed && v.Status != sdk.ConversationIdle && v.Status != sdk.ConversationResolved {
		return v, true, fmt.Errorf("%w: 请在会话空闲后关闭问题", conversation.ErrConversationState)
	}
	if err := tx.Model(&models.Item{}).Where("namespace=? AND conversation_id=? AND deleted_at IS NULL", workspace.ID(ctx), v.ID).Updates(map[string]any{"status": status, "updated_at": s.Now().Unix()}).Error; err != nil {
		return v, true, err
	}
	if err := tx.Commit().Error; err != nil {
		return v, true, err
	}
	v.ItemStatus = status
	s.Conversations.NotifyConversation(ctx, v.ID)
	return v, true, nil
}

func (s *Service) SetClosed(ctx context.Context, u sdk.User, id int64, closed bool) (sdk.ItemDetail, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.ItemDetail{}, err
	}
	defer tx.Rollback()
	record, v, err := s.lookup(ctx, tx, u, nil, id)
	if err != nil {
		return sdk.ItemDetail{}, err
	}
	if !canManageItem(u, record) {
		return sdk.ItemDetail{}, ErrItemOwner
	}
	if v.ID != "" && !conversation.CanManage(u, v) {
		return sdk.ItemDetail{}, conversation.ErrConversationOwner
	}
	state := "open"
	if closed {
		state = "closed"
	}
	if record.Status != state {
		if closed && v.ID != "" && v.Status != sdk.ConversationIdle && v.Status != sdk.ConversationResolved {
			return sdk.ItemDetail{}, conversation.ErrConversationState
		}
		record.Status, record.UpdatedAt = state, s.Now().Unix()
		if err := tx.Model(&models.Item{}).Where("namespace=? AND item_id=?", workspace.ID(ctx), id).Updates(map[string]any{"status": state, "updated_at": record.UpdatedAt}).Error; err != nil {
			return sdk.ItemDetail{}, err
		}
	}
	if err := tx.Commit().Error; err != nil {
		return sdk.ItemDetail{}, err
	}
	s.notify(ctx, record)
	return s.Get(ctx, u, nil, id)
}

func (s *Service) Delete(ctx context.Context, u sdk.User, id int64, recursive bool) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	record, _, err := s.lookup(ctx, tx, u, nil, id)
	if err != nil {
		return err
	}
	if !canManageItem(u, record) {
		return ErrItemOwner
	}
	if record.ConversationID != "" {
		tx.Rollback()
		return s.DeleteConversation(ctx, u, record.ConversationID, recursive)
	}
	if err := s.archive(ctx, tx, id); err != nil {
		return err
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	s.notify(ctx, record)
	return nil
}

func (s *Service) archive(ctx context.Context, tx *gorm.DB, id int64) error {
	if err := database.ForgetResource(tx, workspace.ID(ctx), "items", fmt.Sprint(id)); err != nil {
		return err
	}
	return tx.WithContext(ctx).Model(&models.Item{}).
		Where("namespace=? AND item_id=? AND deleted_at IS NULL", workspace.ID(ctx), id).
		UpdateColumn("deleted_at", s.Now().Unix()).Error
}

func (s *Service) DeleteConversation(ctx context.Context, u sdk.User, id string, recursive bool) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	nodes, err := s.Conversations.DeleteConversationIn(ctx, tx, u, id, recursive)
	if err != nil {
		return err
	}
	var archived []models.Item
	for _, v := range nodes.Conversations {
		if v.ItemID == 0 {
			continue
		}
		if err := s.archive(ctx, tx, v.ItemID); err != nil {
			return err
		}
		archived = append(archived, models.Item{Namespace: v.WorkspaceID, ItemID: v.ItemID, Owner: v.UserID})
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	s.Conversations.FinishDelete(ctx, nodes)
	for _, record := range archived {
		s.notify(ctx, record)
	}
	return nil
}

func (s *Service) lookup(ctx context.Context, db *gorm.DB, u sdk.User, source *run.AgentSource, id int64) (record models.Item, v sdk.Conversation, err error) {
	err = notFound(db.WithContext(ctx).Take(&record, "item_id=? AND namespace=? AND deleted_at IS NULL", id, workspace.ID(ctx)).Error)
	if err != nil {
		return
	}
	if source != nil {
		principal, e := s.Runs.AccessForRequestIn(ctx, db, access.Credential(ctx))
		if e != nil || principal.Preparing || principal.Claims.ConversationID != record.ConversationID || principal.Claims.AgentID != source.AgentID {
			return record, v, run.ErrAccess
		}
	}
	if record.ConversationID != "" {
		v, err = s.Conversations.LookupConversation(ctx, db, u, record.ConversationID)
	}
	return
}

func view(r models.Item) sdk.Item {
	out := sdk.Item{Category: r.Category, Tags: []sdk.ItemTag{}, Owner: r.Owner, CreatedBy: r.Owner, WorkspaceID: r.Namespace, ID: r.ItemID, ConversationID: r.ConversationID, Title: string(r.Title), Status: r.Status, Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	return out
}

func versionView(r models.ItemVersion) (out sdk.ItemVersion, err error) {
	out = sdk.ItemVersion{WorkspaceID: r.Namespace, Version: r.Version, Body: string(r.Body), AuthorUserID: r.AuthorUserID, AuthorAgentID: r.AuthorAgentID, CreatedAt: r.CreatedAt}
	err = json.Unmarshal([]byte(r.MessageIDs), &out.MessageIDs)
	return
}

func (s *Service) Get(ctx context.Context, u sdk.User, source *run.AgentSource, id int64) (sdk.ItemDetail, error) {
	r, v, err := s.lookup(ctx, s.DB, u, source, id)
	if err != nil {
		return sdk.ItemDetail{}, err
	}
	body, err := versionAt(ctx, s.DB, id, r.Version)
	if err != nil {
		return sdk.ItemDetail{}, err
	}
	items := []sdk.Item{view(r)}
	if err := s.fillTags(ctx, items); err != nil {
		return sdk.ItemDetail{}, err
	}
	item := items[0]
	item.Execution = v.Status
	if v.ID == "" {
		item.ConversationID, body.MessageIDs = "", []string{}
	}
	return sdk.ItemDetail{Item: item, Body: body}, nil
}

type ListFilter struct {
	Scope, Status, Search string
	Unbound               bool
	sdk.ItemPeopleFilter
	Filters sdk.ItemFilterGroups
}

func (s *Service) List(ctx context.Context, u sdk.User, before int64, filter ListFilter) (sdk.ItemPage, error) {
	page := sdk.ItemPage{Items: []sdk.Item{}}
	q := s.visibleItems(ctx, s.DB).Scopes(router.Filter(ctx, "item", "i"))
	if filter.Unbound {
		// Unbound rows have no conversation state to project.
		q = q.Select("i.*").Where("i.conversation_id IS NULL")
	}
	if text := strings.TrimSpace(filter.Search); text != "" {
		// Treat LIKE metacharacters as literal characters in titles.
		pattern := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(text) + "%"
		match := s.DB.Where("LOWER(i.title) LIKE LOWER(?) ESCAPE '!'", pattern)
		digits := strings.TrimPrefix(text, "#")
		if len(digits) > 0 && len(digits) <= 8 && strings.Trim(digits, "0123456789") == "" {
			match = match.Or("CAST(i.item_id AS CHAR(8)) LIKE ?", "%"+digits+"%")
		}
		q = q.Where(match)
	}
	if filter.Scope == "mine" {
		q = q.Where("i.owner=?", u.ID)
	}
	if filter.Scope == "participating" {
		terms := itemPeopleConditions(sdk.ItemPeopleFilter{CreatedBy: u.ID, Follower: u.ID})
		q = q.Where(clause.And(clause.Or(terms...)))
	}
	if terms := itemPeopleConditions(filter.ItemPeopleFilter); len(terms) != 0 {
		if filter.MatchAnyPerson {
			q = q.Where(clause.And(clause.Or(terms...)))
		} else {
			q = q.Where(clause.And(terms...))
		}
	}
	if filter.Status != "" && filter.Status != "all" {
		q = q.Where("i.status=?", filter.Status)
	}
	if len(filter.Filters) != 0 {
		groups := make([]clause.Expression, 0, len(filter.Filters))
		for _, group := range filter.Filters {
			terms := make([]clause.Expression, 0, len(group))
			for _, condition := range group {
				terms = append(terms, itemFilterCondition(condition))
			}
			groups = append(groups, clause.And(terms...))
		}
		q = q.Where(clause.And(clause.Or(groups...)))
	}
	if before != 0 {
		q = q.Where("i.item_id<?", before)
	}
	var rows []listRow
	if err := q.Order("i.item_id DESC").Limit(pageSize + 1).Scan(&rows).Error; err != nil {
		return page, err
	}
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		page.NextCursor = rows[pageSize-1].ItemID
	}
	for _, row := range rows {
		page.Items = append(page.Items, row.view())
	}
	return page, s.fillTags(ctx, page.Items)
}

func itemPeopleConditions(filter sdk.ItemPeopleFilter) []clause.Expression {
	var terms []clause.Expression
	for _, condition := range []sdk.ItemFilterCondition{
		{Field: "created_by", Value: filter.CreatedBy},
		{Field: "follower", Value: filter.Follower},
	} {
		if condition.Value != "" {
			terms = append(terms, itemFilterCondition(condition))
		}
	}
	return terms
}

func itemFilterCondition(condition sdk.ItemFilterCondition) clause.Expression {
	value := []any{condition.Value}
	switch condition.Field {
	case "created_by":
		return clause.Eq{Column: "i.owner", Value: condition.Value}
	case "follower":
		return clause.Expr{SQL: hasItemFollow, Vars: value}
	case "tag":
		return clause.Expr{SQL: `EXISTS (SELECT 1 FROM v2_item_tag_assignments a
			WHERE a.namespace=i.namespace AND a.item_id=i.item_id AND a.tag_id=?)`, Vars: value}
	case "status":
		return clause.Eq{Column: "i.status", Value: condition.Value}
	}
	return clause.Expr{SQL: "1=0"}
}

func versionAt(ctx context.Context, db *gorm.DB, id, version int64) (sdk.ItemVersion, error) {
	var r models.ItemVersion
	if err := db.WithContext(ctx).Take(&r, "item_id=? AND version=?", id, version).Error; err != nil {
		return sdk.ItemVersion{}, notFound(err)
	}
	return versionView(r)
}

func (s *Service) GetVersion(ctx context.Context, u sdk.User, source *run.AgentSource, id, version int64) (sdk.ItemVersion, error) {
	_, conversation, err := s.lookup(ctx, s.DB, u, source, id)
	if err != nil {
		return sdk.ItemVersion{}, err
	}
	body, err := versionAt(ctx, s.DB, id, version)
	if conversation.ID == "" {
		body.MessageIDs = []string{}
	}
	return body, err
}

func (s *Service) ListVersions(ctx context.Context, u sdk.User, source *run.AgentSource, id, before int64) (sdk.ItemVersionPage, error) {
	page := sdk.ItemVersionPage{Items: []sdk.ItemVersionSummary{}}
	if _, _, err := s.lookup(ctx, s.DB, u, source, id); err != nil {
		return page, err
	}
	q := s.DB.WithContext(ctx).Table("v2_item_versions").Select("version, author_user_id, author_agent_id, created_at").Where("item_id=?", id)
	if before != 0 {
		q = q.Where("version<?", before)
	}
	if err := q.Order("version DESC").Limit(pageSize + 1).Scan(&page.Items).Error; err != nil {
		return page, err
	}
	if len(page.Items) > pageSize {
		page.Items = page.Items[:pageSize]
		page.NextCursor = page.Items[pageSize-1].Version
	}
	return page, nil
}

func (s *Service) EditBody(ctx context.Context, u sdk.User, source *run.AgentSource, id int64, req sdk.ItemBodyRequest) (sdk.ItemVersion, error) {
	return s.EditResource(ctx, u, source, id, req, "", nil)
}

func (s *Service) EditResource(ctx context.Context, u sdk.User, source *run.AgentSource, id int64, req sdk.ItemBodyRequest, title string, meta *database.ResourceWrite) (sdk.ItemVersion, error) {
	if req.BaseVersion < 1 {
		return sdk.ItemVersion{}, fmt.Errorf("base_version 须为正整数")
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.ItemVersion{}, err
	}
	defer tx.Rollback()
	record, v, err := s.lookup(ctx, tx, u, source, id)
	if err != nil {
		return sdk.ItemVersion{}, err
	}
	if source == nil && !canManageItem(u, record) {
		return sdk.ItemVersion{}, ErrItemOwner
	}
	old, err := versionAt(ctx, tx, id, record.Version)
	if err != nil {
		return sdk.ItemVersion{}, err
	}
	if meta != nil {
		if record.Version != req.BaseVersion {
			return sdk.ItemVersion{}, ErrConflict
		}
		if err = meta.Save(tx, workspace.ID(ctx), "items", fmt.Sprint(id)); err != nil {
			return sdk.ItemVersion{}, err
		}
		if title != string(record.Title) {
			if strings.TrimSpace(title) == "" {
				return sdk.ItemVersion{}, errors.New("title required")
			}
			if err = tx.Model(&record).Updates(map[string]any{"title": title, "updated_at": s.Now().Unix()}).Error; err != nil {
				return sdk.ItemVersion{}, err
			}
		}
		if old.Body == req.Body {
			if err = tx.Commit().Error; err != nil {
				return sdk.ItemVersion{}, err
			}
			s.notify(ctx, record)
			return old, nil
		}
	}
	if old.Body == req.Body {
		return old, nil
	}
	if record.Version != req.BaseVersion {
		return sdk.ItemVersion{}, ErrConflict
	}
	ids, err := sourceIDs(ctx, tx, v.ID, req.MessageIDs)
	if err != nil {
		return sdk.ItemVersion{}, err
	}
	raw, _ := json.Marshal(ids)
	version := models.ItemVersion{Namespace: workspace.ID(ctx), ItemID: id, Version: record.Version + 1, Body: models.Text(req.Body), CreatedAt: s.Now().Unix(), MessageIDs: models.Text(raw)}
	if source != nil {
		version.AuthorAgentID = source.AgentID
	} else {
		version.AuthorUserID = u.ID
	}
	if err := tx.Create(&version).Error; err != nil {
		return sdk.ItemVersion{}, err
	}
	if err := tx.Model(&models.Item{}).Where("item_id=?", id).Updates(map[string]any{"version": version.Version, "updated_at": version.CreatedAt}).Error; err != nil {
		return sdk.ItemVersion{}, err
	}
	if err := tx.Commit().Error; err != nil {
		return sdk.ItemVersion{}, err
	}
	s.notify(ctx, record)
	return versionView(version)
}

func sourceIDs(ctx context.Context, tx *gorm.DB, conv string, ids []string) ([]string, error) {
	unique := []string{}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		if uuid.Validate(id) != nil {
			return nil, fmt.Errorf("无效的消息 ID")
		}
		seen[id] = true
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return unique, nil
	}
	var count int64
	if err := tx.WithContext(ctx).Table("v2_messages").Where("conversation_id=? AND id IN ?", conv, unique).Count(&count).Error; err != nil {
		return nil, err
	}
	if count != int64(len(unique)) {
		return nil, database.ErrNotFound
	}
	return unique, nil
}

func (s *Service) ForConversation(ctx context.Context, u sdk.User, source *run.AgentSource, id string) (sdk.ItemDetail, error) {
	v, err := s.Conversations.LookupConversation(ctx, s.DB, u, id)
	if err != nil {
		return sdk.ItemDetail{}, err
	}
	if v.ItemID == 0 {
		return sdk.ItemDetail{}, database.ErrNotFound
	}
	return s.Get(ctx, u, source, v.ItemID)
}

func (s *Service) Messages(ctx context.Context, u sdk.User, source *run.AgentSource, id int64) ([]sdk.ItemUpdateSource, error) {
	_, v, err := s.lookup(ctx, s.DB, u, source, id)
	if err != nil {
		return nil, err
	}
	out := []sdk.ItemUpdateSource{}
	err = s.DB.WithContext(ctx).Table("v2_messages m").
		Select(`m.id AS message_id,substr(m.content,1,240) AS preview,
 CASE m.author_role WHEN 'agent' THEN COALESCE(a.name,'') WHEN 'child_conversation' THEN COALESCE(child.title,'') ELSE COALESCE(u.name,'') END AS author_name`).
		Joins("LEFT JOIN v2_agent_versions a ON a.id=m.author_agent_version_id").
		Joins("LEFT JOIN v2_conversations child ON child.id=m.author_conversation_id").
		Joins("LEFT JOIN v2_users u ON u.id=m.author_user_id").
		Where("m.conversation_id=?", v.ID).Order("m.seq DESC").Limit(30).Scan(&out).Error
	return out, err
}

// CurrentItems joins only the current revision of each visible item so that
// a resource list and a single GET contain the same body and version.
func (s *Service) CurrentItems(ctx context.Context) ([]sdk.ItemDetail, error) {
	var rows []struct {
		models.Item
		Body      models.Text
		Execution string
	}
	err := s.visibleItems(ctx, s.DB).Scopes(router.Filter(ctx, "item", "i")).
		Joins("JOIN v2_item_versions v ON v.namespace=i.namespace AND v.item_id=i.item_id AND v.version=i.version").
		Joins("LEFT JOIN v2_conversations c ON c.namespace=i.namespace AND c.id=i.conversation_id").
		Select("i.*,v.body,COALESCE(c.status,'') AS execution").Order("i.item_id DESC").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	items := make([]sdk.Item, len(rows))
	for i, row := range rows {
		items[i] = view(row.Item)
		items[i].Execution = row.Execution
	}
	if err = s.fillTags(ctx, items); err != nil {
		return nil, err
	}
	out := make([]sdk.ItemDetail, len(rows))
	for i, row := range rows {
		out[i].Item = items[i]
		out[i].Body.Body = string(row.Body)
	}
	return out, nil
}

// SetCategory updates the resource itself without publishing a content revision.
func (s *Service) SetCategory(ctx context.Context, u sdk.User, id int64, category string) error {
	return router.Move(ctx, s.DB, "item", category, func(q *gorm.DB) *gorm.DB {
		if !u.IsAdmin() {
			q = q.Where("owner=?", u.ID)
		}
		return q.Where("item_id=?", id)
	})
}
