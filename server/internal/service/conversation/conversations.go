package conversation

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	runservice "github.com/memory-co/agentuse/server/internal/service/run"
)

func (s *Service) insertMessage(ctx context.Context, tx *gorm.DB, conversationID, role string, content string, now int64) (sdk.Message, error) {
	seq, err := nextMessageSeq(tx, conversationID)
	if err != nil {
		return sdk.Message{}, err
	}
	id := uuid.NewString()
	err = tx.Create(&models.Message{WorkspaceID: workspace.ID(ctx), ID: id, Seq: seq, ConversationID: conversationID, AuthorRole: role, Content: models.Text(content), CreatedAt: now}).Error
	if err != nil {
		return sdk.Message{}, err
	}
	return sdk.Message{Source: "text", WorkspaceID: workspace.ID(ctx), ID: id, Seq: seq, ConversationID: conversationID, AuthorRole: role, Content: content, CreatedAt: now, ToAgentIDs: []string{}, ToUserIDs: []string{}, Attachments: []sdk.Attachment{}}, nil
}

func (s *Service) LookupConversation(ctx context.Context, q *gorm.DB, u sdk.User, id string) (sdk.Conversation, error) {
	return s.lookupConversation(ctx, q, u, id, false)
}

func (s *Service) lookupConversation(ctx context.Context, q *gorm.DB, u sdk.User, id string, requireMember bool) (sdk.Conversation, error) {
	var row sdk.Conversation
	query := conversationQuery(ctx, q).Where("conversations.id=?", id)
	if requireMember && !u.IsAdmin() {
		query = query.Where(database.ConversationMembership, u.ID)
	}
	err := query.Take(&row).Error
	return row, database.RecordError(err)
}

func (s *Service) GetConversation(ctx context.Context, u sdk.User, id string) (sdk.Conversation, error) {
	return s.LookupConversation(ctx, s.DB, u, id)
}

// ListConversations lists visible top-level conversations.
func (s *Service) ListConversations(ctx context.Context, u sdk.User, limit int) ([]sdk.Conversation, error) {
	q := conversationQuery(ctx, s.DB).Where("parent_conversation_id IS NULL")
	return listConversations(q, limit)
}

// ListChildren lists only direct children of an existing, authorized parent.
func (s *Service) ListChildren(ctx context.Context, u sdk.User, parent string, limit int) ([]sdk.Conversation, error) {
	if _, err := s.GetConversation(ctx, u, parent); err != nil {
		return nil, err
	}
	q := conversationQuery(ctx, s.DB).Where("parent_conversation_id=?", parent)
	return listConversations(q, limit)
}

func listConversations(q *gorm.DB, limit int) ([]sdk.Conversation, error) {
	var out []sdk.Conversation
	err := q.Order("conversations.updated_at DESC, conversations.id DESC").Limit(limit).Find(&out).Error
	return out, err
}

func (s *Service) DeleteConversation(ctx context.Context, u sdk.User, id string) error {
	return s.deleteConversation(ctx, u, id, false)
}

func (s *Service) DeleteTree(ctx context.Context, u sdk.User, id string) error {
	return s.deleteConversation(ctx, u, id, true)
}

func (s *Service) deleteConversation(ctx context.Context, u sdk.User, id string, recursive bool) error {
	if s.IssueLifecycle != nil {
		return s.IssueLifecycle.DeleteConversation(ctx, u, id, recursive)
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	nodes, err := s.DeleteConversationIn(ctx, tx, u, id, recursive)
	if err != nil {
		return err
	}
	if err = tx.Commit().Error; err != nil {
		return err
	}
	s.FinishDelete(ctx, nodes)
	return nil
}

type DeletedConversations struct {
	Conversations []sdk.Conversation
	memberIDs     []string
}

func (s *Service) DeleteConversationIn(ctx context.Context, tx *gorm.DB, u sdk.User, id string, recursive bool) (*DeletedConversations, error) {
	root, err := s.LookupConversation(ctx, tx, u, id)
	if err != nil {
		return nil, err
	}
	if !CanManage(u, root) {
		return nil, ErrConversationOwner
	}
	var children []sdk.Conversation
	if err = conversationQuery(ctx, tx).Where("parent_conversation_id=?", id).Find(&children).Error; err != nil {
		return nil, err
	}
	if len(children) > 0 && !recursive {
		return nil, ErrConversationChildren
	}
	nodes := append(children, root)
	for _, v := range nodes {
		if _, err = s.LookupConversation(ctx, tx, u, v.ID); err != nil {
			return nil, err
		}
		if v.Status == sdk.ConversationRunning || v.Status == sdk.ConversationWaiting || v.Status == sdk.ConversationPending {
			return nil, ErrConversationBusy
		}
		if v.ParentConversationID != "" && v.ParentConversationID != root.ID {
			var pending int64
			if err = pendingParentRounds(tx).Where("r.conversation_id=?", v.ID).Count(&pending).Error; err != nil {
				return nil, err
			}
			if pending > 0 {
				return nil, ErrConversationBusy
			}
		}
	}
	memberIDs, err := conversationMemberIDs(ctx, tx, root)
	if err != nil {
		return nil, err
	}
	if root.ParentConversationID == "" {
		if err = s.InboxService.RemoveResource(ctx, tx, inboxRef(root.ID)); err != nil {
			return nil, err
		}
		if err = tx.Delete(&models.ConversationMember{}, "workspace_id=? AND conversation_id=?", root.WorkspaceID, root.ID).Error; err != nil {
			return nil, err
		}
	} else if err = s.InboxService.RemoveSource(ctx, tx, inboxRef(root.ParentConversationID), inboxRef(root.ID)); err != nil {
		return nil, err
	}
	for _, v := range nodes {
		if err = s.deleteConversationContents(ctx, tx, v.ID); err != nil {
			return nil, err
		}
		if err = tx.Delete(&models.Conversation{}, "id=? AND workspace_id=?", v.ID, v.WorkspaceID).Error; err != nil {
			return nil, err
		}
	}
	return &DeletedConversations{Conversations: nodes, memberIDs: memberIDs}, nil
}

func (s *Service) FinishDelete(ctx context.Context, deleted *DeletedConversations) {
	for _, v := range deleted.Conversations {
		s.Changes.Publish(conversationChange(v, "conversations", false), deleted.memberIDs...)
	}
}

func (s *Service) Messages(ctx context.Context, conversationID string) ([]sdk.Message, error) {
	return s.messages(ctx, s.DB, conversationID)
}

func (s *Service) messages(ctx context.Context, q *gorm.DB, conversationID string) ([]sdk.Message, error) {
	return readMessages(messageQuery(ctx, q, conversationID))
}

func (s *Service) ProjectStatus(ctx context.Context, tx *gorm.DB, conversation string, now int64) error {
	runs := func(status string) *gorm.DB {
		return tx.Model(&models.Run{}).Select("1").Where("conversation_id=? AND status=?", conversation, status)
	}
	status := gorm.Expr(`CASE
		WHEN EXISTS (?) OR EXISTS (?) THEN 'waiting'
		WHEN EXISTS (?) THEN 'running'
		WHEN EXISTS (?) THEN 'pending'
		WHEN status='resolved' THEN 'resolved' ELSE 'idle' END`,
		runs("waiting"), pendingQuestions(tx, conversation), runs("running"), pendingMessageTargets(tx, conversation))
	err := tx.Model(&models.Conversation{}).Where("id=?", conversation).Updates(map[string]any{"status": status, "updated_at": now}).Error
	if err != nil {
		return err
	}
	return s.finishRound(ctx, tx, conversation, now)
}

func (s *Service) createConversation(ctx context.Context, u sdk.User, parent, title, input string, toAgentIDs, toUserIDs []string, mode string, executor int, source *runservice.AgentSource) (sdk.Conversation, *sdk.Reply, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Conversation{}, nil, err
	}
	defer tx.Rollback()
	v, reply, err := s.CreateConversationIn(ctx, tx, u, parent, title, input, toAgentIDs, toUserIDs, mode, executor, source)
	if err != nil {
		return v, reply, err
	}
	return v, reply, tx.Commit().Error
}

func (s *Service) CreateConversationIn(ctx context.Context, tx *gorm.DB, u sdk.User, parent, title, input string, toAgentIDs, toUserIDs []string, mode string, executor int, source *runservice.AgentSource) (sdk.Conversation, *sdk.Reply, error) {
	var err error
	if mode == "" {
		mode = sdk.ConversationModeSingle
	}
	if mode != sdk.ConversationModeSingle && mode != sdk.ConversationModeCollaborative {
		return sdk.Conversation{}, nil, fmt.Errorf("mode must be single or collaborative")
	}
	v := sdk.Conversation{WorkspaceID: workspace.ID(ctx), Mode: mode, ID: uuid.NewString(), UserID: u.ID, CreatedBy: u.ID, Title: title, Status: sdk.ConversationIdle, CreatedAt: s.Now().Unix(), UpdatedAt: s.Now().Unix()}
	if source != nil {
		if err := s.checkExecutionCredential(ctx, tx); err != nil {
			return v, nil, err
		}
		if parent == "" || parent != source.ConversationID || source.User.ID != u.ID {
			return v, nil, ErrConversationScope
		}
		p, err := s.LookupConversation(ctx, tx, u, parent)
		if err != nil {
			return v, nil, err
		}
		if p.ParentConversationID != "" || p.Mode != sdk.ConversationModeCollaborative || mode != sdk.ConversationModeSingle {
			return v, nil, ErrConversationScope
		}
		v.UserID = p.UserID
		v.ParentConversationID = p.ID
		v.ParentAgentID = source.AgentID
		if len(toAgentIDs) != 0 {
			return v, nil, fmt.Errorf("child recipients are set by the selected executor")
		}
		if err := s.bindChildExecutor(ctx, tx, p, v, *source, executor); err != nil {
			return v, nil, err
		}
		if input != "" {
			toAgentIDs = []string{source.AgentID}
		}
	} else if parent != "" || executor != 0 {
		return v, nil, ErrConversationScope
	}
	if err = tx.Create(&models.Conversation{WorkspaceID: workspace.ID(ctx), ID: v.ID, UserID: v.UserID, CreatedBy: v.CreatedBy,
		ParentConversationID: optionalID(v.ParentConversationID), ParentAgentID: optionalID(v.ParentAgentID),
		Mode: mode, Title: models.Text(title), Status: "idle", CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}).Error; err != nil {
		return v, nil, err
	}
	if v.ParentConversationID == "" {
		if err := s.addMember(ctx, tx, v, v.UserID, "owner"); err != nil {
			return v, nil, err
		}
	}
	if input == "" && (len(toAgentIDs) > 0 || len(toUserIDs) > 0) {
		return v, nil, fmt.Errorf("message required when recipients are specified")
	}
	var reply *sdk.Reply
	if input != "" {
		r, e := s.sendMessageTx(ctx, tx, u, v, sdk.MessageRequest{Prompt: input, ToAgentIDs: toAgentIDs, ToUserIDs: toUserIDs}, source, messageOrigin{})
		if e != nil {
			return v, nil, e
		}
		reply = &r
		v, e = s.LookupConversation(ctx, tx, u, v.ID)
		if e != nil {
			return v, nil, e
		}
	}
	return v, reply, nil
}

// CheckAgentAccess confines a verified execution to its own metadata and direct children.
func (s *Service) CheckAgentAccess(ctx context.Context, source runservice.AgentSource, target string, write bool) error {
	return s.checkAgentAccessIn(ctx, s.DB, source, target, write)
}

func (s *Service) checkAgentAccessIn(ctx context.Context, q *gorm.DB, source runservice.AgentSource, target string, write bool) error {
	if err := s.checkExecutionCredential(ctx, q); err != nil {
		return err
	}
	from, err := s.LookupConversation(ctx, q, source.User, source.ConversationID)
	if err != nil {
		return err
	}
	if target == from.ID && !write {
		return nil
	}
	if from.ParentConversationID != "" || from.Mode != sdk.ConversationModeCollaborative {
		return ErrConversationScope
	}
	dest, err := s.LookupConversation(ctx, q, source.User, target)
	if err != nil {
		return err
	}
	if dest.ParentConversationID != from.ID || (write && dest.ParentAgentID != source.AgentID) {
		return ErrConversationScope
	}
	return nil
}

func (s *Service) SendAgentMessage(ctx context.Context, source runservice.AgentSource, target, input string, agents, users, attachments []string, replyTo string) (sdk.Reply, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Reply{}, err
	}
	defer tx.Rollback()
	if err = s.checkAgentAccessIn(ctx, tx, source, target, true); err != nil {
		return sdk.Reply{}, err
	}
	v, err := s.LookupConversation(ctx, tx, source.User, target)
	if err != nil {
		return sdk.Reply{}, err
	}
	r, err := s.sendMessageTx(ctx, tx, source.User, v, sdk.MessageRequest{
		Prompt: input, ToAgentIDs: agents, ToUserIDs: users, AttachmentIDs: attachments, ReplyToMessageID: replyTo,
	}, &source, messageOrigin{})
	if err != nil {
		return r, err
	}
	if err = tx.Commit().Error; err != nil {
		return r, err
	}
	s.NotifyConversation(ctx, target)
	s.Notifier.KickAll()
	return r, nil
}

func (s *Service) setAgentAuthor(ctx context.Context, tx *gorm.DB, m *sdk.Message, source *runservice.AgentSource) error {
	if err := tx.Model(&models.Message{}).Where("id=?", m.ID).Updates(map[string]any{
		"author_role": "agent", "author_user_id": nil, "author_agent_id": source.AgentID, "author_agent_version_id": source.AgentVersionID,
	}).Error; err != nil {
		return err
	}
	m.AuthorRole = sdk.RoleAgentMsg
	m.AuthorUserID = ""
	m.AuthorAgentID = source.AgentID
	m.AuthorAgentVersionID = source.AgentVersionID
	return tx.Model(&models.AgentVersion{}).Select("name").Where("id=? AND agent_id=?", source.AgentVersionID, source.AgentID).Row().Scan(&m.AuthorName)
}

func (s *Service) sendMessage(ctx context.Context, u sdk.User, conversation string, req sdk.MessageRequest) (sdk.Reply, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Reply{}, err
	}
	defer tx.Rollback()
	ss, err := s.lookupConversation(ctx, tx, u, conversation, true)
	if err != nil {
		return sdk.Reply{}, err
	}
	out, err := s.sendMessageTx(ctx, tx, u, ss, req, nil, messageOrigin{})
	if err != nil {
		return out, err
	}
	return out, tx.Commit().Error
}

// Origin is trusted metadata supplied by the service, never by a message request.
type messageOrigin struct {
	itemComment              bool
	voiceCallID, voiceItemID string
}

func (s *Service) sendMessageTx(ctx context.Context, tx *gorm.DB, u sdk.User, ss sdk.Conversation, req sdk.MessageRequest, source *runservice.AgentSource, origin messageOrigin) (sdk.Reply, error) {
	itemComment := origin.itemComment
	input, attachmentIDs, replyToMessageID := req.Prompt, req.AttachmentIDs, req.ReplyToMessageID
	if !utf8.ValidString(input) || (strings.TrimSpace(input) == "" && len(attachmentIDs) == 0) {
		return sdk.Reply{}, fmt.Errorf("message text or attachments required")
	}
	if replyToMessageID != "" {
		if uuid.Validate(replyToMessageID) != nil {
			return sdk.Reply{}, fmt.Errorf("invalid reply_to_message_id")
		}
		var reply models.Message
		if err := tx.Select("id").Take(&reply, "id=? AND conversation_id=?", replyToMessageID, ss.ID).Error; err != nil {
			return sdk.Reply{}, database.RecordError(err)
		}
	}
	toAgentIDs, err := recipientIDs(req.ToAgentIDs)
	if err != nil {
		return sdk.Reply{}, err
	}
	if len(toAgentIDs) > 0 && source == nil && !itemComment && !CanManage(u, ss) {
		return sdk.Reply{}, ErrConversationOwner
	}
	if len(toAgentIDs) > 0 && ss.IssueStatus == "closed" {
		return sdk.Reply{}, fmt.Errorf("%w: 请先重开条目再派发工作", ErrConversationState)
	}
	if req.CreateItem {
		if source != nil || itemComment || len(toAgentIDs) != 1 {
			return sdk.Reply{}, fmt.Errorf("创建条目需要用户指定一个智能体")
		}
		if ss.IssueID != 0 {
			return sdk.Reply{}, fmt.Errorf("%w: 会话已绑定条目", ErrConversationState)
		}
	}
	toUserIDs, err := recipientIDs(req.ToUserIDs)
	if err != nil {
		return sdk.Reply{}, err
	}
	for _, id := range toUserIDs {
		var recipient sdk.User
		err := database.RecordError(database.WorkspaceUsers(ctx, tx).Where("u.id=?", id).Take(&recipient).Error)
		if err != nil {
			return sdk.Reply{}, err
		}
		if _, err = s.lookupConversation(ctx, tx, recipient, ss.ID, true); err != nil {
			return sdk.Reply{}, err
		}
	}
	files, err := s.messageAttachments(ctx, tx, ss.ID, attachmentIDs)
	if err != nil {
		return sdk.Reply{}, err
	}

	m, err := s.insertMessage(ctx, tx, ss.ID, sdk.RoleUserMsg, input, s.Now().Unix())
	if err != nil {
		return sdk.Reply{}, err
	}
	agentJSON, _ := json.Marshal(toAgentIDs)
	userJSON, _ := json.Marshal(toUserIDs)
	fields := map[string]any{
		"author_user_id": u.ID, "to_agent_ids": string(agentJSON), "to_user_ids": string(userJSON),
		"attachments": string(mustAttachmentJSON(files)), "reply_to_message_id": optionalID(replyToMessageID),
	}
	if origin.voiceCallID != "" {
		m.Source, m.VoiceCallID, m.VoiceItemID = "voice", origin.voiceCallID, origin.voiceItemID
		if len(toAgentIDs) > 0 {
			m.Source = "voice_task"
		}
		fields["source"], fields["voice_call_id"], fields["voice_item_id"] = m.Source, m.VoiceCallID, m.VoiceItemID
	}
	if err = tx.Model(&models.Message{}).Where("id=?", m.ID).Updates(fields).Error; err != nil {
		return sdk.Reply{}, err
	}
	m.AuthorUserID, m.ToAgentIDs, m.ToUserIDs, m.Attachments = u.ID, toAgentIDs, toUserIDs, files
	m.AuthorName, m.ReplyToMessageID = u.Name, replyToMessageID
	privateOwner := ss.UserID
	if itemComment && u.ID != ss.UserID {
		privateOwner = ""
	}
	if err = s.setMessageTargets(ctx, tx, ss, privateOwner, m.ID, toAgentIDs, req.CreateItem); err != nil {
		return sdk.Reply{}, err
	}
	title := []rune(strings.TrimSpace(input))
	if len(title) == 0 && len(files) > 0 {
		title = []rune(files[0].Filename)
	}
	if len(title) > 50 {
		title = title[:50]
	}
	if ss.Title == "" {
		if err = tx.Model(&models.Conversation{}).Where("id=?", ss.ID).Update("title", string(title)).Error; err != nil {
			return sdk.Reply{}, err
		}
	}
	out := sdk.Reply{Message: &m, Runs: []sdk.Run{}, RunInputs: []sdk.RunInput{}}
	if len(toAgentIDs) > 0 {
		if out.Round, err = s.startRound(ctx, tx, ss.ID, m.Seq); err != nil {
			return sdk.Reply{}, err
		}
		if source != nil && source.RunID != "" && ss.ParentConversationID == source.ConversationID {
			delegation := models.ConversationRunDelegation{WorkspaceID: ss.WorkspaceID, ParentConversationID: source.ConversationID,
				ParentRunID: source.RunID, ChildConversationID: ss.ID, ChildRoundSeq: out.Round.Seq}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&delegation).Error; err != nil {
				return sdk.Reply{}, err
			}
		}
	}
	if err = s.ProjectStatus(ctx, tx, ss.ID, s.Now().Unix()); err != nil {
		return sdk.Reply{}, err
	}
	if source != nil {
		if err := s.setAgentAuthor(ctx, tx, &m, source); err != nil {
			return sdk.Reply{}, err
		}
	}
	// The native handoff is an execution input. Only utterances and Run
	// results should generate activity notifications.
	if m.Source == "voice_task" {
		return out, nil
	}
	if err := s.recordInboxMessage(ctx, tx, ss, m); err != nil {
		return sdk.Reply{}, err
	}
	return out, nil
}

// deleteConversationContents coordinates each owner's cleanup in one transaction.
func (s *Service) deleteConversationContents(ctx context.Context, tx *gorm.DB, id string) error {
	if err := s.RunService.DeleteConversationExecution(ctx, tx, id); err != nil {
		return err
	}
	if err := s.AssetReferences.RemoveConversationAssets(ctx, tx, id); err != nil {
		return err
	}
	if err := conversationFileScope(ctx, id).Clear(ctx, tx); err != nil {
		return err
	}
	if err := tx.Delete(&models.ConversationRunDelegation{}, "parent_conversation_id=?", id).Error; err != nil {
		return err
	}
	if err := tx.Delete(&models.ConversationRound{}, "conversation_id=?", id).Error; err != nil {
		return err
	}
	if err := tx.Delete(&models.ConversationAgentBinding{}, "conversation_id=?", id).Error; err != nil {
		return err
	}
	return tx.Delete(&models.Message{}, "conversation_id=?", id).Error
}

// recipientIDs preserves the explicit recipient order and stores omitted arrays as [].
func recipientIDs(ids []string) ([]string, error) {
	out := []string{}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || strings.TrimSpace(id) != id {
			return nil, fmt.Errorf("收件人 ID 必须是非空且无首尾空格的字符串")
		}
		if !seen[id] {
			out = append(out, id)
			seen[id] = true
		}
	}
	return out, nil
}
