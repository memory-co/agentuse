package run

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/memory-co/agentuse/internal/adapterarchive"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/server/internal/database"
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
	var conversation, agent, version, harness, revision string
	if raw.Type == "accepted" || (raw.Type == "log" && e.MessageID != "") {
		if e.MessageID == "" || e.AgentID == "" {
			return fmt.Errorf("source message and Agent required")
		}
		var dispatch string
		err := database.Row(ctx, s.DB, `SELECT m.conversation_id,`+tq.Key+`,`+tq.Version+`,`+tq.Harness+`,
			COALESCE((SELECT harness_revision FROM device_harnesses h WHERE h.device_id=`+tq.Device+` AND h.harness=`+tq.Harness+`),''),`+
			tq.Dispatch+` FROM `+tq.From+` WHERE m.id=? AND `+tq.Key+`=? AND `+tq.Device+`=? AND `+tq.Dispatched,
			e.MessageID, e.AgentID, device).Scan(&conversation, &agent, &version, &harness, &revision, &dispatch)
		if err != nil {
			return err
		}
		var delivered protocol.ConversationMessage
		if err := json.Unmarshal([]byte(dispatch), &delivered); err != nil {
			return err
		}
		if delivered.HarnessRevision != "" {
			revision = delivered.HarnessRevision
			// A previously accepted session can keep its adapter after the
			// endpoint switches the default for newly opened sessions.
			err := database.Row(ctx, s.DB, `SELECT harness_revision FROM runs
				WHERE device_id=? AND conversation_id=? AND agent_version_id=? AND session_id=? ORDER BY created_at LIMIT 1`,
				device, conversation, version, e.SessionID).Scan(&revision)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if e.Revision != "" && e.Revision != revision {
				return fmt.Errorf("event harness revision conflicts with delivery or session")
			}
		}
	} else {
		err := database.Row(ctx, s.DB, `SELECT conversation_id,agent_id,agent_version_id,harness,harness_revision FROM runs WHERE device_id=? AND session_id=? AND id=?`, device, e.SessionID, raw.RunID).Scan(&conversation, &agent, &version, &harness, &revision)
		if err != nil && raw.Type == "log" {
			err = database.Row(ctx, s.DB, `SELECT conversation_id,agent_id,agent_version_id,'','' FROM run_events WHERE device_id=? AND session_id=? LIMIT 1`, device, e.SessionID).Scan(&conversation, &agent, &version, &harness, &revision)
		}
		if err != nil {
			return err
		}
	}
	if e.ConversationID != "" && e.ConversationID != conversation || e.AgentID != "" && e.AgentID != agent || e.AgentVersionID != "" && e.AgentVersionID != version || e.Harness != "" && harness != "" && e.Harness != harness {
		return fmt.Errorf("event route conflict")
	}
	e.ConversationID = conversation
	e.AgentID = agent
	e.AgentVersionID = version
	if e.Harness == "" {
		e.Harness = harness
	}
	if adapterarchive.BuiltinName(e.Harness) {
		e.Revision = ""
	} else if e.Revision == "" {
		e.Revision = revision
	}
	return nil
}
