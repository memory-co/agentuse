// Package operation records actions in the resource owner's transaction.
// Authorization, external side effects and retry scheduling belong to the owner.
package operation

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

type RunVerifier interface {
	AccessForRequestIn(context.Context, *gorm.DB, string) (access.Principal, error)
}

type Service struct {
	Runs RunVerifier
	Now  func() time.Time
}

// Input is supplied by the owning service after authorization and redaction.
// The caller cannot set namespace, identity, conversation roles or status.
type Input struct {
	ResourceType, ResourceID, Action string
	IdempotencyKey                   string
	Request                          json.RawMessage
}

var (
	ErrConflict = errors.New("operation key already used with different parameters")
	ErrState    = errors.New("operation missing or no longer in the required state")
)

// Begin accepts an authenticated user or an execution credential. Invalid
// execution credentials must never fall back to the human user's identity.
func (s *Service) Begin(ctx context.Context, tx *gorm.DB, user sdk.User, in Input) (models.Operation, error) {
	op, err := s.actor(ctx, tx, user)
	if err != nil {
		return models.Operation{}, err
	}
	return s.begin(ctx, tx, op, in)
}

func (s *Service) actor(ctx context.Context, tx *gorm.DB, user sdk.User) (models.Operation, error) {
	if user.ID == "" {
		return models.Operation{}, access.ErrAccess
	}
	op := models.Operation{ActorType: "user", ActorID: user.ID}
	if token := access.Credential(ctx); token != "" {
		p, err := s.Runs.AccessForRequestIn(ctx, tx, token)
		if err != nil {
			return models.Operation{}, err
		}
		if p.Preparing || p.RunID == "" || p.UserID != user.ID || p.Claims.AgentID == "" || workspace.OrDefault(p.Claims.WorkspaceID) != workspace.ID(ctx) {
			return models.Operation{}, access.ErrAccess
		}
		var c models.Conversation
		if err := tx.WithContext(ctx).Select("id", "mode", "parent_conversation_id").Where("namespace=? AND id=? AND user_id=?", workspace.ID(ctx), p.Claims.ConversationID, user.ID).Take(&c).Error; err != nil {
			return models.Operation{}, err
		}
		op.ActorType, op.ActorID, op.RunID = "agent", p.Claims.AgentID, p.RunID
		switch {
		case c.ParentConversationID != nil:
			op.CoordinatorConversationID, op.ExecutorConversationID = *c.ParentConversationID, c.ID
		case c.Mode == "collaborative":
			op.CoordinatorConversationID = c.ID
		default:
			op.ExecutorConversationID = c.ID
		}
	}
	return op, nil

}

// BeginSystem is for server jobs only. component is a server-defined name.
func (s *Service) BeginSystem(ctx context.Context, tx *gorm.DB, component string, in Input) (models.Operation, error) {
	if strings.TrimSpace(component) == "" || access.Credential(ctx) != "" {
		return models.Operation{}, access.ErrAccess
	}
	return s.begin(ctx, tx, models.Operation{ActorType: "system", ActorID: component}, in)
}

func (s *Service) begin(ctx context.Context, tx *gorm.DB, op models.Operation, in Input) (models.Operation, error) {
	if in.ResourceType == "" || in.ResourceID == "" || in.Action == "" || in.IdempotencyKey == "" {
		return models.Operation{}, errors.New("operation requires target, action and idempotency key")
	}
	if in.Request != nil {
		if !json.Valid(in.Request) {
			return models.Operation{}, errors.New("invalid operation request")
		}
		v := models.JSON(in.Request)
		op.Request = &v
	}
	op.Namespace = workspace.ID(ctx)
	op.ID = "op_" + identity.HashSecret(op.Namespace+"\x00"+in.IdempotencyKey)
	op.ResourceType, op.ResourceID, op.Action = in.ResourceType, in.ResourceID, in.Action
	op.Status = "pending"
	op.CreatedAt = s.Now().Unix()
	op.UpdatedAt = op.CreatedAt
	q := tx.WithContext(ctx)
	if err := q.Clauses(clause.OnConflict{DoNothing: true}).Create(&op).Error; err != nil {
		return models.Operation{}, err
	}
	var got models.Operation
	if err := q.Where("namespace=? AND id=?", op.Namespace, op.ID).Take(&got).Error; err != nil {
		return models.Operation{}, err
	}
	if got.ResourceType != op.ResourceType || got.ResourceID != op.ResourceID || got.Action != op.Action || got.ActorType != op.ActorType || got.ActorID != op.ActorID || got.RunID != op.RunID || !sameRequest(got.Request, op.Request) {
		return models.Operation{}, ErrConflict
	}
	return got, nil
}

// Native JSON columns may change whitespace and object key order.
func sameRequest(a, b *models.JSON) bool {
	if a == nil || b == nil {
		return a == b
	}
	if *a == *b {
		return true
	}
	decode := func(raw models.JSON) (any, error) {
		var v any
		d := json.NewDecoder(strings.NewReader(string(raw)))
		d.UseNumber()
		err := d.Decode(&v)
		return v, err
	}
	x, err := decode(*a)
	y, other := decode(*b)
	return err == nil && other == nil && reflect.DeepEqual(x, y)
}

// Start claims pending work once. A replay must not repeat external effects.
func (s *Service) Start(ctx context.Context, tx *gorm.DB, id string) error {
	return s.transition(ctx, tx, id, "pending", map[string]any{"status": "running", "updated_at": s.Now().Unix()})
}

func (s *Service) Finish(ctx context.Context, tx *gorm.DB, id string, result json.RawMessage, reason string) error {
	now := s.Now().Unix()
	updates := map[string]any{"status": "succeeded", "updated_at": now, "finished_at": now}
	if reason != "" {
		updates["status"] = "failed"
		updates["error"] = reason
	}
	if result != nil {
		if !json.Valid(result) {
			return errors.New("invalid operation result")
		}
		updates["result"] = models.JSON(result)
	}
	return s.transition(ctx, tx, id, "running", updates)
}

func (s *Service) transition(ctx context.Context, tx *gorm.DB, id, from string, updates map[string]any) error {
	r := tx.WithContext(ctx).Model(&models.Operation{}).Where("namespace=? AND id=? AND status=? AND finished_at IS NULL", workspace.ID(ctx), id, from).Updates(updates)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return ErrState
	}
	return nil
}

// History is internal. Callers must check access and select public fields.
func (s *Service) History(ctx context.Context, tx *gorm.DB, kind, id string, limit int) ([]models.Operation, error) {
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	var rows []models.Operation
	err := tx.WithContext(ctx).Where("namespace=? AND resource_type=? AND resource_id=?", workspace.ID(ctx), kind, id).Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// Record persists an already completed synchronous action in the same
// transaction as its effect. Repeated previews are distinct audit entries.
// UUIDv7 preserves order when multiple actions share a Unix second.
func (s *Service) Record(ctx context.Context, tx *gorm.DB, user sdk.User, in Input) error {
	op, err := s.actor(ctx, tx, user)
	if err != nil {
		return err
	}
	return s.record(ctx, tx, op, in)
}

func (s *Service) RecordSystem(ctx context.Context, tx *gorm.DB, component string, in Input) error {
	if strings.TrimSpace(component) == "" || access.Credential(ctx) != "" {
		return access.ErrAccess
	}
	return s.record(ctx, tx, models.Operation{ActorType: "system", ActorID: component}, in)
}

func (s *Service) record(ctx context.Context, tx *gorm.DB, op models.Operation, in Input) error {
	if in.ResourceID == "" || in.ResourceType == "" || in.Action == "" || !json.Valid(in.Request) {
		return errors.New("invalid completed operation")
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	now := s.Now().Unix()
	raw := models.JSON(in.Request)
	op.ID, op.Namespace = "op_"+id.String(), workspace.ID(ctx)
	op.Action, op.ResourceType, op.ResourceID = in.Action, in.ResourceType, in.ResourceID
	op.Request, op.Status, op.CreatedAt, op.UpdatedAt, op.FinishedAt = &raw, "succeeded", now, now, &now
	return tx.WithContext(ctx).Create(&op).Error
}
