package run

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

var ErrAccess = access.ErrAccess

func (s *Service) accessTarget(ctx context.Context, q *gorm.DB, message, agent string) (MessageTarget, error) {
	var raw string
	if err := q.WithContext(ctx).Model(&models.Message{}).Select("agent_targets").Where("id=? AND namespace=?", message, workspace.ID(ctx)).Row().Scan(&raw); err != nil {
		return MessageTarget{}, err
	}
	targets := map[string]MessageTarget{}
	if err := json.Unmarshal([]byte(raw), &targets); err != nil {
		return MessageTarget{}, err
	}
	t, ok := targets[agent]
	if !ok || t.Dispatch == nil || t.AccessClaims == nil || !access.MatchesClientKey(ctx, t.AccessClaims.PublicKeyHash) {
		return t, ErrAccess
	}
	return t, nil
}

func (s *Service) verifyAccessSource(ctx context.Context, q *gorm.DB, token string) (access.Principal, MessageTarget, error) {
	if s.AccessSigner == nil {
		return access.Principal{}, MessageTarget{}, ErrAccess
	}
	c, err := s.AccessSigner.Verify(token)
	if err != nil {
		return access.Principal{}, MessageTarget{}, ErrAccess
	}
	t, err := s.accessTarget(ctx, q, c.MessageID, c.AgentID)
	if err != nil || t.AccessClaims == nil || t.Dispatch == nil || *t.AccessClaims != c || t.DeviceID != c.DeviceID || t.AgentVersionID != c.AgentVersionID || t.Dispatch.ConversationID != c.ConversationID {
		return access.Principal{}, t, ErrAccess
	}
	workspaceID := c.WorkspaceID
	if workspaceID == "" {
		workspaceID = workspace.DefaultID
	}
	if workspaceID != workspace.ID(ctx) {
		return access.Principal{}, t, ErrAccess
	}
	var keyHash string
	p := access.Principal{Claims: c, DeviceID: c.DeviceID}
	if err = q.WithContext(ctx).Table("v2_nodes d").Select("d.client_public_key_hash,d.owner,conv.user_id").
		Joins("JOIN v2_conversations conv ON conv.namespace=d.namespace AND conv.id=?", c.ConversationID).
		Where("d.client_id=? AND d.namespace=? AND d.client_public_key_hash IS NOT NULL", c.DeviceID, workspaceID).Row().Scan(&keyHash, &p.DeviceUserID, &p.UserID); err != nil || keyHash != c.PublicKeyHash {
		return access.Principal{}, t, ErrAccess
	}
	return p, t, nil
}

// AccessForRequest checks accepted membership before considering preparation.
// A terminal input can never regain its initialization privileges.
func (s *Service) AccessForRequest(ctx context.Context, token string) (access.Principal, error) {
	return s.AccessForRequestIn(ctx, s.DB, token)
}

func (s *Service) AccessForRequestIn(ctx context.Context, q *gorm.DB, token string) (access.Principal, error) {
	p, t, err := s.verifyAccessSource(ctx, q, token)
	if err != nil {
		return access.Principal{}, err
	}
	c := p.Claims
	var r models.Run
	err = q.WithContext(ctx).Table("v2_runs").Select("v2_runs.*").Joins("JOIN v2_run_inputs i ON i.run_id=v2_runs.id").Where("i.message_id=? AND v2_runs.agent_id=?", c.MessageID, c.AgentID).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		now := s.Now().Unix()
		if now >= c.BindBefore || now >= c.AccessLimit || (t.Error != nil && !t.Error.Uncertain) {
			return p, ErrAccess
		}
		p.Preparing = true
		p.ExpiresAt = c.BindBefore
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if r.Namespace != workspace.ID(ctx) || r.AccessTokenHash == nil || r.AccessExpiresAt == nil || !access.EqualHash(token, *r.AccessTokenHash) || s.Now().Unix() >= *r.AccessExpiresAt || r.Status != "running" && r.Status != "waiting" || r.DeviceID != c.DeviceID || r.ConversationID != c.ConversationID || r.AgentVersionID != c.AgentVersionID {
		return p, ErrAccess
	}
	p.RunID = r.ID
	p.SessionID = r.SessionID
	p.ExpiresAt = *r.AccessExpiresAt
	return p, nil
}

// CheckItemCreation authorizes only the agent that accepted the explicit
// user request. A running session may accept it after its first input.
func (s *Service) CheckItemCreation(ctx context.Context, tx *gorm.DB, source AgentSource) error {
	p, err := s.AccessForRequestIn(ctx, tx, access.Credential(ctx))
	if err != nil || p.Preparing || p.RunID != source.RunID || p.Claims.ConversationID != source.ConversationID || p.Claims.AgentID != source.AgentID {
		return ErrAccess
	}
	t := database.MessageTargets(tx, "m", "t")
	inputs := tx.Model(&models.RunInput{}).Select("message_id").Where("run_id=?", p.RunID)
	var requested int
	err = tx.Table(t.From).Select("1").Where("m.namespace=? AND m.conversation_id=? AND m.author_role=?", workspace.ID(ctx), source.ConversationID, "user").
		Where("m.id IN (?)", inputs).Where(t.ForAgent(source.AgentID)).Where(t.CreateItem).Limit(1).Scan(&requested).Error
	if err != nil {
		return err
	}
	if requested == 0 {
		return ErrAccess
	}
	return nil
}

// newRunAccess supplies only initial binding fields; conflict handling leaves an
// existing run's credential and deadline untouched.
func (s *Service) newRunAccess(ctx context.Context, tx *gorm.DB, device string, envelope protocol.ClientEvent) (*string, *int64, error) {
	if s.AccessSigner == nil || envelope.AccessToken == "" {
		return nil, nil, nil
	}
	p, _, err := s.verifyAccessSource(ctx, tx, envelope.AccessToken)
	if err != nil {
		return nil, nil, err
	}
	c := p.Claims
	if c.DeviceID != device || c.MessageID != envelope.MessageID || c.AgentID != envelope.AgentID || c.ConversationID != envelope.ConversationID || c.AgentVersionID != envelope.AgentVersionID {
		return nil, nil, ErrAccess
	}
	now := s.Now().Unix()
	if now >= c.BindBefore || now >= c.AccessLimit {
		return nil, nil, nil
	}
	window := s.AccessTimeout
	if window <= 0 {
		window = 24 * time.Hour
	}
	expires := min(now+int64(window/time.Second), c.AccessLimit)
	hash := access.Hash(envelope.AccessToken)
	return &hash, &expires, nil
}

func (s *Service) AttachAccess(ctx context.Context, p *protocol.ConversationMessage) error {
	if s.AccessSigner == nil {
		return nil
	}
	t, err := s.accessTarget(ctx, s.DB, p.MessageID, p.AgentID)
	if err != nil {
		return err
	}
	token, err := s.AccessSigner.Sign(*t.AccessClaims)
	if err != nil {
		return err
	}
	p.Access = &protocol.Access{Token: token, BindBefore: t.AccessClaims.BindBefore}
	return nil
}

func (s *Service) RecoverAccess(ctx context.Context, device, runID string) (*protocol.Access, error) {
	var r models.Run
	if err := s.DB.WithContext(ctx).Where("id=? AND device_id=?", runID, device).Take(&r).Error; err != nil {
		return nil, ErrAccess
	}
	if r.Namespace != workspace.ID(ctx) || r.AccessTokenHash == nil || r.AccessExpiresAt == nil || s.Now().Unix() >= *r.AccessExpiresAt || r.Status != "running" && r.Status != "waiting" {
		return nil, ErrAccess
	}
	t, err := s.accessTarget(ctx, s.DB, r.FirstMessageID, r.AgentID)
	if err != nil {
		return nil, err
	}
	token, err := s.AccessSigner.Sign(*t.AccessClaims)
	if err != nil {
		return nil, err
	}
	p, err := s.AccessForRequest(ctx, token)
	if err != nil || p.RunID != r.ID || p.Preparing {
		return nil, ErrAccess
	}
	return &protocol.Access{Token: token, ExpiresAt: *r.AccessExpiresAt}, nil
}

func (s *Service) AccessForEvent(ctx context.Context, device string, e protocol.ClientEvent) (string, *protocol.Access, error) {
	var event struct {
		Type  string `json:"type"`
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(e.Event, &event); err != nil {
		return "", nil, err
	}
	if event.Type != "accepted" {
		return "", nil, nil
	}
	a, err := s.RecoverAccess(ctx, device, event.RunID)
	if errors.Is(err, ErrAccess) || errors.Is(err, sql.ErrNoRows) {
		return event.RunID, nil, nil
	}
	if err != nil {
		return "", nil, fmt.Errorf("recover execution access: %w", err)
	}
	return event.RunID, a, nil
}
