package run

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"gorm.io/gorm"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
)

const runColumns = `SELECT id,conversation_id,first_message_id,agent_id,agent_version_id,device_id,session_id,harness,harness_revision,status,result_message_id,`
const runTable = `,created_at,updated_at,workspace_id FROM runs`
const nativeRunCols = runColumns + `output,error,result` + runTable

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
	return database.ScanRun(database.Row(ctx, q, nativeRunCols+` WHERE workspace_id=? AND conversation_id=? AND id=?`, workspace.ID(ctx), conversation, id))
}

// ExecutionSource verifies Client identity against actual accepted execution facts.
// Its run/session references authenticate this request; conversation lineage only
// stores the stable Agent and conversation, not this execution's identity.
func (s *Service) ExecutionSource(ctx context.Context, device, conversation, agent, session, run string) (AgentSource, error) {
	out := AgentSource{}
	if uuid.Validate(run) != nil || conversation == "" || agent == "" || session == "" {
		return out, ErrExecutionSource
	}
	r, err := database.ScanRun(database.Row(ctx, s.DB, nativeRunCols+` WHERE workspace_id=? AND id=? AND device_id=? AND conversation_id=? AND agent_id=? AND session_id=?`, workspace.ID(ctx), run, device, conversation, agent, session))
	if err != nil {
		return out, err
	}
	var owner string
	if err := database.Row(ctx, s.DB, `SELECT user_id FROM devices WHERE id=? AND workspace_id=?`, device, workspace.ID(ctx)).Scan(&owner); err != nil {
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
	cols := nativeRunCols
	if summary {
		cols = runColumns + `'','',` + database.RunResultSummary(q) + runTable
	}
	rows, err := database.Rows(ctx, q, cols+` WHERE workspace_id=? AND conversation_id=? ORDER BY created_at,id`, workspace.ID(ctx), conversation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []agentuse.Run{}
	for rows.Next() {
		r, e := database.ScanRun(rows)
		if e != nil {
			return nil, e
		}
		if summary {
			r.Result = nil
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MessageTarget contains transport metadata embedded in an existing message.
// It has no execution state or identity; only accepted events create RunInputs.
type MessageTarget struct {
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

func scanMessageTarget(row database.Scanner) (MessageTarget, error) {
	var p MessageTarget
	var dispatch, receipt string
	err := row.Scan(&p.MessageID, &p.ConversationID, &p.AgentID, &p.AgentVersionID, &p.DeviceID, &p.Harness, &p.Model, &p.Content, &dispatch, &receipt)
	if err == sql.ErrNoRows {
		return p, database.ErrNotFound
	}
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal([]byte(dispatch), &p.Dispatch); err != nil {
		return p, err
	}
	err = json.Unmarshal([]byte(receipt), &p.Error)
	return p, err
}

func (s *Service) DispatchedTarget(ctx context.Context, q *gorm.DB, device, conversation, message, agent string) (MessageTarget, error) {
	tq := database.MessageTargets(s.DB, "m", "t")

	return scanMessageTarget(database.Row(ctx, q, tq.Columns()+` WHERE m.conversation_id=? AND m.id=? AND `+tq.Key+`=? AND `+tq.Device+`=? AND `+tq.Dispatched, conversation, message, agent, device))
}

func (s *Service) RunInputsIn(ctx context.Context, q *gorm.DB, conversation string) ([]agentuse.RunInput, error) {
	return s.readRunInputs(ctx, q, conversation, "")
}

func (s *Service) InputsForRun(ctx context.Context, q *gorm.DB, conversation, runID string) ([]agentuse.RunInput, error) {
	return s.readRunInputs(ctx, q, conversation, runID)
}

func (s *Service) readRunInputs(ctx context.Context, q *gorm.DB, conversation, runID string) ([]agentuse.RunInput, error) {
	query := `SELECT i.run_id,i.input_id,i.message_id,i.created_at FROM run_inputs i JOIN runs r ON r.id=i.run_id JOIN messages m ON m.id=i.message_id WHERE r.conversation_id=?`
	args := []any{conversation}
	if runID != "" {
		query += ` AND i.run_id=?`
		args = append(args, runID)
	}
	rows, err := database.Rows(ctx, q, query+` ORDER BY m.seq,r.agent_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []agentuse.RunInput{}
	for rows.Next() {
		var input agentuse.RunInput
		if err = rows.Scan(&input.RunID, &input.InputID, &input.MessageID, &input.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, input)
	}
	return out, rows.Err()
}

func (s *Service) RunInputs(ctx context.Context, conversation string) ([]agentuse.RunInput, error) {
	return s.RunInputsIn(ctx, s.DB, conversation)
}

// Execution tables deliberately have no cascading database foreign keys.
func (s *Service) DeleteConversationExecution(ctx context.Context, tx *gorm.DB, id string) error {
	if _, err := database.Exec(ctx, tx, `DELETE FROM run_file_outputs
		WHERE workspace_id=? AND run_id IN (SELECT id FROM runs WHERE conversation_id=?)`, workspace.ID(ctx), id); err != nil {
		return err
	}
	for _, query := range []string{
		`DELETE FROM run_controls WHERE conversation_id=?`, `DELETE FROM run_requests WHERE conversation_id=?`,
		`DELETE FROM run_events WHERE conversation_id=?`, `DELETE FROM run_inputs WHERE run_id IN (SELECT id FROM runs WHERE conversation_id=?)`, `DELETE FROM runs WHERE conversation_id=?`,
	} {
		if _, err := database.Exec(ctx, tx, query, id); err != nil {
			return err
		}
	}
	return nil
}

// linkRunReply preserves one result-to-message relation inside the caller's transaction.
func (s *Service) LinkRunReply(ctx context.Context, tx *gorm.DB, run, message string) error {
	result, err := database.Exec(ctx, tx, `UPDATE runs SET result_message_id=? WHERE id=? AND result_message_id IS NULL`, message, run)
	if err != nil {
		return err
	}
	if result != 1 {
		return ErrRunState
	}
	return nil
}

func (s *Service) LookupRun(ctx context.Context, q *gorm.DB, id string) (agentuse.Run, error) {
	return database.ScanRun(database.Row(ctx, q, nativeRunCols+` WHERE id=?`, id))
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
