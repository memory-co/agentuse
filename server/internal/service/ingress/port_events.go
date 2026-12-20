package ingress

import (
	"context"
	"encoding/json"
	"errors"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/nodequery"
	"github.com/memory-co/agentuse/server/internal/service/operation"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

func (s *Service) portChanged(d agentuse.Device) {
	s.PublishChange(d)
	if s.PortsChanged != nil {
		s.PortsChanged(d.WorkspaceID, d.ID)
	}
}

// Revalidate the accepted Run inside the mutation transaction. Neither a CLI
// flag nor a user-supplied conversation ID can establish an execution identity.
func (s *Service) runPortActor(ctx context.Context, tx *gorm.DB, u agentuse.User, conversation string) (portActor, models.Conversation, error) {
	var actor portActor
	var source models.Conversation
	p, err := s.Operations.Runs.AccessForRequestIn(ctx, tx, access.Credential(ctx))
	if err != nil || p.Preparing || p.Claims.AgentID == "" || workspace.OrDefault(p.Claims.WorkspaceID) != workspace.ID(ctx) || p.RunID == "" || p.Claims.ConversationID != conversation || p.UserID != u.ID {
		return actor, source, access.ErrAccess
	}
	if err := tx.Where("namespace=? AND id=? AND user_id=?", workspace.ID(ctx), conversation, u.ID).Take(&source).Error; err != nil {
		return actor, source, database.RecordError(err)
	}
	actor = portActor{
		Namespace: workspace.ID(ctx), ActorType: "ai", UserID: u.ID, AgentID: p.Claims.AgentID,
		ActorDeviceID: p.DeviceID, ActorConversationID: conversation, RunID: p.RunID,
	}
	return actor, source, nil
}

// Only a coordinating agent can also manage its direct children's previews.
func runPorts(tx *gorm.DB, actor portActor, source models.Conversation) *gorm.DB {
	devices := nodequery.Clients(tx, actor.Namespace).Select("id").Where("user_id=?", actor.UserID)
	q := nodequery.Previews(tx).Where("namespace=? AND device_id IN (?)", actor.Namespace, devices)
	if source.Mode == "collaborative" && source.ParentConversationID == nil {
		return q.Where("((conversation_id=? AND agent_id=?) OR (parent_conversation_id=? AND parent_agent_id=?))", source.ID, actor.AgentID, source.ID, actor.AgentID)
	}
	return q.Where("conversation_id=? AND agent_id=?", source.ID, actor.AgentID)
}

func (s *Service) ListRunPorts(ctx context.Context, u agentuse.User, conversation string) ([]agentuse.DevicePort, error) {
	tx := s.DB.WithContext(ctx)
	actor, source, err := s.runPortActor(ctx, tx, u, conversation)
	if err != nil {
		return nil, err
	}
	now := s.Now().Unix()
	return listPorts(activePorts(runPorts(tx, actor, source), now), now)
}

func (s *Service) OpenRunPort(ctx context.Context, u agentuse.User, conversation string, req agentuse.OpenRunPortRequest) (agentuse.DevicePort, error) {
	if conversation == "" {
		return agentuse.DevicePort{}, access.ErrAccess
	}
	db := s.DB.WithContext(ctx)
	actor, _, err := s.runPortActor(ctx, db, u, conversation)
	if err != nil {
		return agentuse.DevicePort{}, err
	}
	if req.NodeID == "" || req.Port < 1 || req.Port > 65535 {
		return agentuse.DevicePort{}, errors.New("report the workload first and specify node_id and port")
	}
	var n models.Node
	if err := db.Where("namespace=? AND id=? AND owner=?", actor.Namespace, req.NodeID, u.ID).Take(&n).Error; err != nil {
		return agentuse.DevicePort{}, database.RecordError(err)
	}
	if err := s.Nodes.CheckReportActor(ctx, db, n); err != nil {
		return agentuse.DevicePort{}, err
	}
	if err := s.Nodes.CheckWorkload(ctx, n, req.Port); err != nil {
		return agentuse.DevicePort{}, err
	}
	enabled := true
	return s.changePort(ctx, u, "", "", &agentuse.DevicePortRequest{Port: req.Port, Name: req.Name, TTLMinutes: req.TTLMinutes, Enabled: &enabled}, conversation, &n)
}

func (s *Service) CloseRunPort(ctx context.Context, u agentuse.User, conversation, id string) (agentuse.DevicePort, error) {
	if conversation == "" || id == "" {
		return agentuse.DevicePort{}, access.ErrAccess
	}
	return s.changePort(ctx, u, "", id, nil, conversation, nil)
}

type portActor struct {
	Namespace, ActorType, UserID, AgentID, RunID, ActorDeviceID, ActorConversationID string
	ConversationID, ParentConversationID                                             string
}

// Keep the target's provenance even if the operator is its coordinator or
// a human who takes over and clears the automation binding.
func (s *Service) writePortEvent(ctx context.Context, tx *gorm.DB, row models.PortPreview, action string, actor portActor) error {
	if row.ConversationID != "" {
		actor.ConversationID, actor.ParentConversationID = row.ConversationID, row.ParentConversationID
	}
	snapshot := models.PortSnapshot{
		NodeID: row.NodeID, DeviceID: row.DeviceID, PortID: row.ID, Name: row.Name, Port: row.Port,
		TTLMinutes: row.TTLMinutes, ExpiresAt: row.ExpiresAt, UserID: actor.UserID,
		ActorDeviceID: actor.ActorDeviceID, ActorConversationID: actor.ActorConversationID,
		ConversationID: actor.ConversationID, ParentConversationID: actor.ParentConversationID,
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	in := operation.Input{ResourceType: "node_port", ResourceID: row.TargetID, Action: action, Request: raw}
	// The implicit expiry that precedes a renewal belongs to the system,
	// independently of the caller who triggered the deadline check.
	if actor.ActorType == "system" {
		return s.Operations.RecordSystem(workspace.WithID(access.WithCredential(ctx, ""), row.Namespace), tx, "ingress-expiry", in)
	}
	if (actor.ActorType == "ai") != (access.Credential(ctx) != "") {
		return access.ErrAccess
	}
	return s.Operations.Record(ctx, tx, agentuse.User{ID: actor.UserID}, in)
}

func (s *Service) PortHistory(ctx context.Context, u agentuse.User, deviceID string) ([]agentuse.DevicePortEvent, error) {
	var d nodequery.Client
	db := s.DB.WithContext(ctx)
	if err := nodequery.Clients(db, workspace.ID(ctx)).Where("id=? AND user_id=?", deviceID, u.ID).Take(&d).Error; err != nil {
		return nil, database.RecordError(err)
	}
	events := []agentuse.DevicePortEvent{}
	if d.NodeID == nil || !d.TargetLocked {
		return events, nil
	}
	// No join to a live port: closed and deleted targets remain auditable.
	expr := "json_extract(request,'$.device_id')"
	switch db.Dialector.Name() {
	case "postgres":
		expr = "request->>'device_id'"
	case "mysql":
		expr = "JSON_UNQUOTE(JSON_EXTRACT(request,'$.device_id'))"
	}
	var ops []models.Operation
	if err := db.Where("namespace=? AND resource_type=?", workspace.ID(ctx), "node_port").Where(expr+" = ?", deviceID).Order("created_at DESC,id DESC").Limit(100).Find(&ops).Error; err != nil {
		return nil, err
	}
	for _, op := range ops {
		if op.Request == nil {
			return nil, errors.New("missing port operation snapshot")
		}
		var event agentuse.DevicePortEvent
		if err := json.Unmarshal([]byte(*op.Request), &event); err != nil {
			return nil, err
		}
		event.ID, event.Action, event.CreatedAt = op.ID, op.Action, op.CreatedAt
		switch op.ActorType {
		case "agent":
			event.ActorType, event.AgentID, event.RunID = "ai", op.ActorID, op.RunID
		case "user":
			event.ActorType, event.UserID = "human", op.ActorID
		case "system":
			event.ActorType = "system"
		}
		events = append(events, event)
	}
	return events, nil
}

func (s *Service) RecordPortPreview(ctx context.Context, u agentuse.User, id string) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var row models.PortPreview
	now := s.Now().Unix()
	if err := activePorts(nodequery.Previews(tx), now).Where("namespace=? AND id=?", workspace.ID(ctx), id).Take(&row).Error; err != nil {
		return database.RecordError(err)
	}
	var owner string
	if err = nodequery.Clients(tx, row.Namespace).Select("user_id").Where("id=?", row.DeviceID).Take(&owner).Error; err != nil {
		return database.RecordError(err)
	}
	ok, err := s.Permissions.Can(ctx, tx, u.ID, permission.Resource{Kind: permission.Port, ID: id, Owner: owner}, permission.Use)
	if err != nil {
		return err
	}
	if !ok {
		return database.ErrNotFound
	}
	if err := s.writePortEvent(ctx, tx, row, "preview", portActor{ActorType: "human", UserID: u.ID}); err != nil {
		return err
	}
	return tx.Commit().Error
}

func (s *Service) ClearPorts(ctx context.Context, tx *gorm.DB, userID, deviceID, action string) error {
	var rows []models.PortPreview
	if err := portQuery(ctx, tx, deviceID).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		if err := s.Permissions.DeleteAccess(ctx, tx, permission.Port, row.ID); err != nil {
			return err
		}
		if err := s.remove(tx, row); err != nil {
			return err
		}
		if err := s.writePortEvent(ctx, tx, row, action, portActor{ActorType: "human", UserID: userID}); err != nil {
			return err
		}
	}
	return nil
}

// Access checks enforce the deadline independently of this cleanup loop.
// Re-read under the write lock so a renewed port cannot be closed by a stale scan.
func (s *Service) ExpirePorts(ctx context.Context) error {
	now := s.Now().Unix()
	due := func(db *gorm.DB) *gorm.DB {
		return nodequery.Previews(db).Where("enabled=? AND expires_at>0 AND expires_at<=?", true, now)
	}
	var ids []string
	if err := due(s.DB.WithContext(ctx)).Limit(256).Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
		return err
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var rows []models.PortPreview
	if err := due(tx).Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return err
	}
	devices := map[string]agentuse.Device{}
	for _, row := range rows {
		if row.ConversationID != "" {
			if err = s.Permissions.DeleteAccess(workspace.WithID(ctx, row.Namespace), tx, permission.Port, row.ID); err != nil {
				return err
			}
			err = s.remove(tx, row)
		} else {
			err = tx.Model(&models.Ingress{}).Where("namespace=? AND id=?", row.Namespace, row.ID).Updates(map[string]any{"desired_state": "Closed", "phase": "Expired", "updated_at": now}).Error
		}
		if err != nil {
			return err
		}
		if err := s.writePortEvent(ctx, tx, row, "expire", portActor{ActorType: "system"}); err != nil {
			return err
		}
		if _, ok := devices[row.DeviceID]; !ok {
			var d nodequery.Client
			if err := nodequery.Clients(tx, row.Namespace).Where("id=?", row.DeviceID).Take(&d).Error; err != nil {
				return err
			}
			devices[row.DeviceID] = agentuse.Device{ID: d.ID, WorkspaceID: d.Namespace, UserID: d.UserID}
		}
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	for _, d := range devices {
		s.portChanged(d)
	}
	return nil
}

// RemoveReportedPorts runs under the same metadata lock as node retirement.
func (s *Service) RemoveReportedPorts(ctx context.Context, tx *gorm.DB, n models.Node) error {
	var rows []models.PortPreview
	if err := portQuery(ctx, tx, n.Status.DeviceID).Where("node_id=?", n.ID).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		if err := s.Permissions.DeleteAccess(ctx, tx, permission.Port, row.ID); err != nil {
			return err
		}
		if err := s.remove(tx, row); err != nil {
			return err
		}
		if err := s.writePortEvent(ctx, tx, row, "exit", portActor{ActorType: "system"}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) ReportedPortsChanged(n models.Node) {
	s.portChanged(agentuse.Device{ID: n.Status.DeviceID, WorkspaceID: n.Namespace, UserID: n.Owner})
}
