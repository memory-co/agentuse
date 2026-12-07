package device

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
)

// CheckRuntime verifies the Agent owner's access and the selected harness.
// Offline devices can still receive queued work when they reconnect.
func (s *Service) CheckRuntime(ctx context.Context, q *gorm.DB, ownerID, deviceID, harness string) error {
	var available, enabled sql.NullBool
	err := database.Row(ctx, q, `SELECT h.available,h.enabled FROM devices d
		LEFT JOIN device_harnesses h ON h.device_id=d.id AND h.workspace_id=d.workspace_id AND h.harness=?
		WHERE d.id=? AND d.workspace_id=? AND (d.user_id=? OR d.visibility=?)`,
		harness, deviceID, workspace.ID(ctx), ownerID, agentuse.DeviceVisibilityWorkspace).Scan(&available, &enabled)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("%w: 设备已不可用或未向智能体所有者共享，请选择可用的设备", ErrRuntimeUnavailable)
	case err != nil:
		return err
	case !available.Valid:
		return fmt.Errorf("%w:device %s 上没有 harness %s", ErrRuntimeUnavailable, deviceID, harness)
	case !available.Bool:
		return fmt.Errorf("%w:device %s 最近一次连上时没检测到 harness %s,请在那台电脑上装好后重启 device", ErrRuntimeUnavailable, deviceID, harness)
	case !enabled.Bool:
		return fmt.Errorf("%w:device %s 上没有开启 harness %s,请先在 device 页面打开它", ErrRuntimeUnavailable, deviceID, harness)
	}
	return nil
}

var ErrRuntimeUnavailable = errors.New("harness 不可用")
