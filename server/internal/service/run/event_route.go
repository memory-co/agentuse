package run

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/adapterarchive"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func (s *Service) resolveEventRoute(ctx context.Context, device string, e *protocol.ClientEvent) error {
	tq := database.MessageTargets(s.DB, "m", "t")

	var raw struct {
		Type  string `json:"type"`
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(e.Event, &raw); err != nil {
		return err
	}
	var route struct {
		ConversationID, AgentID, AgentVersionID, Harness, HarnessRevision string
		Dispatch                                                          protocol.ConversationMessage `gorm:"serializer:json"`
	}
	if raw.Type == "accepted" || (raw.Type == "log" && e.MessageID != "") {
		if e.MessageID == "" || e.AgentID == "" {
			return fmt.Errorf("source message and Agent required")
		}
		err := dispatched(s.DB.WithContext(ctx), tq, e.MessageID, e.AgentID, device).Table(tq.From).
			Joins("LEFT JOIN v2_device_harnesses h ON h.device_id=? AND h.harness=?", device, gorm.Expr(tq.Harness)).
			Select("m.conversation_id,? AS agent_id,? AS agent_version_id,? AS harness,? AS dispatch,h.harness_revision",
				gorm.Expr(tq.Key), gorm.Expr(tq.Version), gorm.Expr(tq.Harness), gorm.Expr(tq.Dispatch)).
			Take(&route).Error
		if err != nil {
			return database.RecordError(err)
		}
		if route.Dispatch.HarnessRevision != "" {
			route.HarnessRevision = route.Dispatch.HarnessRevision
			// A previously accepted session can keep its adapter after the
			// endpoint switches the default for newly opened sessions.
			err := s.DB.WithContext(ctx).Model(&models.Run{}).Select("harness_revision").
				Where("device_id=? AND conversation_id=? AND agent_version_id=? AND session_id=?", device, route.ConversationID, route.AgentVersionID, e.SessionID).
				Order("created_at").Limit(1).Row().Scan(&route.HarnessRevision)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if e.Revision != "" && e.Revision != route.HarnessRevision {
				return fmt.Errorf("event harness revision conflicts with delivery or session")
			}
		}
	} else {
		err := s.DB.WithContext(ctx).Model(&models.Run{}).Select("conversation_id,agent_id,agent_version_id,harness,harness_revision").
			Where("device_id=? AND session_id=? AND id=?", device, e.SessionID, raw.RunID).Take(&route).Error
		if errors.Is(err, gorm.ErrRecordNotFound) && raw.Type == "log" {
			for _, model := range []any{&models.Run{}, &models.RunEvent{}} {
				err = s.DB.WithContext(ctx).Model(model).Select("conversation_id,agent_id,agent_version_id").
					Where("device_id=? AND session_id=?", device, e.SessionID).Take(&route).Error
				if !errors.Is(err, gorm.ErrRecordNotFound) {
					break
				}
			}
		}
		if err != nil {
			return database.RecordError(err)
		}
	}
	if e.ConversationID != "" && e.ConversationID != route.ConversationID ||
		e.AgentID != "" && e.AgentID != route.AgentID ||
		e.AgentVersionID != "" && e.AgentVersionID != route.AgentVersionID ||
		e.Harness != "" && route.Harness != "" && e.Harness != route.Harness {
		return fmt.Errorf("event route conflict")
	}
	e.ConversationID = route.ConversationID
	e.AgentID = route.AgentID
	e.AgentVersionID = route.AgentVersionID
	if e.Harness == "" {
		e.Harness = route.Harness
	}
	if adapterarchive.BuiltinName(e.Harness) {
		e.Revision = ""
	} else if e.Revision == "" {
		e.Revision = route.HarnessRevision
	}
	return nil
}

// CheckSessionRoute also covers sessions with no remaining live events.
func CheckSessionRoute(tx *gorm.DB, device, session, conversation, agent, version string) error {
	for _, model := range []any{&models.Run{}, &models.RunEvent{}} {
		var conflicts int64
		if err := tx.Model(model).Where("device_id=? AND session_id=?", device, session).
			Where("conversation_id<>? OR agent_id<>? OR agent_version_id<>?", conversation, agent, version).Count(&conflicts).Error; err != nil {
			return err
		}
		if conflicts != 0 {
			return fmt.Errorf("client session route conflict")
		}
	}
	return nil
}
