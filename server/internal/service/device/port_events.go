package device

import (
	"context"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

func (s *Service) portChanged(d agentuse.Device) {
	s.publishChange(d)
	if s.PortsChanged != nil {
		s.PortsChanged(d.WorkspaceID, d.ID)
	}
}

// Revalidate the accepted Run inside the mutation transaction. Neither a CLI
// flag nor a user-supplied conversation ID can establish an execution identity.
func (s *Service) runPortActor(ctx context.Context, tx *gorm.DB, u agentuse.User, conversation string) (models.DevicePortEvent, models.Conversation, error) {
	var actor models.DevicePortEvent
	var source models.Conversation
	p, err := s.Runs.AccessForRequestIn(ctx, tx, access.Credential(ctx))
	if err != nil || p.Preparing || p.RunID == "" || p.Claims.ConversationID != conversation || p.UserID != u.ID {
		return actor, source, access.ErrAccess
	}
	if err := tx.Where("workspace_id=? AND id=? AND user_id=?", workspace.ID(ctx), conversation, u.ID).Take(&source).Error; err != nil {
		return actor, source, database.RecordError(err)
	}
	actor = models.DevicePortEvent{
		WorkspaceID: workspace.ID(ctx), ActorType: "ai", UserID: u.ID, AgentID: p.Claims.AgentID,
		ActorDeviceID: p.DeviceID, ActorConversationID: conversation, RunID: p.RunID,
	}
	return actor, source, nil
}

// Only a coordinating agent can also manage its direct children's previews.
func runPorts(tx *gorm.DB, actor models.DevicePortEvent, source models.Conversation) *gorm.DB {
	devices := tx.Model(&models.Device{}).Select("id").Where("workspace_id=? AND user_id=?", actor.WorkspaceID, actor.UserID)
	q := tx.Model(&models.DevicePort{}).Where("workspace_id=? AND device_id IN (?)", actor.WorkspaceID, devices)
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
	enabled := true
	return s.changePort(ctx, u, "", "", &agentuse.DevicePortRequest{Port: req.Port, Name: req.Name, TTLMinutes: req.TTLMinutes, Enabled: &enabled}, conversation)
}

func (s *Service) CloseRunPort(ctx context.Context, u agentuse.User, conversation, id string) (agentuse.DevicePort, error) {
	if conversation == "" || id == "" {
		return agentuse.DevicePort{}, access.ErrAccess
	}
	return s.changePort(ctx, u, "", id, nil, conversation)
}

func writePortEvent(tx *gorm.DB, row models.DevicePort, action string, event models.DevicePortEvent, now int64) error {
	event.WorkspaceID, event.DeviceID, event.PortID = row.WorkspaceID, row.DeviceID, row.ID
	event.Name, event.Port = row.Name, row.Port
	event.Action, event.CreatedAt, event.TTLMinutes, event.ExpiresAt = action, now, row.TTLMinutes, row.ExpiresAt
	if row.ConversationID != "" {
		event.ConversationID, event.ParentConversationID = row.ConversationID, row.ParentConversationID
	}
	return tx.Create(&event).Error
}

func (s *Service) PortHistory(ctx context.Context, u agentuse.User, deviceID string) ([]agentuse.DevicePortEvent, error) {
	d, err := managedDevice(ctx, s.DB, u, deviceID)
	if err != nil {
		return nil, err
	}
	if d.UserID != u.ID {
		return nil, database.ErrNotFound
	}
	events := []agentuse.DevicePortEvent{}
	err = s.DB.WithContext(ctx).Model(&models.DevicePortEvent{}).Where("workspace_id=? AND device_id=?", workspace.ID(ctx), deviceID).Order("id DESC").Limit(100).Find(&events).Error
	return events, err
}

func (s *Service) RecordPortPreview(ctx context.Context, u agentuse.User, id string) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var row models.DevicePort
	now := s.Now().Unix()
	if err := activePorts(tx.Model(&models.DevicePort{}), now).Where("workspace_id=? AND id=?", workspace.ID(ctx), id).Take(&row).Error; err != nil {
		return database.RecordError(err)
	}
	var owner string
	if err = tx.Model(&models.Device{}).Select("user_id").Where("workspace_id=? AND id=?", row.WorkspaceID, row.DeviceID).Take(&owner).Error; err != nil {
		return database.RecordError(err)
	}
	ok, err := s.Permissions.Can(ctx, tx, u.ID, permission.Resource{Kind: permission.Port, ID: id, Owner: owner}, permission.Use)
	if err != nil {
		return err
	}
	if !ok {
		return database.ErrNotFound
	}
	if err := writePortEvent(tx, row, "preview", models.DevicePortEvent{ActorType: "human", UserID: u.ID}, now); err != nil {
		return err
	}
	return tx.Commit().Error
}

func (s *Service) clearPorts(ctx context.Context, tx *gorm.DB, userID, deviceID, action string) error {
	var rows []models.DevicePort
	if err := portQuery(ctx, tx, deviceID).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		if err := s.Permissions.DeleteAccess(ctx, tx, permission.Port, row.ID); err != nil {
			return err
		}
		if err := writePortEvent(tx, row, action, models.DevicePortEvent{ActorType: "human", UserID: userID}, s.Now().Unix()); err != nil {
			return err
		}
	}
	return portQuery(ctx, tx, deviceID).Delete(&models.DevicePort{}).Error
}

// Access checks enforce the deadline independently of this cleanup loop.
// Re-read under the write lock so a renewed port cannot be closed by a stale scan.
func (s *Service) ExpirePorts(ctx context.Context) error {
	now := s.Now().Unix()
	due := func(db *gorm.DB) *gorm.DB {
		return db.Model(&models.DevicePort{}).Where("enabled=? AND expires_at>0 AND expires_at<=?", true, now)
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
	var rows []models.DevicePort
	if err := due(tx).Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return err
	}
	devices := map[string]agentuse.Device{}
	for _, row := range rows {
		if row.ConversationID != "" {
			if err = s.Permissions.DeleteAccess(workspace.WithID(ctx, row.WorkspaceID), tx, permission.Port, row.ID); err != nil {
				return err
			}
			err = tx.Delete(&row).Error
		} else {
			err = tx.Model(&row).Updates(map[string]any{"enabled": false, "updated_at": now}).Error
		}
		if err != nil {
			return err
		}
		if err := writePortEvent(tx, row, "expire", models.DevicePortEvent{ActorType: "system"}, now); err != nil {
			return err
		}
		if _, ok := devices[row.DeviceID]; !ok {
			var d models.Device
			if err := tx.Where("workspace_id=? AND id=?", row.WorkspaceID, row.DeviceID).Take(&d).Error; err != nil {
				return err
			}
			devices[row.DeviceID] = agentuse.Device{ID: d.ID, WorkspaceID: d.WorkspaceID, UserID: d.UserID}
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
