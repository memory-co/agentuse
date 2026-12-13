package decision

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

type batch struct {
	Type, Kind, State string
	RunID             string `json:"run_id"`
	RequestID         string `json:"request_id"`
	Questions         []struct{ ID, Text string }
}

// Defer runs in the result transaction. A question cannot become answerable
// until the previous run is terminal, even on stream replay after a restart.
func (s *Service) Defer(ctx context.Context, tx *gorm.DB, r sdk.Run, questions []json.RawMessage, now int64) error {
	for _, raw := range questions {
		var q batch
		if err := json.Unmarshal(raw, &q); err != nil {
			return err
		}
		if q.Type != "request" || q.Kind != "question" || q.State != "pending" || q.RunID != r.ID || q.RequestID == "" || len(q.RequestID) > 128 || len(q.Questions) == 0 {
			return errors.New("invalid deferred question")
		}
		seen := map[string]bool{}
		for _, item := range q.Questions {
			if item.ID == "" || seen[item.ID] || strings.TrimSpace(item.Text) == "" {
				return errors.New("invalid deferred question item")
			}
			seen[item.ID] = true
		}
		if err := s.apply(ctx, tx, r, q.RequestID, "pending", raw, now, true); err != nil {
			return err
		}
	}
	return nil
}

// AnswerDeferred commits the user's answer and the durable message together.
// The client assigns the next run ID only after native acceptance.
func (s *Service) AnswerDeferred(ctx context.Context, tx *gorm.DB, r sdk.Run, id, user string, answer json.RawMessage, now int64, send func(string) (string, error)) error {
	var d models.Decision
	err := tx.Where("workspace_id=? AND run_id=? AND request_id=? AND deferred=? AND state='pending'", workspace.ID(ctx), r.ID, id, true).Take(&d).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrClosed
	}
	if err != nil {
		return err
	}
	if err = validateAnswer(d.Payload, answer); err != nil {
		return err
	}
	var q batch
	if err = json.Unmarshal([]byte(d.Payload), &q); err != nil {
		return err
	}
	var values map[string]json.RawMessage
	if err = json.Unmarshal(answer, &values); err != nil {
		return err
	}
	var prompt strings.Builder
	for _, item := range q.Questions {
		if prompt.Len() > 0 {
			prompt.WriteString("\n\n")
		}
		fmt.Fprintf(&prompt, "%s\n%s", item.Text, values[item.ID])
	}
	if prompt.Len() > 256<<10 {
		return errors.New("decision continuation exceeds the message size limit")
	}
	changed := tx.Model(&d).Where("state='pending'").Updates(map[string]any{"state": "replied", "answer": string(answer), "answered_by": user, "answered_at": now, "updated_at": now})
	if changed.Error != nil {
		return changed.Error
	}
	if changed.RowsAffected != 1 {
		return ErrClosed
	}
	msg, err := send(prompt.String())
	if err != nil {
		return err
	}
	if err = tx.Model(&d).Update("resume_message_id", msg).Error; err != nil {
		return err
	}
	return s.Inbox.RemoveSource(ctx, tx, resource(d), source(d))
}

func (s *Service) ResumeSession(ctx context.Context, tx *gorm.DB, message, agent string) (string, error) {
	var session string
	err := tx.Model(&models.Decision{}).Where("workspace_id=? AND resume_message_id=? AND agent_id=?", workspace.ID(ctx), message, agent).Select("session_id").Scan(&session).Error
	return session, err
}

func (s *Service) BindResume(ctx context.Context, tx *gorm.DB, r sdk.Run, message string) error {
	var d models.Decision
	err := tx.Where("workspace_id=? AND resume_message_id=?", workspace.ID(ctx), message).Take(&d).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if r.FirstMessageID != message || r.ID == d.RunID || r.AgentID != d.AgentID || r.SessionID != d.SessionID || r.ConversationID != d.ConversationID || r.DeviceID != d.DeviceID || (d.ResumeRunID != nil && *d.ResumeRunID != r.ID) {
		return errors.New("decision continuation did not start a new run in the original session")
	}
	return tx.Model(&d).Update("resume_run_id", r.ID).Error
}

func (s *Service) CancelDeferred(ctx context.Context, tx *gorm.DB, run string, now int64) error {
	var rows []models.Decision
	if err := tx.Where("workspace_id=? AND run_id=? AND deferred=? AND state='pending'", workspace.ID(ctx), run, true).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return ErrClosed
	}
	for _, d := range rows {
		if err := s.close(ctx, tx, d, "cancelled", now); err != nil {
			return err
		}
	}
	return nil
}
