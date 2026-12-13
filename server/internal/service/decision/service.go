// Package decision owns native human decisions. A request is answered as one
// unit, even if it contains multiple independent questions.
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
	"github.com/memory-co/agentuse/server/internal/service/inbox"
	"gorm.io/gorm"
)

type Service struct {
	Inbox    *inbox.Service
	Audience func(context.Context, *gorm.DB, string) (string, []string, error)
}

var ErrClosed = errors.New("request is no longer awaiting a reply")

const open = "state IN ('pending','submitting')"

func resource(d models.Decision) inbox.Ref { return inbox.Ref{Type: "conversation", ID: d.RootID} }
func source(d models.Decision) inbox.Ref {
	return inbox.Ref{Type: inbox.DecisionEvent, ID: d.RequestID}
}

// Apply runs in the serialized transaction that accepts the native event.
// A retransmitted pending snapshot cannot reopen or overwrite a decision.
func (s *Service) Apply(ctx context.Context, tx *gorm.DB, r sdk.Run, id, state string, raw json.RawMessage, now int64) error {
	return s.apply(ctx, tx, r, id, state, raw, now, false)
}

func (s *Service) apply(ctx context.Context, tx *gorm.DB, r sdk.Run, id, state string, raw json.RawMessage, now int64, deferred bool) error {
	var d models.Decision
	err := tx.Take(&d, "request_id=?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		root, users, err := s.Audience(ctx, tx, r.ConversationID)
		if err != nil {
			return err
		}
		d = models.Decision{Deferred: deferred, WorkspaceID: workspace.ID(ctx), RequestID: id, RootID: root, ConversationID: r.ConversationID, RunID: r.ID, AgentID: r.AgentID, SessionID: r.SessionID, DeviceID: r.DeviceID, Payload: models.Text(raw), State: "pending", CreatedAt: now, UpdatedAt: now}
		if err := tx.Create(&d).Error; err != nil {
			return err
		}
		if state == "pending" {
			return s.Inbox.Deliver(ctx, tx, inbox.Delivery{UserIDs: users, Resource: resource(d), Source: source(d), EventType: inbox.DecisionEvent, Seq: 1})
		}
	} else if err != nil {
		return err
	}
	if d.Deferred != deferred || d.WorkspaceID != workspace.ID(ctx) || d.RunID != r.ID || d.DeviceID != r.DeviceID || d.ConversationID != r.ConversationID {
		return errors.New("request identity belongs to another run")
	}
	if state == "pending" || d.State == state {
		return nil
	}
	if d.State != "pending" && d.State != "submitting" {
		return ErrClosed
	}
	if state == "replied" {
		var reply struct {
			Answer json.RawMessage `json:"answer"`
		}
		if err := json.Unmarshal(raw, &reply); err != nil {
			return err
		}
		if len(reply.Answer) > 0 {
			answer := models.Text(reply.Answer)
			d.Answer = &answer
		}
		d.AnsweredAt = &now
	}
	// Native harnessctl emits a full snapshot. Keep the original questions
	// for adapters that only repeat the request ID on closure.
	var snapshot map[string]json.RawMessage
	if err := json.Unmarshal([]byte(d.Payload), &snapshot); err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return err
	}
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	d.Payload = models.Text(payload)
	return s.close(ctx, tx, d, state, now)
}

func (s *Service) close(ctx context.Context, tx *gorm.DB, d models.Decision, state string, now int64) error {
	if state != "replied" && !d.Deferred {
		// A result may end the run without a native expired snapshot.
		var snapshot map[string]json.RawMessage
		if err := json.Unmarshal([]byte(d.Payload), &snapshot); err != nil {
			return err
		}
		snapshot["state"] = json.RawMessage(`"expired"`)
		delete(snapshot, "answer")
		payload, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		d.Payload = models.Text(payload)
		d.Answer = nil
		d.AnsweredBy = nil
	}
	if err := tx.Model(&d).Updates(map[string]any{"state": state, "updated_at": now, "answered_at": d.AnsweredAt, "answered_by": d.AnsweredBy, "answer": d.Answer, "payload": d.Payload}).Error; err != nil {
		return err
	}
	return s.Inbox.RemoveSource(ctx, tx, resource(d), source(d))
}

// Finish covers adapters that end without sending an explicit expiration.
func (s *Service) Finish(ctx context.Context, tx *gorm.DB, run, status string, now int64) error {
	var rows []models.Decision
	if err := tx.Where("workspace_id=? AND run_id=?", workspace.ID(ctx), run).Where("deferred=?", false).Where(open).Find(&rows).Error; err != nil {
		return err
	}
	state := "expired"
	if status == "cancelled" {
		state = "cancelled"
	}
	for _, d := range rows {
		if err := s.close(ctx, tx, d, state, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) DeleteConversation(ctx context.Context, tx *gorm.DB, id string) error {
	var rows []models.Decision
	q := tx.Where("workspace_id=? AND conversation_id=?", workspace.ID(ctx), id).Session(&gorm.Session{})
	if err := q.Where(open).Find(&rows).Error; err != nil {
		return err
	}
	for _, d := range rows {
		if err := s.Inbox.RemoveSource(ctx, tx, resource(d), source(d)); err != nil {
			return err
		}
	}
	return q.Delete(&models.Decision{}).Error
}

// Claim and creation of the answer control share one writer transaction.
func (s *Service) Claim(ctx context.Context, tx *gorm.DB, run, id, user string, answer json.RawMessage, now int64) error {
	var d models.Decision
	err := tx.Where("workspace_id=? AND run_id=? AND request_id=? AND state='pending' AND deferred=?", workspace.ID(ctx), run, id, false).Take(&d).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrClosed
	}
	if err != nil {
		return err
	}
	if err := validateAnswer(d.Payload, answer); err != nil {
		return err
	}
	return tx.Model(&d).Updates(map[string]any{"state": "submitting", "answer": string(answer), "answered_by": user, "updated_at": now}).Error
}

// Only a definitive failure of the current control releases the claim.
func (s *Service) Reject(tx *gorm.DB, c models.RunControl, now int64) error {
	return tx.Model(&models.Decision{}).Where("workspace_id=? AND run_id=? AND request_id=? AND state='submitting'", c.WorkspaceID, c.RunID, c.RequestID).
		Updates(map[string]any{"state": "pending", "answer": nil, "answered_by": nil, "updated_at": now}).Error
}

func validateAnswer(payload models.Text, answer json.RawMessage) error {
	var request struct {
		Kind      string
		Questions []struct {
			ID       string
			Multiple bool
		}
	}
	if err := json.Unmarshal([]byte(payload), &request); err != nil {
		return err
	}
	if request.Kind == "permission" {
		var v string
		if json.Unmarshal(answer, &v) != nil || (v != "allow" && v != "deny") {
			return errors.New("permission requires allow or deny")
		}
		return nil
	}
	// Custom adapters without question specs validate their own reply format.
	if len(request.Questions) == 0 {
		return nil
	}
	var values map[string]json.RawMessage
	if json.Unmarshal(answer, &values) != nil || len(values) != len(request.Questions) {
		return errors.New("answer every question in this request exactly once")
	}
	for _, q := range request.Questions {
		raw := values[q.ID]
		delete(values, q.ID)
		var choices []string
		var text string
		if json.Unmarshal(raw, &text) == nil {
			choices = []string{text}
		} else if json.Unmarshal(raw, &choices) != nil {
			return fmt.Errorf("invalid answer for %s", q.ID)
		}
		if len(choices) == 0 || !q.Multiple && len(choices) != 1 {
			return fmt.Errorf("invalid choice count for %s", q.ID)
		}
		for _, choice := range choices {
			if strings.TrimSpace(choice) == "" {
				return fmt.Errorf("empty answer for %s", q.ID)
			}
		}
	}
	return nil
}
