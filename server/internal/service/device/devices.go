package device

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/memory-co/agentuse/internal/workspace"
	"strings"

	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/internal/securews"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/notification"
	"gorm.io/gorm/clause"
)

// CreateDevice provisions a device key and returns its private body for import.
func (s *Service) CreateDevice(ctx context.Context, userID, name string) (agentuse.Device, error) {
	token, keyHash, err := securews.GenerateDeviceKey()
	if err != nil {
		return agentuse.Device{}, err
	}
	d := agentuse.Device{
		WorkspaceID: workspace.ID(ctx),
		ID:          identity.NewID("dev_"),
		UserID:      userID,
		Name:        strings.TrimSpace(name),
		SetupToken:  token,
		Status:      agentuse.DevicePending,
		CreatedAt:   s.Now().Unix(),
	}
	_, err = database.Exec(ctx, s.DB,
		database.CreateDeviceInsert,
		workspace.ID(ctx), d.ID, d.UserID, d.Name, keyHash, d.Status, d.CreatedAt)
	if err == nil {
		s.Changes.Publish(notification.Change{WorkspaceID: workspace.ID(ctx), Resource: "devices", ID: d.ID}, d.UserID)
	}
	return d, err
}

// resetDeviceSetup replaces the device key and revokes all previous certificates.
func (s *Service) resetDeviceSetup(ctx context.Context, u agentuse.User, id string) (agentuse.Device, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return agentuse.Device{}, err
	}
	defer tx.Rollback()
	query := database.ResetDeviceSetupSelect + " AND workspace_id=?"
	args := []any{id, workspace.ID(ctx)}
	if !u.IsAdmin() {
		query += database.ResetDeviceSetupClause
		args = append(args, u.ID)
	}
	var one int
	if err = database.Row(ctx, tx, query, args...).Scan(&one); errors.Is(err, sql.ErrNoRows) {
		return agentuse.Device{}, database.ErrNotFound
	} else if err != nil {
		return agentuse.Device{}, err
	}
	if err := s.revokeCertificates(ctx, tx, id); err != nil {
		return agentuse.Device{}, err
	}
	if err = s.ConversationService.RetireDeviceMessages(ctx, tx, id, "device 已重置，请重新发送任务"); err != nil {
		return agentuse.Device{}, err
	}
	token, keyHash, err := securews.GenerateDeviceKey()
	if err != nil {
		return agentuse.Device{}, err
	}
	if _, err = database.Exec(ctx, tx, database.ResetDeviceSetupUpdate, keyHash, agentuse.DevicePending, id); err != nil {
		return agentuse.Device{}, err
	}
	if err = tx.Commit().Error; err != nil {
		return agentuse.Device{}, err
	}
	d, err := s.GetDevice(ctx, u, id)
	if err == nil {
		d.SetupToken = token
	}
	return d, err
}

func (s *Service) scanDevice(row database.Scanner) (agentuse.Device, error) {
	return database.ScanDevice(row)
}

// GetDevice 取一台 device 及其 harness 列表;非 admin 只能看自己的。
func (s *Service) GetDevice(ctx context.Context, u agentuse.User, id string) (agentuse.Device, error) {
	q := database.DeviceCols + database.GetDeviceClause + " AND workspace_id=?"
	args := []any{id, workspace.ID(ctx)}
	if !u.IsAdmin() {
		q += database.GetDeviceClause2
		args = append(args, u.ID)
	}
	d, err := s.scanDevice(database.Row(ctx, s.DB, q, args...))
	if err != nil {
		return d, err
	}
	harnesses, err := s.deviceHarnesses(ctx, database.GetDeviceClause3, d.ID)
	d.Harnesses = harnesses
	if err == nil {
		d.Capabilities, err = s.deviceCapabilities(ctx, d.ID)
	}
	return d, err
}

// ListDevices 列出用户的 device;admin 看所有人的。
func (s *Service) ListDevices(ctx context.Context, u agentuse.User) ([]agentuse.Device, error) {
	q := database.DeviceCols + " WHERE workspace_id=?"
	args := []any{workspace.ID(ctx)}
	if !u.IsAdmin() {
		q += database.GetDeviceClause2
		args = append(args, u.ID)
	}
	rows, err := database.Rows(ctx, s.DB, q+database.ListDevicesClause2, args...)
	if err != nil {
		return nil, err
	}
	out := []agentuse.Device{}
	byID := map[string]int{}
	for rows.Next() {
		d, err := s.scanDevice(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		byID[d.ID] = len(out)
		out = append(out, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	where, aargs := "WHERE workspace_id=?", []any{workspace.ID(ctx)}
	if !u.IsAdmin() {
		where += " AND user_id=?"
		aargs = append(aargs, u.ID)
	}
	harnesses, err := s.deviceHarnesses(ctx, where, aargs...)
	if err != nil {
		return nil, err
	}
	for _, a := range harnesses {
		if i, ok := byID[a.DeviceID]; ok {
			out[i].Harnesses = append(out[i].Harnesses, a)
		}
	}
	for i := range out {
		caps, e := s.deviceCapabilities(ctx, out[i].ID)
		if e != nil {
			return nil, e
		}
		out[i].Capabilities = caps
	}
	return out, nil
}

func (s *Service) deviceHarnesses(ctx context.Context, where string, args ...any) ([]agentuse.DeviceHarness, error) {
	rows, err := database.Rows(ctx, s.DB,
		database.DeviceHarnessesSelect+where+database.DeviceHarnessesClause, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []agentuse.DeviceHarness{}
	for rows.Next() {
		var a agentuse.DeviceHarness
		var ver sql.NullString
		var capabilities string
		if err := rows.Scan(&a.DeviceID, &a.UserID, &a.Harness, &ver, &a.HarnessRevision, &capabilities, &a.Available, &a.Enabled, &a.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(capabilities), &a.Capabilities); err != nil {
			return nil, err
		}
		a.Version = ver.String
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteDevice revokes credentials without manufacturing native run results.
func (s *Service) deleteDevice(ctx context.Context, u agentuse.User, id string) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := database.DeleteDeviceDelete + " AND workspace_id=?"
	args := []any{id, workspace.ID(ctx)}
	if !u.IsAdmin() {
		q += database.DeleteDeviceClause
		args = append(args, u.ID)
	}
	var one int
	check := strings.Replace(q, database.DeleteDeviceDelete2, database.DeleteDeviceSelect, 1)
	if err := database.Row(ctx, tx, check, args...).Scan(&one); errors.Is(err, sql.ErrNoRows) {
		return database.ErrNotFound
	} else if err != nil {
		return err
	}
	if err := s.revokeCertificates(ctx, tx, id); err != nil {
		return err
	}
	if err := s.ConversationService.RetireDeviceMessages(ctx, tx, id, "device 已删除"); err != nil {
		return err
	}

	for _, query := range []string{`DELETE FROM device_harnesses WHERE device_id=?`, `DELETE FROM device_capabilities WHERE device_id=?`} {
		if _, err := database.Exec(ctx, tx, query, id); err != nil {
			return err
		}
	}
	if err := s.ConversationService.DetachDeviceAttachments(ctx, tx, id); err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, q, args...); err != nil {
		return err
	}
	return tx.Commit().Error
}

// DeviceConnected 处理 device 连上:标在线，按上报更新 device_harnesses。
// 上报里有的标 available=1 并保留原来的 enabled;没上报的标 available=0。
// Harness 标识直接来自 client；server 不维护适配器注册表或原生执行配置。
func (s *Service) DeviceConnected(ctx context.Context, d agentuse.Device, reported []ReportedHarness, caps ...[]string) (ignored []string, err error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := database.Exec(ctx, tx, database.DeviceConnectedDelete, d.ID); err != nil {
		return nil, err
	}
	if len(caps) > 0 {
		for _, c := range caps[0] {
			if err := tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&models.DeviceCapability{WorkspaceID: workspace.ID(ctx), DeviceID: d.ID, Capability: c}).Error; err != nil {
				return nil, err
			}
		}
	}
	now := s.Now().Unix()
	if _, err := database.Exec(ctx, tx, database.DeviceConnectedUpdate, agentuse.DeviceOnline, now, d.ClientVersion, d.ID); err != nil {
		return nil, err
	}
	if _, err := database.Exec(ctx, tx, database.DeviceConnectedUpdate2, now, d.ID); err != nil {
		return nil, err
	}
	for _, a := range reported {
		if strings.TrimSpace(a.Name) == "" || len(a.Name) > 128 || len(a.Version) > 512 {
			return nil, fmt.Errorf("invalid reported harness identity")
		}
		capabilities, err := capabilityNames(a.Capabilities)
		if err != nil {
			return nil, err
		}
		encoded, _ := json.Marshal(capabilities)
		if err := tx.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "device_id"}, {Name: "harness"}}, DoUpdates: clause.AssignmentColumns([]string{"version", "harness_revision", "capabilities", "available", "updated_at"})}).Create(&models.DeviceHarness{WorkspaceID: workspace.ID(ctx), DeviceID: d.ID, UserID: d.UserID, Harness: a.Name, Version: &a.Version, HarnessRevision: models.Text(a.Revision), Capabilities: models.JSON(encoded), Available: 1, UpdatedAt: now}).Error; err != nil {
			return nil, err
		}
	}

	err = tx.Commit().Error
	if err == nil {
		s.Changes.Publish(notification.Change{WorkspaceID: workspace.ID(ctx), Resource: "devices", ID: d.ID}, d.UserID)
	}
	return ignored, err
}

func (s *Service) DeviceDisconnected(ctx context.Context, id string) error {
	_, err := database.Exec(ctx, s.DB, database.DeviceDisconnectedUpdate,
		agentuse.DeviceOffline, s.Now().Unix(), id, agentuse.DeviceOnline)
	if err == nil {
		if d, e := s.GetDevice(ctx, agentuse.User{Role: agentuse.RoleAdmin}, id); e == nil {
			s.Changes.Publish(notification.Change{WorkspaceID: workspace.ID(ctx), Resource: "devices", ID: id}, d.UserID)
		}
	}
	return err
}

func (s *Service) TouchDevice(ctx context.Context, id string) error {
	_, err := database.Exec(ctx, s.DB, database.TouchDeviceUpdate, s.Now().Unix(), id)
	return err
}

// MarkAllDevicesOffline 在服务启动时调用:上次进程留下的 online 都不作数了。
func (s *Service) MarkAllDevicesOffline(ctx context.Context) error {
	_, err := database.Exec(ctx, s.DB, database.MarkAllDevicesOfflineUpdate, agentuse.DeviceOffline, agentuse.DeviceOnline)
	return err
}

// SetDeviceHarnessEnabled 开关某台 device 上的某个 harness。只能开本机上报可用的。
// 关闭后暂停派发；实际 run 的终态仍由 Client 上报。
func (s *Service) setDeviceHarnessEnabled(ctx context.Context, u agentuse.User, deviceID, harness string, enabled bool) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := database.SetDeviceHarnessEnabledUpdate + " AND workspace_id=?"
	args := []any{enabled, s.Now().Unix(), deviceID, harness, workspace.ID(ctx)}
	if !u.IsAdmin() {
		q += database.SetDeviceHarnessEnabledClause
		args = append(args, u.ID)
	}
	res, err := database.Exec(ctx, tx, q, args...)
	if err != nil {
		return err
	}
	if res == 0 {
		return database.ErrNotFound
	}

	return tx.Commit().Error
}

func capabilityNames(ids []string) ([]string, error) {
	out := []string{}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || len(id) > 128 || strings.TrimSpace(id) != id {
			return nil, fmt.Errorf("capability 名称须为 1 到 128 字节且无首尾空格")
		}
		if !seen[id] {
			out = append(out, id)
			seen[id] = true
		}
	}
	return out, nil
}
