// Package issue owns Issue records, body revisions and published Updates.
package issue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/memory-co/agentuse/internal/workspace"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/access"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/conversation"
	"github.com/memory-co/agentuse/server/internal/service/run"
)

const pageSize = 20

var ErrConflict = errors.New("Issue 正文版本已变化，请重新读取")

type Service struct {
	DB            *gorm.DB
	Now           func() time.Time
	Conversations interface {
		CreateConversationIn(context.Context, *gorm.DB, sdk.User, string, string, string, []string, []string, string, *run.AgentSource) (sdk.Conversation, *sdk.Reply, error)
		LookupConversation(context.Context, *gorm.DB, sdk.User, string) (sdk.Conversation, error)
		DeleteConversationIn(context.Context, *gorm.DB, sdk.User, string, bool) ([]sdk.Conversation, error)
		FinishDelete(context.Context, []sdk.Conversation)
		NotifyConversation(context.Context, string)
	}
	Runs interface {
		AccessForRequestIn(context.Context, *gorm.DB, string) (run.AccessPrincipal, error)
	}
	Kick func()
}

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return database.ErrNotFound
	}
	return err
}

func (s *Service) CreateRoot(ctx context.Context, u sdk.User, req sdk.CreateConversationRequest) (sdk.Conversation, *sdk.Reply, error) {
	v, reply, _, err := s.create(ctx, u, req, "", 0)
	return v, reply, err
}

func (s *Service) Create(ctx context.Context, u sdk.User, req sdk.CreateIssueRequest) (sdk.IssueDetail, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return sdk.IssueDetail{}, fmt.Errorf("Issue 标题不能为空")
	}
	_, _, detail, err := s.create(ctx, u, sdk.CreateConversationRequest{Title: title}, req.Body, req.ParentID)
	return detail, err
}

func (s *Service) create(ctx context.Context, u sdk.User, req sdk.CreateConversationRequest, body string, parentID int64) (v sdk.Conversation, reply *sdk.Reply, detail sdk.IssueDetail, err error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return
	}
	defer tx.Rollback()
	var parent *int64
	if parentID != 0 {
		if _, _, err = s.lookup(ctx, tx, u, nil, parentID); err != nil {
			return
		}
		parent = &parentID
	}
	v, reply, err = s.Conversations.CreateConversationIn(ctx, tx, u, "", req.Title, req.Prompt, req.ToAgentIDs, req.ToUserIDs, sdk.ConversationModeCollaborative, nil)
	if err != nil {
		return
	}
	var id int64
	if id, err = database.ReserveIssueNumber(ctx, tx); err != nil {
		return
	}
	now := s.Now().Unix()
	record := database.Issue{WorkspaceID: workspace.ID(ctx), ConversationID: v.ID, IssueID: id, ParentIssueID: parent, Status: "open", Version: 1, CreatedAt: now, UpdatedAt: now}
	version := database.IssueVersion{WorkspaceID: workspace.ID(ctx), IssueID: id, Version: 1, Body: database.Text(body), AuthorUserID: u.ID, MessageIDs: "[]", CreatedAt: now}
	if err = tx.Create(&record).Error; err != nil {
		return
	}
	if err = tx.Create(&version).Error; err != nil {
		return
	}
	if err = tx.Commit().Error; err != nil {
		return
	}
	v.IssueID, v.IssueStatus = id, "open"
	detail.Issue = view(record, v.Title)
	detail.Body, err = versionView(version)
	s.Conversations.NotifyConversation(ctx, v.ID)
	s.Kick()
	return
}

func (s *Service) SetConversationClosed(ctx context.Context, u sdk.User, conversationID string, closed bool) (sdk.Conversation, bool, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Conversation{}, false, err
	}
	defer tx.Rollback()
	v, err := s.Conversations.LookupConversation(ctx, tx, u, conversationID)
	if err != nil || v.IssueID == 0 {
		return v, false, err
	}
	status := "open"
	if closed {
		status = "closed"
	}
	if v.IssueStatus == status {
		return v, true, nil
	}
	if closed && v.Status != sdk.ConversationIdle && v.Status != sdk.ConversationResolved {
		return v, true, fmt.Errorf("%w: 请在会话空闲后关闭 Issue", conversation.ErrConversationState)
	}
	if err := tx.Model(&database.Issue{}).Where("workspace_id=? AND conversation_id=?", workspace.ID(ctx), v.ID).Updates(map[string]any{"status": status, "updated_at": s.Now().Unix()}).Error; err != nil {
		return v, true, err
	}
	if err := tx.Commit().Error; err != nil {
		return v, true, err
	}
	v.IssueStatus = status
	s.Conversations.NotifyConversation(ctx, v.ID)
	return v, true, nil
}

func (s *Service) SetClosed(ctx context.Context, u sdk.User, id int64, closed bool) (sdk.IssueDetail, error) {
	record, _, err := s.lookup(ctx, s.DB, u, nil, id)
	if err != nil {
		return sdk.IssueDetail{}, err
	}
	if _, _, err = s.SetConversationClosed(ctx, u, record.ConversationID, closed); err != nil {
		return sdk.IssueDetail{}, err
	}
	return s.Get(ctx, u, nil, id)
}

func (s *Service) Delete(ctx context.Context, u sdk.User, id int64, recursive bool) error {
	record, _, err := s.lookup(ctx, s.DB, u, nil, id)
	if err != nil {
		return err
	}
	return s.DeleteConversation(ctx, u, record.ConversationID, recursive)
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
	for _, v := range nodes {
		if v.IssueID == 0 {
			continue
		}
		if _, err := database.Exec(ctx, tx, "UPDATE issues SET parent_issue_id=NULL WHERE parent_issue_id=?", v.IssueID); err != nil {
			return err
		}
		for _, query := range []string{
			"DELETE FROM issue_update_messages WHERE update_id IN (SELECT update_id FROM issue_updates WHERE issue_id=?)",
			"DELETE FROM issue_updates WHERE issue_id=?",
			"DELETE FROM issue_versions WHERE issue_id=?",
			"DELETE FROM issues WHERE issue_id=?",
		} {
			if _, err := database.Exec(ctx, tx, query, v.IssueID); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	s.Conversations.FinishDelete(ctx, nodes)
	return nil
}

func (s *Service) lookup(ctx context.Context, db *gorm.DB, u sdk.User, source *run.AgentSource, id int64) (record database.Issue, v sdk.Conversation, err error) {
	err = notFound(db.WithContext(ctx).Take(&record, "issue_id=? AND workspace_id=?", id, workspace.ID(ctx)).Error)
	if err != nil {
		return
	}
	if source != nil {
		principal, e := s.Runs.AccessForRequestIn(ctx, db, access.Credential(ctx))
		if e != nil || principal.Preparing || principal.Claims.ConversationID != record.ConversationID || principal.Claims.AgentID != source.AgentID {
			return record, v, run.ErrAccess
		}
	}
	v, err = s.Conversations.LookupConversation(ctx, db, u, record.ConversationID)
	return
}

func view(r database.Issue, title string) sdk.Issue {
	out := sdk.Issue{WorkspaceID: r.WorkspaceID, ID: r.IssueID, ConversationID: r.ConversationID, Title: title, Status: r.Status, Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	if r.ParentIssueID != nil {
		out.ParentID = *r.ParentIssueID
	}
	return out
}

func versionView(r database.IssueVersion) (out sdk.IssueVersion, err error) {
	out = sdk.IssueVersion{WorkspaceID: r.WorkspaceID, Version: r.Version, Body: string(r.Body), AuthorUserID: r.AuthorUserID, AuthorAgentID: r.AuthorAgentID, CreatedAt: r.CreatedAt}
	err = json.Unmarshal([]byte(r.MessageIDs), &out.MessageIDs)
	return
}

func (s *Service) Get(ctx context.Context, u sdk.User, source *run.AgentSource, id int64) (sdk.IssueDetail, error) {
	r, v, err := s.lookup(ctx, s.DB, u, source, id)
	if err != nil {
		return sdk.IssueDetail{}, err
	}
	body, err := versionAt(ctx, s.DB, id, r.Version)
	return sdk.IssueDetail{Issue: view(r, v.Title), Body: body}, err
}

func (s *Service) List(ctx context.Context, u sdk.User, parent, before int64) (sdk.IssuePage, error) {
	page := sdk.IssuePage{Items: []sdk.Issue{}}
	q := s.DB.WithContext(ctx).Table("issues i").Select("i.*, c.title").Joins("JOIN conversations c ON c.id=i.conversation_id").Where("i.workspace_id=?", workspace.ID(ctx))
	if !u.IsAdmin() {
		q = q.Where("(c.user_id=? OR c.created_by=?)", u.ID, u.ID)
	}
	if parent != 0 {
		if _, _, err := s.lookup(ctx, s.DB, u, nil, parent); err != nil {
			return page, err
		}
		q = q.Where("i.parent_issue_id=?", parent)
	}
	if before != 0 {
		q = q.Where("i.issue_id<?", before)
	}
	var rows []struct {
		database.Issue
		Title string
	}
	if err := q.Order("i.issue_id DESC").Limit(pageSize + 1).Scan(&rows).Error; err != nil {
		return page, err
	}
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		page.NextCursor = rows[pageSize-1].IssueID
	}
	for _, row := range rows {
		page.Items = append(page.Items, view(row.Issue, row.Title))
	}
	return page, nil
}

func versionAt(ctx context.Context, db *gorm.DB, id, version int64) (sdk.IssueVersion, error) {
	var r database.IssueVersion
	if err := db.WithContext(ctx).Take(&r, "issue_id=? AND version=?", id, version).Error; err != nil {
		return sdk.IssueVersion{}, notFound(err)
	}
	return versionView(r)
}

func (s *Service) GetVersion(ctx context.Context, u sdk.User, source *run.AgentSource, id, version int64) (sdk.IssueVersion, error) {
	if _, _, err := s.lookup(ctx, s.DB, u, source, id); err != nil {
		return sdk.IssueVersion{}, err
	}
	return versionAt(ctx, s.DB, id, version)
}

func (s *Service) ListVersions(ctx context.Context, u sdk.User, source *run.AgentSource, id, before int64) (sdk.IssueVersionPage, error) {
	page := sdk.IssueVersionPage{Items: []sdk.IssueVersionSummary{}}
	if _, _, err := s.lookup(ctx, s.DB, u, source, id); err != nil {
		return page, err
	}
	q := s.DB.WithContext(ctx).Table("issue_versions").Select("version, author_user_id, author_agent_id, created_at").Where("issue_id=?", id)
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

func (s *Service) EditBody(ctx context.Context, u sdk.User, source *run.AgentSource, id int64, req sdk.IssueBodyRequest) (sdk.IssueVersion, error) {
	if req.BaseVersion < 1 {
		return sdk.IssueVersion{}, fmt.Errorf("base_version 须为正整数")
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.IssueVersion{}, err
	}
	defer tx.Rollback()
	record, v, err := s.lookup(ctx, tx, u, source, id)
	if err != nil {
		return sdk.IssueVersion{}, err
	}
	old, err := versionAt(ctx, tx, id, record.Version)
	if err != nil {
		return sdk.IssueVersion{}, err
	}
	if old.Body == req.Body {
		return old, nil
	}
	if record.Version != req.BaseVersion {
		return sdk.IssueVersion{}, ErrConflict
	}
	ids, err := sourceIDs(ctx, tx, v.ID, req.MessageIDs)
	if err != nil {
		return sdk.IssueVersion{}, err
	}
	raw, _ := json.Marshal(ids)
	version := database.IssueVersion{WorkspaceID: workspace.ID(ctx), IssueID: id, Version: record.Version + 1, Body: database.Text(req.Body), CreatedAt: s.Now().Unix(), MessageIDs: database.Text(raw)}
	if source != nil {
		version.AuthorAgentID = source.AgentID
	} else {
		version.AuthorUserID = u.ID
	}
	if err := tx.Create(&version).Error; err != nil {
		return sdk.IssueVersion{}, err
	}
	if err := tx.Model(&database.Issue{}).Where("issue_id=?", id).Updates(map[string]any{"version": version.Version, "updated_at": version.CreatedAt}).Error; err != nil {
		return sdk.IssueVersion{}, err
	}
	if err := tx.Commit().Error; err != nil {
		return sdk.IssueVersion{}, err
	}
	s.Conversations.NotifyConversation(ctx, v.ID)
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
	if err := tx.WithContext(ctx).Table("messages").Where("conversation_id=? AND id IN ?", conv, unique).Count(&count).Error; err != nil {
		return nil, err
	}
	if count != int64(len(unique)) {
		return nil, database.ErrNotFound
	}
	return unique, nil
}

func (s *Service) ForConversation(ctx context.Context, u sdk.User, source *run.AgentSource, id string) (sdk.IssueDetail, error) {
	v, err := s.Conversations.LookupConversation(ctx, s.DB, u, id)
	if err != nil {
		return sdk.IssueDetail{}, err
	}
	if v.IssueID == 0 {
		return sdk.IssueDetail{}, database.ErrNotFound
	}
	return s.Get(ctx, u, source, v.IssueID)
}

func (s *Service) Messages(ctx context.Context, u sdk.User, source *run.AgentSource, id int64) ([]sdk.IssueUpdateSource, error) {
	_, v, err := s.lookup(ctx, s.DB, u, source, id)
	if err != nil {
		return nil, err
	}
	out := []sdk.IssueUpdateSource{}
	err = s.DB.WithContext(ctx).Table("messages m").
		Select(`m.id AS message_id,substr(m.content,1,240) AS preview,
 CASE m.author_role WHEN 'agent' THEN COALESCE(a.name,'') WHEN 'child_conversation' THEN COALESCE(child.title,'') ELSE COALESCE(u.name,'') END AS author_name`).
		Joins("LEFT JOIN agent_versions a ON a.id=m.author_agent_version_id").
		Joins("LEFT JOIN conversations child ON child.id=m.author_conversation_id").
		Joins("LEFT JOIN users u ON u.id=m.author_user_id").
		Where("m.conversation_id=?", v.ID).Order("m.seq DESC").Limit(30).Scan(&out).Error
	return out, err
}
