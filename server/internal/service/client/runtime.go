package client

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

// The right to use a runtime belongs to one installation. Device inventory
// permissions (including administrator visibility) do not grant execution.
func usableHarnesses(ctx context.Context, q *gorm.DB, user string) *gorm.DB {
	return q.WithContext(ctx).Table("v2_node_harnesses h").
		Where("h.namespace=?", workspace.ID(ctx)).
		Where(permission.Allowed(q, permission.DeviceHarness, "h", "user_id", user, permission.Use))
}

// CheckRuntime authorizes the Agent owner. Offline installations may queue work.
func (s *Service) CheckRuntime(ctx context.Context, q *gorm.DB, ownerID, deviceID, harness string) error {
	var available bool
	err := usableHarnesses(ctx, q, ownerID).Select("h.available").
		Where("h.device_id=? AND h.harness=?", deviceID, harness).Row().Scan(&available)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("%w: 执行器不存在或未向智能体所有者共享", ErrRuntimeUnavailable)
	case err != nil:
		return err
	case !available:
		return fmt.Errorf("%w: 设备 %s 最近一次连接时未检测到 %s", ErrRuntimeUnavailable, deviceID, harness)
	}
	return nil
}

// ListRuntimeDevices lets a member discover shared installations without
// requiring or disclosing access to the host's inventory, IPs or other CLIs.
func (s *Service) ListRuntimeDevices(ctx context.Context, u agentuse.User) ([]agentuse.RuntimeDevice, error) {
	var rows []struct {
		DeviceID, Name, UserID, Status, Harness, Models string
		DefaultModel                                    *string
		Available                                       bool
		Shared                                          bool
	}
	public := permission.Allowed(s.DB, permission.DeviceHarness, "h", "", "", permission.Use)
	err := usableHarnesses(ctx, s.DB, u.ID).
		Select("h.device_id,d.name,d.owner AS user_id,d.client_status AS status,h.harness,h.available,h.models,h.default_model,(?) AS shared", public).
		Joins("JOIN v2_nodes d ON d.client_id=h.device_id AND d.namespace=h.namespace AND d.client_public_key_hash IS NOT NULL").
		Order("d.created_at,h.device_id,h.harness").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := []agentuse.RuntimeDevice{}
	for _, row := range rows {
		if len(out) == 0 || out[len(out)-1].ID != row.DeviceID {
			out = append(out, agentuse.RuntimeDevice{ID: row.DeviceID, Name: row.Name, UserID: row.UserID, Status: row.Status})
		}
		d := &out[len(out)-1]
		runtime := agentuse.RuntimeHarness{Harness: row.Harness, Available: row.Available, Scope: harnessScope(row.Shared)}
		if err := json.Unmarshal([]byte(row.Models), &runtime.Models); err != nil {
			return nil, err
		}
		runtime.DefaultModel = row.DefaultModel
		d.Harnesses = append(d.Harnesses, runtime)
	}
	return out, nil
}

var ErrRuntimeUnavailable = errors.New("harness 不可用")
