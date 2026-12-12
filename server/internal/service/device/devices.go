package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

// CreateDevice provisions a device key and returns its private body for import.
func (s *Service) CreateDevice(ctx context.Context, userID, name string) (agentuse.Device, error) {
	return s.CreateConfiguredDevice(ctx, userID, agentuse.CreateDeviceRequest{Name: name})
}

func (s *Service) CreateConfiguredDevice(ctx context.Context, userID string, req agentuse.CreateDeviceRequest) (agentuse.Device, error) {
	return s.CreateDeviceResource(ctx, userID, req, nil)
}
func (s *Service) CreateDeviceResource(ctx context.Context, userID string, req agentuse.CreateDeviceRequest, meta *database.ResourceWrite) (agentuse.Device, error) {
	grants := req.Access
	if grants == nil {
		grants = permission.NamespaceUse(req.Visibility == agentuse.DeviceVisibilityWorkspace)
	} else if req.Visibility != "" {
		return agentuse.Device{}, permission.ErrInvalid
	} else {
		req.Visibility = agentuse.DeviceVisibility(permission.Visibility(grants))
	}
	if req.Visibility == "" {
		req.Visibility = agentuse.DeviceVisibilityPrivate
	}
	if err := validateVisibility(req.Visibility); err != nil {
		return agentuse.Device{}, err
	}
	token, keyHash, err := securews.GenerateDeviceKey()
	if err != nil {
		return agentuse.Device{}, err
	}
	d := agentuse.Device{
		WorkspaceID: workspace.ID(ctx),
		ID:          identity.NewID("dev_"),
		UserID:      userID,
		Name:        strings.TrimSpace(req.Name),
		LocalIP:     []string{},
		Visibility:  req.Visibility, AccessRole: permission.Owner, Shared: len(grants) > 0,
		SetupToken: token,
		Status:     agentuse.DevicePending,
		CreatedAt:  s.Now().Unix(),
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return agentuse.Device{}, err
	}
	defer tx.Rollback()
	err = tx.Create(&models.Device{WorkspaceID: d.WorkspaceID, ID: d.ID, UserID: d.UserID, Name: models.Text(d.Name),
		PublicKeyHash: &keyHash, Status: d.Status, CreatedAt: d.CreatedAt, Visibility: string(d.Visibility)}).Error
	if err == nil && len(grants) > 0 {
		err = s.Permissions.Replace(ctx, tx, agentuse.User{ID: userID}, deviceResource(d), grants)
	}
	if err == nil {
		err = meta.Save(tx, d.WorkspaceID, "devices", d.ID)
	}
	if err == nil {
		err = tx.Commit().Error
	}
	if err == nil {
		s.Permissions.Publish(ctx, deviceResource(d), grants)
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
	if _, err = managedDevice(ctx, tx, u, id); err != nil {
		return agentuse.Device{}, err
	}
	if err := s.clearPorts(ctx, tx, u.ID, id, "reset"); err != nil {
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
	if err = tx.Model(&models.Device{}).Where("id=?", id).Updates(map[string]any{
		"public_key_hash": keyHash, "setup_token": nil, "key_hash": nil, "status": agentuse.DevicePending, "client_version": "",
		"metrics": nil, "sn": "", "hostname": "", "local_ip": "[]", "public_ipv4": "", "public_ipv6": "",
	}).Error; err != nil {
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

func deviceQuery(ctx context.Context, db *gorm.DB) *gorm.DB {
	return db.WithContext(ctx).Model(&models.Device{}).Where("workspace_id=?", workspace.ID(ctx)).
		Select("id,user_id,name,status,last_seen_at,created_at,client_version,workspace_id,visibility,sn,hostname,local_ip,public_ipv4,public_ipv6,metrics")
}

func deviceView(row models.Device) (agentuse.Device, error) {
	var metrics *agentuse.DeviceMetrics
	if row.Metrics != nil {
		if err := json.Unmarshal([]byte(*row.Metrics), &metrics); err != nil {
			return agentuse.Device{}, err
		}
	}
	var ips []string
	if err := json.Unmarshal([]byte(row.LocalIP), &ips); err != nil {
		return agentuse.Device{}, err
	}
	return agentuse.Device{
		Metrics: metrics, SN: row.SN, Hostname: row.Hostname, LocalIP: ips, PublicIPv4: row.PublicIPv4, PublicIPv6: row.PublicIPv6,
		WorkspaceID: row.WorkspaceID, ID: row.ID, UserID: row.UserID, Name: string(row.Name), Status: row.Status, LastSeenAt: row.LastSeenAt,
		CreatedAt: row.CreatedAt, ClientVersion: row.ClientVersion, Visibility: agentuse.DeviceVisibility(row.Visibility),
		Harnesses: []agentuse.DeviceHarness{}, Capabilities: []string{},
	}, nil
}

func managedDevice(ctx context.Context, db *gorm.DB, u agentuse.User, id string) (agentuse.Device, error) {
	q := deviceQuery(ctx, db).Where("id=?", id)
	if !u.IsAdmin() {
		q = q.Where("user_id=?", u.ID)
	}
	var row models.Device
	if err := q.Take(&row).Error; err != nil {
		return agentuse.Device{}, database.RecordError(err)
	}
	return deviceView(row)
}

// GetDevice loads management details for the device owner or workspace admin.
func (s *Service) GetDevice(ctx context.Context, u agentuse.User, id string) (agentuse.Device, error) {
	d, err := managedDevice(ctx, s.DB, u, id)
	if err != nil {
		return d, err
	}
	grants, err := s.Permissions.Grants(ctx, s.DB, permission.Device, id)
	if err != nil {
		return d, err
	}
	setAccess(&d, u.ID, grants)
	if err := s.loadCapabilities(ctx, map[string]*agentuse.Device{id: &d}); err != nil {
		return d, err
	}
	return d, nil
}

// ListDevices includes devices that members can select for their Agents.
func (s *Service) ListDevices(ctx context.Context, u agentuse.User) ([]agentuse.Device, error) {
	return s.VisibleDevices(ctx, u, "", nil)
}

func (s *Service) visibleQuery(ctx context.Context, u agentuse.User) *gorm.DB {
	return deviceQuery(ctx, s.DB).Scopes(s.Permissions.Scope(ctx, u, permission.Device, "devices", "user_id", permission.Viewer))
}

func (s *Service) VisibleIDs(ctx context.Context, u agentuse.User) ([]string, error) {
	var ids []string
	err := s.visibleQuery(ctx, u).Select("id").Pluck("id", &ids).Error
	return ids, err
}

// VisibleDevices uses the same scope for lists and deep links. It never grants management rights.
func (s *Service) VisibleDevices(ctx context.Context, u agentuse.User, id string, filters agentuse.DeviceFilterGroups) ([]agentuse.Device, error) {
	if !filters.Valid() {
		return nil, errors.New("invalid device filter groups")
	}
	q := s.visibleQuery(ctx, u)
	if id != "" {
		q = q.Where("id=?", id)
	}
	if len(filters) > 0 {
		groups := make([]clause.Expression, 0, len(filters))
		for _, group := range filters {
			terms := make([]clause.Expression, 0, len(group))
			for _, c := range group {
				if c.Field == "visibility" {
					terms = append(terms, permission.VisibilityFilter(s.DB, permission.Device, "devices", c.Value))
					continue
				}
				terms = append(terms, clause.Eq{Column: clause.Column{Name: c.Field}, Value: c.Value})
			}
			groups = append(groups, clause.And(terms...))
		}
		q = q.Where(clause.And(clause.Or(groups...)))
	}
	var rows []models.Device
	if err := q.Order("created_at,id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]agentuse.Device, len(rows))
	byID := make(map[string]*agentuse.Device, len(rows))
	for i, row := range rows {
		d, err := deviceView(row)
		if err != nil {
			return nil, err
		}
		out[i] = d
		byID[row.ID] = &out[i]
	}
	keys := make([]string, len(out))
	for i := range out {
		keys[i] = out[i].ID
	}
	grants, err := s.Permissions.ListMany(ctx, s.DB, permission.Device, keys)
	if err != nil {
		return nil, err
	}
	for i := range out {
		d := &out[i]
		setAccess(d, u.ID, grants[d.ID])
	}
	if err := s.loadCapabilities(ctx, byID); err != nil {
		return nil, err
	}
	return out, nil
}

func setAccess(d *agentuse.Device, user string, grants []agentuse.AccessGrant) {
	d.AccessRole = permission.Effective(grants, user, d.UserID)
	d.Visibility = agentuse.DeviceVisibility(permission.Visibility(grants))
	d.Shared = len(grants) > 0
}

// DeleteDevice revokes credentials without manufacturing native run results.
func (s *Service) deleteDevice(ctx context.Context, u agentuse.User, d *agentuse.Device) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	device, err := managedDevice(ctx, tx, u, d.ID)
	if err != nil {
		return err
	}
	*d = device
	if err := s.clearPorts(ctx, tx, u.ID, d.ID, "device_deleted"); err != nil {
		return err
	}
	if err := s.revokeCertificates(ctx, tx, d.ID); err != nil {
		return err
	}
	if err := s.ConversationService.RetireDeviceMessages(ctx, tx, d.ID, "device 已删除"); err != nil {
		return err
	}

	if err := tx.Delete(&models.DeviceHarness{}, "device_id=?", d.ID).Error; err != nil {
		return err
	}
	if err := tx.Delete(&models.DeviceCapability{}, "device_id=?", d.ID).Error; err != nil {
		return err
	}
	if err := tx.Delete(&models.Device{}, "id=? AND workspace_id=?", d.ID, d.WorkspaceID).Error; err != nil {
		return err
	}
	grants, err := s.Permissions.Grants(ctx, tx, permission.Device, d.ID)
	if err != nil {
		return err
	}
	if err := s.Permissions.DeleteAccess(ctx, tx, permission.Device, d.ID); err != nil {
		return err
	}
	if err := database.ForgetResource(tx, workspace.ID(ctx), "devices", d.ID); err != nil {
		return err
	}
	if err = tx.Commit().Error; err != nil {
		return err
	}
	s.Permissions.Publish(ctx, deviceResource(*d), grants)
	return nil
}

// Store the latest sample in the same write as the heartbeat. A Client
// without telemetry clears stale measurements after a reconnect or downgrade.
func heartbeatUpdates(metrics *agentuse.DeviceMetrics, now int64) (map[string]any, error) {
	updates := map[string]any{"last_seen_at": now, "metrics": nil}
	if metrics != nil {
		raw, err := json.Marshal(metrics)
		if err != nil {
			return nil, err
		}
		updates["metrics"] = string(raw)
	}
	return updates, nil
}

func networkUpdates(d agentuse.Device, now int64) (map[string]any, error) {
	updates, err := heartbeatUpdates(d.Metrics, now)
	if err != nil {
		return nil, err
	}
	if d.LocalIP == nil {
		d.LocalIP = []string{}
	}
	ips, _ := json.Marshal(d.LocalIP)
	updates["sn"], updates["hostname"], updates["local_ip"] = d.SN, d.Hostname, string(ips)
	updates["public_ipv4"], updates["public_ipv6"] = d.PublicIPv4, d.PublicIPv6
	return updates, nil
}

// UpdateNetwork records the startup lookup if it completes after the first heartbeat.
func (s *Service) UpdateNetwork(ctx context.Context, d agentuse.Device) error {
	updates, err := networkUpdates(d, s.Now().Unix())
	if err != nil {
		return err
	}
	if err := s.DB.WithContext(ctx).Model(&models.Device{}).
		Where("id=? AND workspace_id=? AND status=?", d.ID, workspace.ID(ctx), agentuse.DeviceOnline).
		Updates(updates).Error; err != nil {
		return err
	}
	current, err := managedDevice(ctx, s.DB, agentuse.User{Role: agentuse.RoleAdmin}, d.ID)
	if err != nil {
		return err
	}
	s.publishChange(current)
	return nil
}

// DeviceConnected 处理 device 连上:标在线，按上报更新 device_harnesses。
// 上报里有的标 available=1 并保留原来的 enabled;没上报的标 available=0。
// 这里只记录设备探测结果。执行框架服务管理适配器包和工作区版本选择。
func (s *Service) DeviceConnected(ctx context.Context, d agentuse.Device, reported []ReportedHarness, caps ...[]string) (ignored []string, err error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := tx.Delete(&models.DeviceCapability{}, "device_id=?", d.ID).Error; err != nil {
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
	updates, err := networkUpdates(d, now)
	if err != nil {
		return nil, err
	}
	updates["status"] = agentuse.DeviceOnline
	updates["client_version"] = d.ClientVersion
	if err := tx.Model(&models.Device{}).Where("id=?", d.ID).Updates(updates).Error; err != nil {
		return nil, err
	}
	if err := tx.Model(&models.DeviceHarness{}).Where("device_id=?", d.ID).Updates(map[string]any{"available": 0, "updated_at": now}).Error; err != nil {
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

	var refreshed models.Device
	if err := tx.Select("workspace_id,user_id").Take(&refreshed, "id=?", d.ID).Error; err != nil {
		return nil, database.RecordError(err)
	}
	d.WorkspaceID, d.UserID = refreshed.WorkspaceID, refreshed.UserID
	err = tx.Commit().Error
	if err == nil {
		s.publishChange(d)
	}
	return ignored, err
}

func (s *Service) DeviceDisconnected(ctx context.Context, id string) error {
	err := s.DB.WithContext(ctx).Model(&models.Device{}).Where("id=? AND status=?", id, agentuse.DeviceOnline).
		Updates(map[string]any{"status": agentuse.DeviceOffline, "last_seen_at": s.Now().Unix()}).Error
	if err == nil {
		if d, e := s.GetDevice(ctx, agentuse.User{Role: agentuse.RoleAdmin}, id); e == nil {
			s.publishChange(d)
		}
	}
	return err
}

func (s *Service) TouchDevice(ctx context.Context, id string, metrics *agentuse.DeviceMetrics) error {
	updates, err := heartbeatUpdates(metrics, s.Now().Unix())
	if err != nil {
		return err
	}
	return s.DB.WithContext(ctx).Model(&models.Device{}).Where("workspace_id=? AND id=? AND status=?", workspace.ID(ctx), id, agentuse.DeviceOnline).Updates(updates).Error
}

// MarkAllDevicesOffline 在服务启动时调用:上次进程留下的 online 都不作数了。
func (s *Service) MarkAllDevicesOffline(ctx context.Context) error {
	return s.DB.WithContext(ctx).Model(&models.Device{}).Where("status=?", agentuse.DeviceOnline).Update("status", agentuse.DeviceOffline).Error
}

// SetDeviceHarnessEnabled 开关某台 device 上的某个 harness。只能开本机上报可用的。
// 关闭后暂停派发；实际 run 的终态仍由 Client 上报。
func (s *Service) setDeviceHarnessEnabled(ctx context.Context, u agentuse.User, deviceID, harness string, enabled bool) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := updateHarness(ctx, tx, u, deviceID, harness, enabled, s.Now().Unix()); err != nil {
		return err
	}
	return tx.Commit().Error
}

func updateHarness(ctx context.Context, tx *gorm.DB, u agentuse.User, deviceID, harness string, enabled bool, now int64) error {
	q := tx.Model(&models.DeviceHarness{}).Where("device_id=? AND harness=? AND workspace_id=?", deviceID, harness, workspace.ID(ctx))
	if !u.IsAdmin() {
		editable := tx.Model(&models.Device{}).Select("id").Where("workspace_id=?", workspace.ID(ctx)).
			Where(permission.Allowed(tx, permission.Device, "devices", "user_id", u.ID, permission.Editor))
		q = q.Where("device_id IN (?)", editable)
	}
	var flag int16
	if enabled {
		flag = 1
	}
	result := q.Updates(map[string]any{"enabled": flag, "updated_at": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return database.ErrNotFound
	}

	return nil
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

func (s *Service) UpdateDeviceResource(ctx context.Context, u agentuse.User, id, name string, visibility agentuse.DeviceVisibility, enabled map[string]bool, meta *database.ResourceWrite) error {
	if visibility != "" {
		if err := validateVisibility(visibility); err != nil {
			return err
		}
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var row models.Device
	if err = deviceQuery(ctx, tx).Scopes(s.Permissions.Scope(ctx, u, permission.Device, "devices", "user_id", permission.Editor)).Take(&row, "id=?", id).Error; err != nil {
		return database.RecordError(err)
	}
	if err = meta.Save(tx, row.WorkspaceID, "devices", id); err != nil {
		return err
	}
	r := permission.Resource{Kind: permission.Device, ID: id, Owner: row.UserID}
	previous, err := s.Permissions.Grants(ctx, tx, permission.Device, id)
	if err != nil {
		return err
	}
	var grants []agentuse.AccessGrant
	if meta != nil && meta.Access != nil {
		grants = meta.Access
	} else if visibility != "" {
		grants = permission.WithNamespace(previous, visibility == agentuse.DeviceVisibilityWorkspace)
	}
	if grants != nil {
		if err = s.Permissions.Replace(ctx, tx, u, r, grants); err != nil {
			return err
		}
	}
	if err = tx.Model(&models.Device{}).Where("id=? AND workspace_id=?", id, row.WorkspaceID).Update("name", name).Error; err != nil {
		return err
	}
	for key, on := range enabled {
		if err = updateHarness(ctx, tx, u, id, key, on, s.Now().Unix()); err != nil {
			return err
		}
	}
	if err = tx.Commit().Error; err != nil {
		return err
	}
	s.Permissions.Publish(ctx, r, previous, grants)
	s.Notifier.KickUser(row.UserID)
	return nil
}
