package run

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

// A coordinator can ask while reviewing a child report. Only suggest that child
// when the report was the sole input and is still current. The answer itself
// stays with the coordinator, who must verify its scope before delegating.
func decisionChildHint(ctx context.Context, tx *gorm.DB, p MessageTarget) (string, error) {
	var report struct {
		ChildID  string
		RoundSeq int64
	}
	err := tx.Table("decisions d").
		Select("c.id AS child_id, m.author_round_seq AS round_seq").
		Joins("JOIN run_inputs i ON i.workspace_id=d.workspace_id AND i.run_id=d.run_id").
		Joins("JOIN messages m ON m.workspace_id=d.workspace_id AND m.id=i.message_id AND m.conversation_id=d.conversation_id").
		Joins("JOIN conversations c ON c.workspace_id=d.workspace_id AND c.id=m.author_conversation_id AND c.parent_conversation_id=d.conversation_id AND c.parent_agent_id=d.agent_id").
		Where("d.workspace_id=? AND d.resume_message_id=? AND d.conversation_id=? AND d.agent_id=?", workspace.ID(ctx), p.MessageID, p.ConversationID, p.AgentID).
		Where("m.author_role=? AND c.status=?", agentuse.RoleChildConversationMsg, agentuse.ConversationIdle).
		Where("NOT EXISTS (SELECT 1 FROM run_inputs other WHERE other.workspace_id=d.workspace_id AND other.run_id=d.run_id AND other.message_id<>i.message_id)").
		Where("m.author_round_seq=(SELECT MAX(r.seq) FROM conversation_rounds r WHERE r.workspace_id=c.workspace_id AND r.conversation_id=c.id)").
		Scan(&report).Error
	if err != nil || report.ChildID == "" {
		return "", err
	}
	return fmt.Sprintf(`The question was raised while reviewing child %s round %d.
Check the plan and current state. If the answer continues that objective and
work remains, use context conversation send %s MESSAGE within the confirmed
scope. Do not repeat work already underway.
`, report.ChildID, report.RoundSeq, report.ChildID), nil
}

// A stream already running on this device can keep its installed revision
// after the workspace switches the default for new sessions.
func availableHarness(tx *gorm.DB, target database.TargetQuery) *gorm.DB {
	previousRun := tx.Table("runs rr").Select("1").
		Where("rr.workspace_id=m.workspace_id AND rr.device_id=h.device_id").
		Where("rr.conversation_id=m.conversation_id").
		Where("rr.agent_version_id=?", gorm.Expr(target.Version))
	registered := tx.Table("harnesses hc").Select("1").Where("hc.name=h.harness")
	compatible := tx.Table("harnesses hc").Select("1").
		Joins("JOIN harness_versions rv ON rv.id=hc.default_version_id").
		Where("hc.scope_id=m.workspace_id AND hc.name=h.harness").
		Where("(rv.revision=h.harness_revision OR EXISTS (?))", previousRun)
	return tx.Table("device_harnesses h").Select("1").
		Where("h.device_id=? AND h.harness=?", gorm.Expr(target.Device), gorm.Expr(target.Harness)).
		Joins("JOIN agents a ON a.workspace_id=h.workspace_id AND a.id=?", gorm.Expr(target.Key)).
		Where("h.workspace_id=m.workspace_id AND h.available=1").
		Where(permission.Allowed(tx, permission.DeviceHarness, "h", "user_id", clause.Column{Table: "a", Name: "user_id"}, permission.Use)).
		Where("(NOT EXISTS (?) OR EXISTS (?))", registered, compatible)
}

// DispatchMessage selects one durable input. It does not create or predict a run.
func (s *Service) DispatchMessage(ctx context.Context, d agentuse.Device, capacity ...protocol.Message) (protocol.ConversationMessage, error) {
	tq := database.MessageTargets(s.DB, "m", "t")
	wq := database.MessageTargets(s.DB, "waiting", "w")

	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return protocol.ConversationMessage{}, err
	}
	defer tx.Rollback()
	inFlight := tx.Table(wq.From).Select("1").
		Where("waiting.conversation_id=m.conversation_id").
		Where("?=?", gorm.Expr(wq.Key), gorm.Expr(tq.Key)).
		Where("?=?", gorm.Expr(wq.Device), gorm.Expr(tq.Device)).
		Where("?=?", gorm.Expr(wq.Version), gorm.Expr(tq.Version)).
		Where(wq.Dispatched).Where(wq.Pending)
	// A continuation must be the first input of a new run, never a steer.
	busyResume := tx.Table("decisions d").Select("1").Joins("JOIN runs rr ON rr.workspace_id=d.workspace_id AND rr.device_id=d.device_id AND rr.session_id=d.session_id").
		Where("d.resume_message_id=m.id AND rr.status IN ('running','waiting')")
	query := tx.Where("NOT EXISTS (?)", busyResume).Where("m.workspace_id=?", workspace.ID(ctx)).Where(tq.ForDevice(d.ID)).
		Where(tq.Pending).Not(tq.Dispatched).
		Where("EXISTS (?)", availableHarness(tx, tq)).
		Where("NOT EXISTS (?)", inFlight)
	if len(capacity) > 0 && capacity[0].FreeSessions <= 0 {
		if len(capacity[0].ActiveStreams) == 0 {
			return protocol.ConversationMessage{}, database.ErrNotFound
		}
		streams := make([]clause.Expression, 0, len(capacity[0].ActiveStreams))
		for _, stream := range capacity[0].ActiveStreams {
			streams = append(streams, clause.And(
				clause.Eq{Column: "m.conversation_id", Value: stream.ConversationID},
				tq.ForAgent(stream.AgentID), tq.ForVersion(stream.AgentVersionID)))
		}
		query = query.Where(clause.And(clause.Or(streams...)))
	}
	p, err := readTarget(query.Order("m.created_at,m.seq,"+tq.Key), tq)
	if err != nil {
		return protocol.ConversationMessage{}, err
	}
	out, err := s.ConversationService.PrepareMessage(ctx, tx, p)
	if err != nil {
		return out, err
	}
	out.DeferQuestions = true
	if out.ResumeSessionID, err = s.Decisions.ResumeSession(ctx, tx, p.MessageID, p.AgentID); err != nil {
		return out, err
	}
	if out.ResumeSessionID != "" {
		out.Context += "\n# Decision response\nContinue the previous task using the answers in the current message. Each question is followed by its JSON answer. These answers do not grant tool permissions.\n"
		hint, err := decisionChildHint(ctx, tx, p)
		if err != nil {
			return out, err
		}
		out.Context += hint
	}
	if err = tx.Table("device_harnesses h").Select("hc.id,h.harness_revision").
		Joins("JOIN harnesses hc ON hc.name=h.harness AND hc.scope_id=?", workspace.ID(ctx)).
		Where("h.device_id=? AND h.harness=?", d.ID, p.Harness).Row().Scan(&out.HarnessID, &out.HarnessRevision); err != nil && err != sql.ErrNoRows {
		return out, err
	}
	if err = s.ConversationService.SaveMessageDispatch(ctx, tx, p.MessageID, p.AgentID, out); err != nil {
		return out, err
	}
	err = tx.Commit().Error
	if err == nil {
		if err = s.AttachAccess(ctx, &out); err != nil {
			return out, err
		}
		s.ConversationService.NotifyConversation(ctx, out.ConversationID)
	}
	return out, err
}

// Sent inputs are never automatically executed again after a disconnect.
// Reconnection re-delivers the same prompt identity; the client checks its receipt.
func (s *Service) PendingMessages(ctx context.Context, device string) ([]protocol.ConversationMessage, error) {
	tq := database.MessageTargets(s.DB, "m", "t")

	var rows []struct {
		Dispatch protocol.ConversationMessage `gorm:"serializer:json"`
	}
	err := s.DB.WithContext(ctx).Table(tq.From).Select(tq.Dispatch+" AS dispatch").
		Where("m.workspace_id=?", workspace.ID(ctx)).Where(tq.ForDevice(device)).Where(tq.Pending).Where(tq.Dispatched).
		Order("m.created_at,m.seq," + tq.Key).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]protocol.ConversationMessage, len(rows))
	for i, row := range rows {
		out[i] = row.Dispatch
		if err = s.AttachAccess(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) RejectMessage(ctx context.Context, device, id, status, reason string) error {
	tq := database.MessageTargets(s.DB, "m", "t")

	message, agent, err := protocol.ParseMessageID(id)
	if err != nil {
		return err
	}
	if status != protocol.AckError && status != protocol.AckUnknown {
		return fmt.Errorf("invalid message acknowledgement")
	}
	var conversation string
	err = s.Database.Tx(ctx, func(tx *gorm.DB) error {
		p, err := readTarget(dispatched(tx, tq, message, agent, device), tq)
		if err != nil {
			return err
		}
		conversation = p.ConversationID
		var accepted int64
		if err = tx.Table("run_inputs i").Joins("JOIN runs r ON r.id=i.run_id").Where("i.message_id=? AND r.agent_id=?", message, agent).Count(&accepted).Error; err != nil {
			return err
		}
		if accepted > 0 {
			return nil
		}
		if err = s.ConversationService.SaveMessageError(ctx, tx, message, agent, &agentuse.MessageError{Error: reason, Uncertain: status == protocol.AckUnknown}); err != nil {
			return err
		}
		return s.ConversationService.ProjectStatus(ctx, tx, p.ConversationID, s.Now().Unix())
	})
	if err == nil {
		s.ConversationService.DeliveryChanged(ctx, conversation)
	}
	return err
}

func (s *Service) DeviceConversationAccess(ctx context.Context, device, conversation string) error {
	tq := database.MessageTargets(s.DB, "m", "t")

	var n int64
	err := s.DB.WithContext(ctx).Table(tq.From).Where(tq.ForDevice(device)).Where("m.conversation_id=?", conversation).Where(tq.Dispatched).Count(&n).Error
	if err != nil {
		return err
	}
	if n == 0 {
		return database.ErrNotFound
	}
	return nil
}

func (s *Service) CancelRun(ctx context.Context, u agentuse.User, conversation, id string) (agentuse.Run, error) {
	r, err := s.runForControl(ctx, u, conversation, id)
	if err != nil {
		return r, err
	}
	if r.Status == "completed" {
		err = s.Database.Tx(ctx, func(tx *gorm.DB) error {
			now := s.Now().Unix()
			if err := s.Decisions.CancelDeferred(ctx, tx, r.ID, now); err != nil {
				return err
			}
			return s.ConversationService.ProjectStatus(ctx, tx, conversation, now)
		})
		if err == nil {
			s.ConversationService.DeliveryChanged(ctx, conversation)
		}
		return r, err
	}
	if r.Status != "running" && r.Status != "waiting" {
		return r, ErrRunState
	}
	_, err = s.queueControl(ctx, r, "cancel", "", nil, u.ID)
	return r, err
}

func (s *Service) queueControl(ctx context.Context, r agentuse.Run, kind, request string, answer json.RawMessage, user string) (protocol.SessionControl, error) {
	prefix := "c:"
	if kind == protocol.TypeAnswer {
		prefix = "a:"
	}
	out := protocol.SessionControl{ID: prefix + uuid.NewString(), ConversationID: r.ConversationID, SessionID: r.SessionID, RunID: r.ID, RequestID: request, Answer: answer}
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		// Keep the duplicate guard and insertion atomic, including a retry after an unknown ACK.
		var payload *models.Text
		if len(answer) > 0 {
			value := models.Text(answer)
			payload = &value
		}
		now := s.Now().Unix()
		if kind == protocol.TypeAnswer {
			if err := s.Decisions.Claim(ctx, tx, r.ID, request, user, answer, now); err != nil {
				return err
			}
		}
		result := tx.Exec(`INSERT INTO run_controls(workspace_id,id,conversation_id,session_id,run_id,device_id,kind,request_id,answer,created_at,updated_at)
 SELECT ?,?,?,?,?,?,?,?,?,?,? WHERE NOT EXISTS (
 SELECT 1 FROM run_controls WHERE run_id=? AND kind=? AND request_id=? AND state IN ('pending','unknown','delivered'))`,
			workspace.ID(ctx), out.ID, r.ConversationID, r.SessionID, r.ID, r.DeviceID, kind, request, payload, now, now, r.ID, kind, request)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrRunState
		}
		return nil
	})
	if err == nil {
		s.Notifier.PushRun(r.DeviceID, protocol.Message{Type: kind, ID: out.ID, Control: &out})
		s.ConversationService.NotifyConversation(ctx, r.ConversationID)
	}
	return out, err
}

func (s *Service) PendingControls(ctx context.Context, device string) ([]protocol.Message, error) {
	var rows []models.RunControl
	if err := s.DB.WithContext(ctx).Where("device_id=? AND state IN ('pending','unknown')", device).
		Where("kind<>? OR EXISTS (SELECT 1 FROM decisions d WHERE d.request_id=run_controls.request_id AND d.run_id=run_controls.run_id AND d.state='submitting')", protocol.TypeAnswer).Order("created_at,id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]protocol.Message, len(rows))
	for i, row := range rows {
		control := protocol.SessionControl{ID: row.ID, ConversationID: row.ConversationID, SessionID: row.SessionID, RunID: row.RunID, RequestID: row.RequestID}
		if row.Answer != nil {
			control.Answer = json.RawMessage(*row.Answer)
		}
		out[i] = protocol.Message{Type: row.Kind, ID: row.ID, Control: &control}
	}
	return out, nil
}

func (s *Service) ConfirmControl(ctx context.Context, device, id, status, message string) error {
	state := "delivered"
	if status == protocol.AckError {
		state = "failed"
	} else if status == protocol.AckUnknown {
		state = "unknown"
	} else if status != protocol.AckOK {
		return fmt.Errorf("invalid control ACK")
	}
	var c models.RunControl
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		now := s.Now().Unix()
		result := tx.Model(&models.RunControl{}).Where("id=? AND device_id=?", id, device).
			Where("state IN ('pending','unknown')").Updates(map[string]any{"state": state, "error": message, "updated_at": now})
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		if err := tx.Where("id=? AND device_id=?", id, device).Take(&c).Error; err != nil {
			return err
		}
		if c.Kind == protocol.TypeAnswer && state == "failed" {
			return s.Decisions.Reject(tx, c, now)
		}
		return nil
	})
	if err == nil && c.ConversationID != "" {
		s.ConversationService.NotifyConversation(ctx, c.ConversationID)
	}
	return err
}
