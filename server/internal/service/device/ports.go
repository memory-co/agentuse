package device

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func portQuery(ctx context.Context, db *gorm.DB, deviceID string) *gorm.DB {
	return db.WithContext(ctx).Model(&models.DevicePort{}).Where("workspace_id = ? AND device_id = ?", workspace.ID(ctx), deviceID)
}

func portView(row models.DevicePort, now int64) agentuse.DevicePort {
	if row.ExpiresAt > 0 && row.ExpiresAt <= now {
		row.Enabled = false
	}
	return agentuse.DevicePort{
		ID: row.ID, DeviceID: row.DeviceID, Name: row.Name, Port: row.Port, Enabled: row.Enabled,
		Visibility: agentuse.DeviceVisibility(row.Visibility), CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		TTLMinutes: row.TTLMinutes, ExpiresAt: row.ExpiresAt, ConversationID: row.ConversationID,
		ParentConversationID: row.ParentConversationID, AgentID: row.AgentID,
		DevicePath: "/" + url.PathEscape(row.WorkspaceID) + "/devices?device_id=" + url.QueryEscape(row.DeviceID),
	}
}

func activePorts(q *gorm.DB, now int64) *gorm.DB {
	return q.Where("enabled = ? AND (expires_at=0 OR expires_at>?)", true, now)
}

func listPorts(q *gorm.DB, now int64) ([]agentuse.DevicePort, error) {
	var rows []models.DevicePort
	if err := q.Order("port").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]agentuse.DevicePort, len(rows))
	for i, row := range rows {
		out[i] = portView(row, now)
	}
	return out, nil
}

// EnabledPorts is for authenticated device connections in the bound workspace.
func (s *Service) EnabledPorts(ctx context.Context, deviceID string) ([]agentuse.DevicePort, error) {
	now := s.Now().Unix()
	return listPorts(activePorts(portQuery(ctx, s.DB, deviceID), now), now)
}

// Port sharing is independent of permission to use a device for execution.
func (s *Service) VisiblePorts(ctx context.Context, u agentuse.User, deviceID string) ([]agentuse.DevicePort, error) {
	var row models.Device
	if err := deviceQuery(ctx, s.DB).Where("id = ?", deviceID).Take(&row).Error; err != nil {
		return nil, database.RecordError(err)
	}
	now := s.Now().Unix()
	q := portQuery(ctx, s.DB, deviceID)
	if row.UserID != u.ID {
		q = activePorts(q, now).Where("visibility=?", agentuse.DeviceVisibilityWorkspace)
	}
	return listPorts(q, now)
}

// ChangePort creates (empty id), replaces or removes (nil request) one port.
// Only the device owner may grant access to services on the machine.
func (s *Service) ChangePort(ctx context.Context, u agentuse.User, deviceID, id string, req *agentuse.DevicePortRequest) (agentuse.DevicePort, error) {
	return s.changePort(ctx, u, deviceID, id, req, "")
}

func (s *Service) changePort(ctx context.Context, u agentuse.User, deviceID, id string, req *agentuse.DevicePortRequest, conversation string) (agentuse.DevicePort, error) {
	var out agentuse.DevicePort
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	actor := models.DevicePortEvent{ActorType: "human", UserID: u.ID}
	var source models.Conversation
	now := s.Now().Unix()
	if conversation != "" {
		actor, source, err = s.runPortActor(ctx, tx, u, conversation)
		if err != nil {
			return out, err
		}
		if req == nil {
			var target models.DevicePort
			if err := activePorts(runPorts(tx, actor, source), now).Where("id=?", id).Take(&target).Error; err != nil {
				return out, database.RecordError(err)
			}
			deviceID = target.DeviceID
		} else {
			deviceID = actor.ActorDeviceID
		}
	}
	device, err := managedDevice(ctx, tx, u, deviceID)
	if err != nil {
		return out, err
	}
	if device.UserID != u.ID {
		return out, database.ErrNotFound
	}
	row := models.DevicePort{TTLMinutes: 60, WorkspaceID: device.WorkspaceID, DeviceID: deviceID, CreatedAt: now, Enabled: true, Visibility: string(agentuse.DeviceVisibilityPrivate)}
	q := portQuery(ctx, tx, deviceID)
	if id != "" {
		if err := q.Where("id=?", id).Take(&row).Error; err != nil {
			return out, database.RecordError(err)
		}
	} else if conversation != "" {
		err := q.Where("port=?", req.Port).Take(&row).Error
		if err == nil && (row.ConversationID != conversation || row.AgentID != actor.AgentID) {
			return out, errors.New("port already configured")
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return out, err
		}
	}
	var action string
	if row.Enabled && row.ExpiresAt > 0 && row.ExpiresAt <= now {
		if err := writePortEvent(tx, row, "expire", models.DevicePortEvent{ActorType: "system"}, now); err != nil {
			return out, err
		}
		row.Enabled = false
	}
	actor.ConversationID, actor.ParentConversationID = row.ConversationID, row.ParentConversationID
	if req == nil {
		if id == "" {
			return out, database.ErrNotFound
		}
		action = "delete"
		if conversation != "" {
			action = "close"
		}
		row.Enabled = false
		err = tx.Delete(&row).Error
	} else {
		action, err = configurePort(ctx, tx, &row, *req, source, actor.AgentID, now)
		if err != nil {
			return out, err
		}
		err = tx.Save(&row).Error
	}
	if err != nil {
		return out, err
	}
	if err = writePortEvent(tx, row, action, actor, now); err != nil {
		return out, err
	}
	if err = tx.Commit().Error; err != nil {
		return out, err
	}
	s.portChanged(device)
	return portView(row, now), nil
}

func configurePort(ctx context.Context, tx *gorm.DB, row *models.DevicePort, req agentuse.DevicePortRequest, source models.Conversation, agentID string, now int64) (string, error) {
	id := row.ID
	action := "update"
	if req.Port < 1 || req.Port > 65535 {
		return "", errors.New("port must be between 1 and 65535")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fmt.Sprintf("HTTP %d", req.Port)
	}
	if utf8.RuneCountInString(name) > 128 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", errors.New("invalid port name")
	}
	if req.Visibility != "" {
		if err := validateVisibility(req.Visibility); err != nil {
			return "", err
		}
		row.Visibility = string(req.Visibility)
	}
	wasEnabled := row.Enabled
	oldTTL := row.TTLMinutes
	if req.TTLMinutes != nil {
		row.TTLMinutes = *req.TTLMinutes
	}
	if row.TTLMinutes < 0 || row.TTLMinutes > 525600 || source.ID != "" && (row.TTLMinutes == 0 || row.TTLMinutes > 1440) {
		return "", errors.New("invalid port TTL in minutes")
	}
	if source.ID != "" {
		row.ConversationID, row.AgentID = source.ID, agentID
		if source.ParentConversationID != nil {
			row.ParentConversationID = *source.ParentConversationID
			row.ParentAgentID = *source.ParentAgentID
		}
	} else {
		// An explicit owner edit takes the port out of automation control.
		row.ConversationID, row.AgentID, row.ParentConversationID, row.ParentAgentID = "", "", "", ""
	}
	if req.Enabled != nil {
		row.Enabled = *req.Enabled
	}
	switch {
	case !row.Enabled:
		if id == "" {
			action = "create"
		} else if wasEnabled {
			action = "close"
		}
		row.ExpiresAt = 0
	case id == "" || !wasEnabled || row.Port != req.Port || oldTTL != row.TTLMinutes || source.ID != "":
		action = "open"
		if id != "" && wasEnabled && row.Port == req.Port {
			action = "renew"
		}
		row.ExpiresAt = 0
		if row.TTLMinutes > 0 {
			row.ExpiresAt = now + int64(row.TTLMinutes)*60
		}
	}
	var existing []int
	if err := portQuery(ctx, tx, row.DeviceID).Where("id <> ?", id).Pluck("port", &existing).Error; err != nil {
		return "", err
	}
	if slices.Contains(existing, req.Port) {
		return "", errors.New("port already configured")
	}
	if id == "" {
		if len(existing) >= protocol.MaxDevicePorts {
			return "", fmt.Errorf("at most %d device ports", protocol.MaxDevicePorts)
		}
		row.ID = strings.ReplaceAll(uuid.NewString(), "-", "")
	}
	row.Name, row.Port, row.UpdatedAt = name, req.Port, now
	return action, nil
}

func (s *Service) NamespacePorts(ctx context.Context, u agentuse.User) ([]agentuse.DevicePort, error) {
	var rows []models.DevicePort
	now := s.Now().Unix()
	err := s.DB.WithContext(ctx).Table("device_ports p").Select("p.*").
		Joins("JOIN devices d ON d.workspace_id=p.workspace_id AND d.id=p.device_id").
		Where("p.workspace_id=? AND (d.user_id=? OR (p.visibility=? AND p.enabled=? AND (p.expires_at=0 OR p.expires_at>?)))", workspace.ID(ctx), u.ID, agentuse.DeviceVisibilityWorkspace, true, now).Order("p.device_id,p.port").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	ports := make([]agentuse.DevicePort, len(rows))
	for i, row := range rows {
		ports[i] = portView(row, now)
	}
	return ports, nil
}
