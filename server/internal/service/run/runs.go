package run

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/file"
	"github.com/memory-co/agentuse/server/internal/service/nodequery"
)

func runView(row models.Run, summary bool) (agentuse.Run, error) {
	r := agentuse.Run{WorkspaceID: row.Namespace, ID: row.ID, ConversationID: row.ConversationID,
		FirstMessageID: row.FirstMessageID, AgentID: row.AgentID, AgentVersionID: row.AgentVersionID,
		DeviceID: row.DeviceID, SessionID: row.SessionID, Harness: row.Harness, HarnessRevision: string(row.HarnessRevision),
		Status: row.Status, ResultMessageID: row.ResultMessageID, Output: string(row.Output), Error: string(row.Error), CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
	if row.Result != nil {
		data := json.RawMessage(*row.Result)
		var facts struct {
			Model *string            `json:"model"`
			Usage *agentuse.RunUsage `json:"usage"`
		}
		if err := json.Unmarshal(data, &facts); err != nil {
			return r, err
		}
		r.Model, r.Usage = facts.Model, facts.Usage
		if !summary {
			r.Result = data
		}
	}
	return r, nil
}

func readRun(q *gorm.DB) (agentuse.Run, error) {
	var row models.Run
	if err := q.Omit("AccessTokenHash", "AccessExpiresAt").Take(&row).Error; err != nil {
		return agentuse.Run{}, database.RecordError(err)
	}
	return runView(row, false)
}

func (s *Service) GetRun(ctx context.Context, u agentuse.User, conversation, id string) (agentuse.Run, error) {
	if _, err := s.ConversationService.GetConversation(ctx, u, conversation); err != nil {
		return agentuse.Run{}, err
	}
	return s.RunIn(ctx, s.DB, conversation, id)
}

func (s *Service) runForControl(ctx context.Context, user agentuse.User, conversationID, id string) (agentuse.Run, error) {
	conversation, err := s.ConversationService.GetConversation(ctx, user, conversationID)
	if err != nil {
		return agentuse.Run{}, err
	}
	if !user.IsAdmin() && user.ID != conversation.UserID {
		return agentuse.Run{}, ErrAccess
	}
	return s.RunIn(ctx, s.DB, conversationID, id)
}

func (s *Service) RunIn(ctx context.Context, q *gorm.DB, conversation, id string) (agentuse.Run, error) {
	return readRun(q.WithContext(ctx).Where("namespace=? AND conversation_id=? AND id=?", workspace.ID(ctx), conversation, id))
}

// ExecutionSource verifies Client identity against actual accepted execution facts.
// Its run/session references authenticate this request; conversation lineage only
// stores the stable Agent and conversation, not this execution's identity.
func (s *Service) ExecutionSource(ctx context.Context, device, conversation, agent, session, run string) (AgentSource, error) {
	out := AgentSource{}
	if uuid.Validate(run) != nil || conversation == "" || agent == "" || session == "" {
		return out, ErrExecutionSource
	}
	r, err := readRun(s.DB.WithContext(ctx).Where("namespace=? AND id=? AND device_id=?", workspace.ID(ctx), run, device).
		Where("conversation_id=? AND agent_id=? AND session_id=?", conversation, agent, session))
	if err != nil {
		return out, err
	}
	var owner string
	if err := nodequery.Registered(s.DB.WithContext(ctx)).Select("owner").Where("client_id=? AND namespace=?", device, workspace.ID(ctx)).Row().Scan(&owner); err != nil {
		return out, err
	}
	return AgentSource{DeviceID: device, DeviceUserID: owner, ConversationID: r.ConversationID, AgentID: r.AgentID, AgentVersionID: r.AgentVersionID, SessionID: r.SessionID, RunID: r.ID}, nil
}

func (s *Service) Runs(ctx context.Context, conversation string) ([]agentuse.Run, error) {
	return s.RunsIn(ctx, s.DB, conversation)
}

func (s *Service) RunsIn(ctx context.Context, q *gorm.DB, conversation string) ([]agentuse.Run, error) {
	return s.readRuns(ctx, q, conversation, false)
}

func (s *Service) RunSummariesIn(ctx context.Context, q *gorm.DB, conversation string) ([]agentuse.Run, error) {
	return s.readRuns(ctx, q, conversation, true)
}

func (s *Service) readRuns(ctx context.Context, q *gorm.DB, conversation string, summary bool) ([]agentuse.Run, error) {
	query := q.WithContext(ctx).Where("namespace=? AND conversation_id=?", workspace.ID(ctx), conversation).Order("created_at,id")
	if summary {
		query = query.Select(`id,conversation_id,first_message_id,agent_id,agent_version_id,device_id,session_id,harness,harness_revision,
 status,result_message_id,created_at,updated_at,namespace,` + database.RunResultSummary(q) + " AS result")
	} else {
		query = query.Omit("AccessTokenHash", "AccessExpiresAt")
	}
	var rows []models.Run
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]agentuse.Run, len(rows))
	for i, row := range rows {
		r, err := runView(row, summary)
		if err != nil {
			return nil, err
		}
		out[i] = r
	}
	return out, nil
}

// MessageTarget contains transport metadata embedded in an existing message.
// It has no execution state or identity; only accepted events create RunInputs.
type MessageTarget struct {
	CreateItem     bool                          `json:"create_item,omitempty"`
	AccessClaims   *access.Claims                `json:"access_claims,omitempty"`
	AccessLimit    int64                         `json:"access_limit,omitempty"`
	MessageID      string                        `json:"-"`
	ConversationID string                        `json:"-"`
	AgentID        string                        `json:"-"`
	Content        string                        `json:"-"`
	AgentVersionID string                        `json:"agent_version_id"`
	DeviceID       string                        `json:"device_id"`
	Harness        string                        `json:"harness"`
	Model          string                        `json:"model,omitempty"`
	Dispatch       *protocol.ConversationMessage `json:"dispatch,omitempty"`
	Error          *agentuse.MessageError        `json:"error,omitempty"`
}

func readTarget(q *gorm.DB, tq database.TargetQuery) (MessageTarget, error) {
	var row struct {
		CreateItem                                                                            bool
		MessageID, ConversationID, AgentID, AgentVersionID, DeviceID, Harness, Model, Content string
		Dispatch                                                                              *protocol.ConversationMessage `gorm:"serializer:json"`
		Receipt                                                                               *agentuse.MessageError        `gorm:"serializer:json"`
	}
	if err := q.Table(tq.From).Select(tq.Columns()).Take(&row).Error; err != nil {
		return MessageTarget{}, database.RecordError(err)
	}
	return MessageTarget{CreateItem: row.CreateItem, MessageID: row.MessageID, ConversationID: row.ConversationID, AgentID: row.AgentID,
		AgentVersionID: row.AgentVersionID, DeviceID: row.DeviceID, Harness: row.Harness, Model: row.Model,
		Content: row.Content, Dispatch: row.Dispatch, Error: row.Receipt}, nil
}

func dispatched(q *gorm.DB, tq database.TargetQuery, message, agent, device string) *gorm.DB {
	return q.Where("m.id=?", message).Where(tq.ForAgent(agent)).Where(tq.ForDevice(device)).Where(tq.Dispatched)
}

func (s *Service) DispatchedTarget(ctx context.Context, q *gorm.DB, device, conversation, message, agent string) (MessageTarget, error) {
	tq := database.MessageTargets(s.DB, "m", "t")

	return readTarget(dispatched(q.WithContext(ctx), tq, message, agent, device).Where("m.conversation_id=?", conversation), tq)
}

func (s *Service) RunInputsIn(ctx context.Context, q *gorm.DB, conversation string) ([]agentuse.RunInput, error) {
	return s.readRunInputs(ctx, q, conversation, "")
}

func (s *Service) InputsForRun(ctx context.Context, q *gorm.DB, conversation, runID string) ([]agentuse.RunInput, error) {
	return s.readRunInputs(ctx, q, conversation, runID)
}

func (s *Service) readRunInputs(ctx context.Context, q *gorm.DB, conversation, runID string) ([]agentuse.RunInput, error) {
	query := q.WithContext(ctx).Table("v2_run_inputs i").Select("i.run_id,i.input_id,i.message_id,i.created_at").
		Joins("JOIN v2_runs r ON r.id=i.run_id").Joins("JOIN v2_messages m ON m.id=i.message_id").Where("r.conversation_id=?", conversation)
	if runID != "" {
		query = query.Where("i.run_id=?", runID)
	}
	var out []agentuse.RunInput
	err := query.Order("m.seq,r.agent_id").Find(&out).Error
	return out, err
}

func (s *Service) RunInputs(ctx context.Context, conversation string) ([]agentuse.RunInput, error) {
	return s.RunInputsIn(ctx, s.DB, conversation)
}

// Execution tables deliberately have no cascading database foreign keys.
func (s *Service) DeleteConversationExecution(ctx context.Context, tx *gorm.DB, id string) error {
	ids := tx.Model(&models.Run{}).Where("conversation_id=?", id).Select("id")
	if err := file.ClearScopes(ctx, tx, workspace.ID(ctx), archiveScopeKind, ids); err != nil {
		return err
	}
	if err := tx.Where("namespace=? AND run_id IN (?)", workspace.ID(ctx), ids).Delete(&models.RunFileOutput{}).Error; err != nil {
		return err
	}
	if err := tx.Delete(&models.ConversationVoiceCall{}, "conversation_id=?", id).Error; err != nil {
		return err
	}
	if err := tx.Delete(&models.RunControl{}, "conversation_id=?", id).Error; err != nil {
		return err
	}
	if err := s.Decisions.DeleteConversation(ctx, tx, id); err != nil {
		return err
	}
	if err := tx.Delete(&models.RunEvent{}, "conversation_id=?", id).Error; err != nil {
		return err
	}
	if err := tx.Where("run_id IN (?)", ids).Delete(&models.RunInput{}).Error; err != nil {
		return err
	}
	return tx.Delete(&models.Run{}, "conversation_id=?", id).Error
}

// linkRunReply preserves one result-to-message relation inside the caller's transaction.
func (s *Service) LinkRunReply(ctx context.Context, tx *gorm.DB, run, message string) error {
	result := tx.WithContext(ctx).Model(&models.Run{}).Where("id=? AND result_message_id IS NULL", run).Update("result_message_id", message)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrRunState
	}
	return nil
}

func (s *Service) LookupRun(ctx context.Context, q *gorm.DB, id string) (agentuse.Run, error) {
	return readRun(q.WithContext(ctx).Where("id=?", id))
}

// AgentSource is verified against an actual Client execution, never caller-supplied lineage.
type AgentSource struct {
	User           agentuse.User
	DeviceID       string
	DeviceUserID   string
	ConversationID string
	AgentID        string
	AgentVersionID string
	SessionID      string
	RunID          string
}

var ErrExecutionSource = errors.New("execution source is outside the verified device scope")
var ErrRunState = errors.New("会话状态不对")

// NamespaceRuns is a summary projection. Output and raw events stay on subresources.
func (s *Service) NamespaceRuns(ctx context.Context, id string) ([]agentuse.Run, error) {
	q := s.DB.WithContext(ctx).Where("namespace=?", workspace.ID(ctx)).Omit("AccessTokenHash", "AccessExpiresAt", "Output", "Error", "Result")
	if id != "" {
		q = q.Where("id=?", id)
	}
	var rows []models.Run
	if err := q.Order("created_at DESC,id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]agentuse.Run, len(rows))
	for i, row := range rows {
		out[i], _ = runView(row, true)
	}
	return out, nil
}
