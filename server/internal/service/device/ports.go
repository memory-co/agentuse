package device

import (
	"context"
	"errors"
	"fmt"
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

func portView(row models.DevicePort) agentuse.DevicePort {
	return agentuse.DevicePort{ID: row.ID, DeviceID: row.DeviceID, Name: row.Name, Port: row.Port, Enabled: row.Enabled,
		Visibility: agentuse.DeviceVisibility(row.Visibility), CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

func listPorts(q *gorm.DB) ([]agentuse.DevicePort, error) {
	var rows []models.DevicePort
	if err := q.Order("port").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]agentuse.DevicePort, len(rows))
	for i, row := range rows {
		out[i] = portView(row)
	}
	return out, nil
}

// EnabledPorts is for authenticated device connections in the bound workspace.
func (s *Service) EnabledPorts(ctx context.Context, deviceID string) ([]agentuse.DevicePort, error) {
	return listPorts(portQuery(ctx, s.DB, deviceID).Where("enabled = ?", true))
}

// Port sharing is independent of permission to use a device for execution.
func (s *Service) VisiblePorts(ctx context.Context, u agentuse.User, deviceID string) ([]agentuse.DevicePort, error) {
	var row models.Device
	if err := deviceQuery(ctx, s.DB).Where("id = ?", deviceID).Take(&row).Error; err != nil {
		return nil, database.RecordError(err)
	}
	q := portQuery(ctx, s.DB, deviceID)
	if row.UserID != u.ID {
		q = q.Where(&models.DevicePort{Visibility: string(agentuse.DeviceVisibilityWorkspace), Enabled: true})
	}
	return listPorts(q)
}

// ChangePort creates (empty id), replaces or removes (nil request) one port.
// Only the device owner may grant access to services on the machine.
func (s *Service) ChangePort(ctx context.Context, u agentuse.User, deviceID, id string, req *agentuse.DevicePortRequest) (agentuse.DevicePort, error) {
	var out agentuse.DevicePort
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	device, err := managedDevice(ctx, tx, u, deviceID)
	if err != nil {
		return out, err
	}
	if device.UserID != u.ID {
		return out, database.ErrNotFound
	}
	now := s.Now().Unix()
	row := models.DevicePort{WorkspaceID: device.WorkspaceID, DeviceID: deviceID, CreatedAt: now, Enabled: true, Visibility: string(agentuse.DeviceVisibilityPrivate)}
	if id != "" {
		if err := portQuery(ctx, tx, deviceID).Where("id = ?", id).Take(&row).Error; err != nil {
			return out, database.RecordError(err)
		}
	}
	if req == nil {
		if id == "" {
			return out, database.ErrNotFound
		}
		err = tx.Delete(&row).Error
	} else {
		if req.Port < 1 || req.Port > 65535 {
			return out, errors.New("port must be between 1 and 65535")
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = fmt.Sprintf("HTTP %d", req.Port)
		}
		if utf8.RuneCountInString(name) > 128 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return out, errors.New("invalid port name")
		}
		if req.Visibility != "" {
			if err := validateVisibility(req.Visibility); err != nil {
				return out, err
			}
			row.Visibility = string(req.Visibility)
		}
		if req.Enabled != nil {
			row.Enabled = *req.Enabled
		}
		var existing []int
		if err := portQuery(ctx, tx, deviceID).Where("id <> ?", id).Pluck("port", &existing).Error; err != nil {
			return out, err
		}
		if slices.Contains(existing, req.Port) {
			return out, errors.New("port already configured")
		}
		if id == "" {
			if len(existing) >= protocol.MaxDevicePorts {
				return out, fmt.Errorf("at most %d device ports", protocol.MaxDevicePorts)
			}
			row.ID = strings.ReplaceAll(uuid.NewString(), "-", "")
		}
		row.Name, row.Port, row.UpdatedAt = name, req.Port, now
		err = tx.Save(&row).Error
	}
	if err != nil {
		return out, err
	}
	if err = tx.Commit().Error; err != nil {
		return out, err
	}
	s.publishChange(device)
	return portView(row), nil
}

func (s *Service) NamespacePorts(ctx context.Context, u agentuse.User) ([]agentuse.DevicePort, error) {
	var rows []models.DevicePort
	err := s.DB.WithContext(ctx).Table("device_ports p").Select("p.*").
		Joins("JOIN devices d ON d.workspace_id=p.workspace_id AND d.id=p.device_id").
		Where("p.workspace_id=? AND (d.user_id=? OR (p.visibility=? AND p.enabled=?))", workspace.ID(ctx), u.ID, agentuse.DeviceVisibilityWorkspace, true).Order("p.device_id,p.port").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	ports := make([]agentuse.DevicePort, len(rows))
	for i, row := range rows {
		ports[i] = portView(row)
	}
	return ports, nil
}
