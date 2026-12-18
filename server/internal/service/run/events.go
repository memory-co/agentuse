package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

type ExecutionFacts struct {
	DeferredQuestions []json.RawMessage  `json:"deferred_questions"`
	Type              string             `json:"type"`
	RunID             string             `json:"run_id"`
	InputID           string             `json:"input_id"`
	InputIDs          []string           `json:"input_ids"`
	RequestID         string             `json:"request_id"`
	State             string             `json:"state"`
	Status            string             `json:"status"`
	Output            string             `json:"output"`
	Model             *string            `json:"model"`
	Usage             *agentuse.RunUsage `json:"usage"`
	Error             *string            `json:"error"`
}

type ExecutionEventConsumer interface {
	Applied(context.Context, *gorm.DB, protocol.ClientEvent, ExecutionFacts, *agentuse.Run) error
	Committed(context.Context, string, ExecutionFacts)
}

// applyClientEvent projects only execution tables and delegates conversation effects.
func (s *Service) ApplyClientEvent(ctx context.Context, device string, envelope protocol.ClientEvent, consumer ExecutionEventConsumer) error {
	tq := database.MessageTargets(s.DB, "m", "t")

	if err := s.resolveEventRoute(ctx, device, &envelope); err != nil {
		return err
	}
	if envelope.Seq <= 0 || envelope.SessionID == "" || len(envelope.SessionID) > 128 || envelope.AgentID == "" || envelope.AgentVersionID == "" || !json.Valid(envelope.Event) {
		return fmt.Errorf("invalid client event")
	}
	var event ExecutionFacts
	if err := json.Unmarshal(envelope.Event, &event); err != nil {
		return err
	}
	switch event.Type {
	case "accepted", "message", "request", "result", "log", protocol.EventPrettyTrace, protocol.EventThinkingProcess:
	default:
		return fmt.Errorf("unknown public event type")
	}
	if event.Type != "log" {
		if id, err := uuid.Parse(event.RunID); err != nil || id.String() != event.RunID {
			return fmt.Errorf("invalid client run UUID")
		}
	}
	applied := false
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		var completed *agentuse.Run
		var existing models.RunEvent
		err := tx.Select("payload,conversation_id,agent_id,agent_version_id,message_id").
			Take(&existing, "device_id=? AND session_id=? AND event_seq=?", device, envelope.SessionID, envelope.Seq).Error
		if err == nil {
			if string(existing.Payload) != string(envelope.Event) || existing.ConversationID != envelope.ConversationID || existing.AgentID != envelope.AgentID || existing.AgentVersionID != envelope.AgentVersionID || existing.MessageID != envelope.MessageID {
				return fmt.Errorf("event sequence conflict")
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if duplicate, err := s.archivedReceipt(ctx, tx, device, envelope); err != nil || duplicate {
			return err
		}
		var authorized int64
		if err = tx.Table(tq.From).Where(tq.ForDevice(device)).Where("m.conversation_id=?", envelope.ConversationID).
			Where(tq.ForAgent(envelope.AgentID)).Where(tq.ForVersion(envelope.AgentVersionID)).Where(tq.Dispatched).Count(&authorized).Error; err != nil {
			return err
		}
		if authorized == 0 {
			return database.ErrNotFound
		}
		if err := CheckSessionRoute(tx, device, envelope.SessionID, envelope.ConversationID, envelope.AgentID, envelope.AgentVersionID); err != nil {
			return err
		}
		if event.RunID != "" && (event.Type == "log" || protocol.IsProcessEvent(event.Type) || event.Type == "accepted") {
			var owner models.Run
			err := tx.Select("device_id,session_id,agent_id,status").Take(&owner, "id=?", event.RunID).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if err == nil {
				if owner.DeviceID != device || owner.SessionID != envelope.SessionID || owner.AgentID != envelope.AgentID {
					return database.ErrNotFound
				}
				if owner.Status == "completed" || owner.Status == "cancelled" || owner.Status == "failed" {
					if event.Type == "accepted" {
						return fmt.Errorf("run is already terminal")
					}
					return nil // Ignore late optional traces after the durable result.
				}
			}
		}
		now := s.Now().Unix()
		if event.Type == "accepted" {
			if envelope.MessageID == "" || event.InputID == "" || len(event.InputID) > 128 {
				return fmt.Errorf("accepted requires message and input identity")
			}
			prompt, err := s.DispatchedTarget(ctx, tx, device, envelope.ConversationID, envelope.MessageID, envelope.AgentID)
			if err != nil {
				return err
			}
			if dispatch := prompt.Dispatch; dispatch != nil && dispatch.VoiceInputID != "" &&
				(dispatch.VoiceInputID != event.InputID || dispatch.VoiceRunID != event.RunID || dispatch.ResumeSessionID != envelope.SessionID) {
				return fmt.Errorf("voice event conflicts with bound handoff")
			}
			if prompt.AgentVersionID != envelope.AgentVersionID {
				return fmt.Errorf("accepted Agent version conflict")
			}
			var previous models.RunInput
			err = tx.Table("v2_run_inputs i").Select("i.run_id,i.input_id").Joins("JOIN v2_runs r ON r.id=i.run_id").
				Where("i.message_id=? AND r.agent_id=?", prompt.MessageID, prompt.AgentID).Take(&previous).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if previous.RunID != "" && (previous.RunID != event.RunID || previous.InputID != event.InputID) {
				return fmt.Errorf("message already bound to another accepted input")
			}
			if previous.RunID == "" && prompt.Error != nil && !prompt.Error.Uncertain {
				return fmt.Errorf("message was rejected before acceptance")
			}
			var reused int64
			if err = tx.Table("v2_run_inputs i").Joins("JOIN v2_runs r ON r.id=i.run_id").
				Where("r.device_id=? AND r.session_id=? AND i.input_id=?", device, envelope.SessionID, event.InputID).
				Where("i.run_id<>? OR i.message_id<>?", event.RunID, prompt.MessageID).Count(&reused).Error; err != nil {
				return err
			}
			if reused > 0 {
				return fmt.Errorf("input identity belongs to another message")
			}
			accessHash, accessExpiry, err := s.newRunAccess(ctx, tx, device, envelope)
			if err != nil {
				return err
			}
			if err = tx.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).Create(&models.Run{Namespace: workspace.ID(ctx), AccessTokenHash: accessHash, AccessExpiresAt: accessExpiry, ID: event.RunID, ConversationID: envelope.ConversationID, FirstMessageID: prompt.MessageID, AgentID: envelope.AgentID, AgentVersionID: envelope.AgentVersionID, DeviceID: device, SessionID: envelope.SessionID, Harness: envelope.Harness, HarnessRevision: models.Text(envelope.Revision), CreatedAt: now, UpdatedAt: now}).Error; err != nil {
				return err
			}
			r, err := s.LookupRun(ctx, tx, event.RunID)
			if err != nil {
				return err
			}
			if r.DeviceID != device || r.SessionID != envelope.SessionID || r.ConversationID != envelope.ConversationID || r.AgentID != envelope.AgentID || r.AgentVersionID != envelope.AgentVersionID || (previous.RunID == "" && (r.Status == "completed" || r.Status == "failed" || r.Status == "cancelled")) {
				return fmt.Errorf("accepted run ownership or lifecycle conflict")
			}
			if err = tx.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "run_id"}, {Name: "input_id"}}, DoNothing: true}).Create(&models.RunInput{Namespace: workspace.ID(ctx), RunID: event.RunID, InputID: event.InputID, MessageID: prompt.MessageID, CreatedAt: now}).Error; err != nil {
				return err
			}
			if err = s.Decisions.BindResume(ctx, tx, r, prompt.MessageID); err != nil {
				return err
			}
			if err = s.ConversationService.SaveMessageError(ctx, tx, prompt.MessageID, prompt.AgentID, nil); err != nil {
				return err
			}
		} else if event.Type != "log" && !protocol.IsProcessEvent(event.Type) {
			r, err := readRun(tx.Where("id=? AND device_id=? AND session_id=?", event.RunID, device, envelope.SessionID).
				Where("conversation_id=? AND agent_id=? AND agent_version_id=?", envelope.ConversationID, envelope.AgentID, envelope.AgentVersionID))
			if err != nil {
				return err
			}
			if r.Status == "completed" || r.Status == "failed" || r.Status == "cancelled" {
				return fmt.Errorf("run is already terminal")
			}
			if event.Type == "request" {
				if event.RequestID == "" || len(event.RequestID) > 128 || (event.State != "pending" && event.State != "replied" && event.State != "expired") {
					return fmt.Errorf("invalid public request")
				}
				if err := s.Decisions.Apply(ctx, tx, r, event.RequestID, event.State, envelope.Event, now); err != nil {
					return err
				}
				status := gorm.Expr("CASE WHEN EXISTS(SELECT 1 FROM v2_decisions WHERE run_id=? AND state IN ('pending','submitting')) THEN 'waiting' ELSE 'running' END", r.ID)
				if err = tx.Model(&models.Run{}).Where("id=? AND status IN ('running','waiting')", r.ID).
					Updates(map[string]any{"status": status, "updated_at": now}).Error; err != nil {
					return err
				}
			}
			if event.Type == "result" {
				if event.Usage != nil {
					for _, count := range []*int64{event.Usage.InputTokens, event.Usage.OutputTokens, event.Usage.CacheReadTokens, event.Usage.CacheWriteTokens} {
						if count != nil && *count < 0 {
							return fmt.Errorf("result token usage must be non-negative integers")
						}
					}
				}
				if event.Model != nil && strings.TrimSpace(*event.Model) == "" {
					return fmt.Errorf("result model must be a non-empty string or null")
				}
				if event.Status != "completed" && event.Status != "failed" && event.Status != "cancelled" {
					return fmt.Errorf("invalid public result status")
				}
				if len(event.InputIDs) == 0 {
					return fmt.Errorf("result input_ids required")
				}
				if len(r.Result) > 0 {
					return fmt.Errorf("run already has a result")
				}
				prompts, err := s.RunInputsIn(ctx, tx, r.ConversationID)
				if err != nil {
					return err
				}
				owned := map[string]bool{}
				for _, p := range prompts {
					if p.RunID == r.ID {
						owned[p.InputID] = true
					}
				}
				if len(event.InputIDs) != len(owned) {
					return fmt.Errorf("result must cover all accepted inputs")
				}
				seen := map[string]bool{}
				for _, id := range event.InputIDs {
					if !owned[id] || seen[id] {
						return fmt.Errorf("result names an unknown or duplicate input")
					}
					seen[id] = true
				}
				errorText := ""
				if event.Error != nil {
					errorText = *event.Error
				}
				if err = tx.Model(&models.Run{}).Where("id=?", r.ID).Updates(map[string]any{
					"status": event.Status, "output": event.Output, "error": errorText, "result": string(envelope.Event), "updated_at": now,
				}).Error; err != nil {
					return err
				}

				if err := s.Decisions.Finish(ctx, tx, r.ID, event.Status, now); err != nil {
					return err
				}
				if len(event.DeferredQuestions) > 0 {
					if event.Status != "completed" {
						return fmt.Errorf("deferred questions require a completed turn")
					}
					if err := s.Decisions.Defer(ctx, tx, r, event.DeferredQuestions, now); err != nil {
						return err
					}
				}
				completed = &r
			}
		}
		if err = tx.Create(&models.RunEvent{
			Namespace: workspace.ID(ctx), ConversationID: envelope.ConversationID, SessionID: envelope.SessionID, RunID: event.RunID,
			AgentID: envelope.AgentID, AgentVersionID: envelope.AgentVersionID, DeviceID: device, EventSeq: envelope.Seq,
			MessageID: envelope.MessageID, Kind: event.Type, Payload: models.Text(envelope.Event), CreatedAt: now,
		}).Error; err != nil {
			return err
		}
		if err := consumer.Applied(ctx, tx, envelope, event, completed); err != nil {
			return err
		}
		applied = true
		return nil
	})
	if err == nil && applied {
		if event.Type == "result" {
			select {
			case s.ArchiveWake <- struct{}{}:
			default:
			}
		}
		consumer.Committed(ctx, envelope.ConversationID, event)
	}
	return err
}

func (s *Service) RunEvents(ctx context.Context, conversation string) ([]agentuse.ConversationEvent, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	read, err := s.SnapshotEvents(ctx, tx, conversation, nil)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit().Error; err != nil {
		return nil, err
	}
	return read()
}

// SnapshotEvents pins the live rows and immutable archive references together.
// Call the returned reader after committing, outside the shared writer lock.
func (s *Service) SnapshotEvents(ctx context.Context, tx *gorm.DB, conversation string, runIDs []string) (func() ([]agentuse.ConversationEvent, error), error) {
	query := tx.WithContext(ctx).Select(archiveColumns).Where("namespace=? AND conversation_id=? AND event_archive_id IS NOT NULL", workspace.ID(ctx), conversation)
	if runIDs != nil {
		query = query.Where("id IN ?", runIDs)
	}
	var archives []models.Run
	if err := query.Find(&archives).Error; err != nil {
		return nil, err
	}
	live, err := s.liveEvents(ctx, tx, conversation, runIDs)
	if err != nil {
		return nil, err
	}
	return func() ([]agentuse.ConversationEvent, error) {
		out := live
		for _, r := range archives {
			err := s.scanArchive(ctx, s.DB, r, archiveQuery{}, func(e archivedEvent) {
				out = append(out, agentuse.ConversationEvent{
					ID: e.ID, ConversationID: r.ConversationID, SessionID: r.SessionID, RunID: r.ID,
					AgentID: r.AgentID, AgentVersionID: r.AgentVersionID, DeviceID: r.DeviceID,
					EventSeq: e.EventSeq, Kind: e.Kind, Payload: json.RawMessage(e.Payload), CreatedAt: e.CreatedAt,
				})
			})
			if err != nil {
				return nil, err
			}
		}
		if len(archives) > 0 {
			sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
		}
		return out, nil
	}, nil
}

func (s *Service) liveEvents(ctx context.Context, q *gorm.DB, conversation string, runIDs []string) ([]agentuse.ConversationEvent, error) {
	// Stream full payloads to avoid materializing a second copy of the event history.
	query := q.WithContext(ctx).Model(&models.RunEvent{}).Where("namespace=? AND conversation_id=?", workspace.ID(ctx), conversation)
	if runIDs != nil {
		query = query.Where("run_id IN ?", runIDs)
	}
	rows, err := query.Select("id,conversation_id,session_id,run_id,agent_id,agent_version_id,device_id,event_seq,kind,payload,created_at").Order("id").Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []agentuse.ConversationEvent{}
	for rows.Next() {
		var e agentuse.ConversationEvent
		var raw string
		if err = rows.Scan(&e.ID, &e.ConversationID, &e.SessionID, &e.RunID, &e.AgentID, &e.AgentVersionID, &e.DeviceID, &e.EventSeq, &e.Kind, &raw, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Payload = json.RawMessage(raw)
		out = append(out, e)
	}
	return out, rows.Err()
}
