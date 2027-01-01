package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/nodequery"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"github.com/memory-co/agentuse/server/internal/service/router"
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
	token, keyHash, err := securews.GenerateDeviceKey()
	if err != nil {
		return agentuse.Device{}, err
	}
	d := agentuse.Device{Category: req.Category,
		WorkspaceID: workspace.ID(ctx),
		ID:          identity.NewID("dev_"),
		UserID:      userID,
		Name:        strings.TrimSpace(req.Name),
		LocalIP:     []string{},
		AccessInfo:  permission.Info(grants, userID, userID),
		SetupToken:  token,
		Status:      agentuse.DevicePending,
		CreatedAt:   s.Now().Unix(),
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return agentuse.Device{}, err
	}
	defer tx.Rollback()
	if err = router.ValidateCategory(tx, d.WorkspaceID, "node", req.Category); err != nil {
		return agentuse.Device{}, err
	}
	if len(d.Name) > 253 {
		return agentuse.Device{}, errors.New("name exceeds 253 bytes")
	}
	pending := models.NodePending{ClientPublicKeyHash: keyHash, ClientID: d.ID, Namespace: d.WorkspaceID, Name: d.Name, Category: d.Category, Owner: userID, CreatedAt: d.CreatedAt, ExpiresAt: d.CreatedAt + 86400}
	if req.TargetNodeID != "" {
		var n models.Node
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("namespace=? AND id=? AND owner=? AND phase<>?", d.WorkspaceID, req.TargetNodeID, userID, "Deleting").Take(&n).Error; err != nil {
			return agentuse.Device{}, database.RecordError(err)
		}
		if n.CreatedBy == "system" || n.ClientID != nil || n.ClientPublicKeyHash != nil || n.Status.Report.StartedAt != "" {
			return agentuse.Device{}, database.ErrResourceConflict
		}
		pending.TargetNodeID = &n.ID
		if n.ProviderID != nil {
			d.SetupNodeSN = n.ID
		}
		pending.Name, pending.Category = n.Name, n.Category
		d.Name, d.Category = n.Name, n.Category
	}
	err = tx.Create(&pending).Error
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

// resetDeviceSetup issues a fresh key and revokes grants tied to the old fingerprint.
func (s *Service) resetDeviceSetup(ctx context.Context, u agentuse.User, id string) (agentuse.Device, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return agentuse.Device{}, err
	}
	defer tx.Rollback()
	device, err := managedDevice(ctx, tx, u, id)
	if err != nil {
		return agentuse.Device{}, err
	}
	shared, err := s.clearHarnesses(ctx, tx, id)
	if err != nil {
		return agentuse.Device{}, err
	}

	if err := s.Ingress.ClearPorts(ctx, tx, u.ID, id, "reset"); err != nil {
		return agentuse.Device{}, err
	}
	if err = s.ConversationService.RetireDeviceMessages(ctx, tx, id, "device 已重置，请重新发送任务"); err != nil {
		return agentuse.Device{}, err
	}
	token, keyHash, err := securews.GenerateDeviceKey()
	if err != nil {
		return agentuse.Device{}, err
	}
	now := s.Now().Unix()
	pending := models.NodePending{ClientPublicKeyHash: keyHash, ClientID: id, Namespace: device.WorkspaceID, Owner: device.UserID, Category: device.Category, Name: device.Name, CreatedAt: now, ExpiresAt: now + 86400}
	if device.Status == agentuse.DevicePending {
		var prev models.NodePending
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("client_id=?", id).Take(&prev).Error; err != nil {
			return agentuse.Device{}, err
		}
		pending.TargetNodeID, pending.TargetLocked = prev.TargetNodeID, prev.TargetLocked
		if err := tx.Delete(&prev).Error; err != nil {
			return agentuse.Device{}, err
		}
	} else {
		pending.TargetNodeID = &device.SN
		pending.TargetLocked = true
		if err := s.Nodes.ClearClient(tx, device); err != nil {
			return agentuse.Device{}, err
		}
	}
	if err := tx.Create(&pending).Error; err != nil {
		return agentuse.Device{}, err
	}
	if err = tx.Commit().Error; err != nil {
		return agentuse.Device{}, err
	}
	if shared {
		s.Permissions.Publish(ctx, deviceResource(device), namespaceUse())
	} else {
		s.PublishChange(device)
	}
	d, err := s.GetDevice(ctx, u, id)
	if err == nil {
		d.SetupToken = token
	}
	return d, err
}

func deviceQuery(ctx context.Context, db *gorm.DB) *gorm.DB {
	return nodequery.Clients(db.WithContext(ctx), workspace.ID(ctx)).
		Select("category,id,user_id,name,status,last_seen_at,created_at,client_version,namespace,sn,hostname,local_ip,public_ipv4,public_ipv6,metrics,capabilities")
}

func deviceView(row nodequery.Client) (agentuse.Device, error) {
	var metrics *agentuse.DeviceMetrics
	if row.Metrics != nil {
		if err := json.Unmarshal([]byte(*row.Metrics), &metrics); err != nil {
			return agentuse.Device{}, err
		}
	}
	caps := []string{}
	if row.Capabilities != "" {
		if err := json.Unmarshal([]byte(row.Capabilities), &caps); err != nil {
			return agentuse.Device{}, err
		}
	}
	var ips []string
	if row.LocalIP == "" {
		row.LocalIP = "[]"
	}
	if err := json.Unmarshal([]byte(row.LocalIP), &ips); err != nil {
		return agentuse.Device{}, err
	}
	return agentuse.Device{
		Category: row.Category, Metrics: metrics, SN: row.SN, Hostname: row.Hostname, LocalIP: ips, PublicIPv4: row.PublicIPv4, PublicIPv6: row.PublicIPv6,
		WorkspaceID: row.Namespace, ID: row.ID, UserID: row.UserID, Name: string(row.Name), Status: row.Status, LastSeenAt: row.LastSeenAt,
		CreatedAt: row.CreatedAt, ClientVersion: row.ClientVersion,
		Harnesses: []agentuse.DeviceHarness{}, Capabilities: caps,
	}, nil
}

func managedDevice(ctx context.Context, db *gorm.DB, u agentuse.User, id string) (agentuse.Device, error) {
	q := deviceQuery(ctx, db).Where("id=?", id)
	if !u.IsAdmin() {
		q = q.Where("user_id=?", u.ID)
	}
	var row nodequery.Client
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

// ListDevices returns the device inventory visible to this member.
func (s *Service) ListDevices(ctx context.Context, u agentuse.User) ([]agentuse.Device, error) {
	return s.VisibleDevices(ctx, u, "", nil)
}

func (s *Service) visibleQuery(ctx context.Context, u agentuse.User) *gorm.DB {
	return deviceQuery(ctx, s.DB).Scopes(s.Permissions.Scope(ctx, u, permission.Device, "clients", "user_id", permission.Viewer))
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
	q := s.visibleQuery(ctx, u).Scopes(router.Filter(ctx, "node", "clients"))
	if id != "" {
		q = q.Where("id=?", id)
	}
	if len(filters) > 0 {
		groups := make([]clause.Expression, 0, len(filters))
		for _, group := range filters {
			terms := make([]clause.Expression, 0, len(group))
			for _, c := range group {
				if c.Field == "access" {
					terms = append(terms, permission.AccessFilter(s.DB, permission.Device, "clients", c.Value))
					continue
				}
				terms = append(terms, clause.Eq{Column: clause.Column{Name: c.Field}, Value: c.Value})
			}
			groups = append(groups, clause.And(terms...))
		}
		q = q.Where(clause.And(clause.Or(groups...)))
	}
	var rows []nodequery.Client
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
	d.AccessInfo = permission.Info(grants, user, d.UserID)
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
	if err := checkClientChildren(tx, device); err != nil {
		return err
	}
	if err := s.Ingress.ClearPorts(ctx, tx, u.ID, d.ID, "device_deleted"); err != nil {
		return err
	}
	if err := s.ConversationService.RetireDeviceMessages(ctx, tx, d.ID, "device 已删除"); err != nil {
		return err
	}

	shared, err := s.clearHarnesses(ctx, tx, d.ID)
	if err != nil {
		return err
	}

	if d.Status == agentuse.DevicePending {
		if err := tx.Delete(&models.NodePending{}, "namespace=? AND client_id=?", d.WorkspaceID, d.ID).Error; err != nil {
			return err
		}
	} else if err := s.Nodes.ClearClient(tx, *d); err != nil {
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
	if shared {
		grants = append(grants, namespaceUse()...)
	}
	s.Permissions.Publish(ctx, deviceResource(*d), grants)
	return nil
}

// UpdateNetwork records the startup lookup if it completes after the first heartbeat.
func (s *Service) UpdateNetwork(ctx context.Context, d agentuse.Device) error {
	d.WorkspaceID = workspace.ID(ctx)
	if err := s.Nodes.ReportClient(s.DB.WithContext(ctx), d, s.Now().Unix(), false); err != nil {
		return err
	}
	current, err := managedDevice(ctx, s.DB, agentuse.User{Role: agentuse.RoleAdmin}, d.ID)
	if err != nil {
		return err
	}
	s.PublishChange(current)
	return nil
}

// DeviceConnected 处理 device 连上:标在线，按上报更新 node_harnesses。
// 重连只更新检测结果，保留每个执行器的权限标识。
// 这里只记录设备探测结果。执行框架服务管理适配器包和工作区版本选择。
func (s *Service) DeviceConnected(ctx context.Context, d agentuse.Device, reported []ReportedHarness, caps ...[]string) (ignored []string, err error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var refreshed nodequery.Client
	if err := nodequery.Registered(tx).Select("namespace,owner AS user_id").
		Take(&refreshed, "client_id=? AND namespace=? AND client_status<>?", d.ID, workspace.ID(ctx), agentuse.DevicePending).Error; err != nil {
		return nil, database.RecordError(err)
	}
	d.WorkspaceID, d.UserID = refreshed.Namespace, refreshed.UserID

	d.Capabilities = []string{}
	if len(caps) > 0 {
		d.Capabilities, err = capabilityNames(caps[0])
		if err != nil {
			return nil, err
		}
		slices.Sort(d.Capabilities)
	}
	now := s.Now().Unix()
	if err := s.Nodes.ReportClient(tx, d, now, true); err != nil {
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
		row := models.DeviceHarness{
			ID: identity.NewID("dh_"), Namespace: d.WorkspaceID, DeviceID: d.ID, UserID: d.UserID,
			Harness: a.Name, Version: &a.Version, HarnessRevision: models.Text(a.Revision),
			Capabilities: models.JSON(encoded), Available: 1, UpdatedAt: now,
		}
		columns := []string{"version", "harness_revision", "capabilities", "available", "updated_at"}
		// An explicit empty list clears a catalog. Startup and failed probes omit it.
		if a.Catalog != nil && a.Catalog.Models != nil {
			data, err := json.Marshal(a.Catalog.Models)
			if err != nil {
				return nil, err
			}
			row.Models, row.DefaultModel = models.JSON(data), a.Catalog.DefaultModel
			columns = append(columns, "models", "default_model")
		}
		if protocol.ValidUsage(a.Usage) {
			data, err := json.Marshal(a.Usage)
			if err != nil {
				return nil, err
			}
			usage := models.JSON(data)
			row.Usage, row.UsageUpdatedAt = &usage, now
			columns = append(columns, "usage", "usage_updated_at")
		}
		if err := tx.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "device_id"}, {Name: "harness"}},
			DoUpdates: clause.AssignmentColumns(columns),
		}).Create(&row).Error; err != nil {
			return nil, err
		}
	}

	err = tx.Commit().Error
	if err == nil {
		s.publishRuntimeChange(d, nil)
	}
	return ignored, err
}

func (s *Service) DeviceDisconnected(ctx context.Context, id string) error {
	err := s.Nodes.DisconnectClient(s.DB.WithContext(ctx), id, s.Now().Unix())
	if err == nil {
		if d, e := s.GetDevice(ctx, agentuse.User{Role: agentuse.RoleAdmin}, id); e == nil {
			s.publishRuntimeChange(d, nil)
		}
	}
	return err
}

func (s *Service) TouchDevice(ctx context.Context, id string, metrics *agentuse.DeviceMetrics) error {
	return s.Nodes.TouchClient(s.DB.WithContext(ctx), workspace.ID(ctx), id, metrics, s.Now().Unix())
}

// MarkAllDevicesOffline 在服务启动时调用:上次进程留下的 online 都不作数了。
func (s *Service) MarkAllDevicesOffline(ctx context.Context) error {
	return s.Nodes.MarkClientsOffline(s.DB.WithContext(ctx))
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

func (s *Service) UpdateDeviceResource(ctx context.Context, u agentuse.User, id, name string, scopes map[string]string, meta *database.ResourceWrite) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var row nodequery.Client
	if err = deviceQuery(ctx, tx).Scopes(s.Permissions.Scope(ctx, u, permission.Device, "clients", "user_id", permission.Editor)).Take(&row, "id=?", id).Error; err != nil {
		return database.RecordError(err)
	}
	if err = meta.Save(tx, row.Namespace, "devices", id); err != nil {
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
	}
	if grants != nil {
		if err = s.Permissions.Replace(ctx, tx, u, r, grants); err != nil {
			return err
		}
	}
	if row.Status == agentuse.DevicePending {
		err = tx.Model(&models.NodePending{}).Where("client_id=? AND namespace=?", id, row.Namespace).Update("name", name).Error
	} else if name != string(row.Name) {
		err = s.Nodes.RenameClient(tx, row.Namespace, id, name)
	}
	if err != nil {
		return err
	}
	for key, scope := range scopes {
		changed, err := s.setHarnessScope(ctx, tx, u, id, key, scope)
		if err != nil {
			return err
		}
		if changed {
			previous = append(previous, namespaceUse()...)
		}
	}
	if err = tx.Commit().Error; err != nil {
		return err
	}
	s.publishRuntimeChange(agentuse.Device{ID: id, UserID: row.UserID, WorkspaceID: row.Namespace}, previous)
	s.Notifier.KickUser(row.UserID)
	return nil
}

// SetCategory updates the resource itself without publishing a content revision.
func (s *Service) SetCategory(ctx context.Context, u agentuse.User, id string, category string) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ns := workspace.ID(ctx)
	var client nodequery.Client
	q := nodequery.Clients(tx, ns).Where("id=?", id)
	if !u.IsAdmin() {
		q = q.Where("user_id=?", u.ID)
	}
	if err := q.Select("node_id").Take(&client).Error; err != nil {
		return database.RecordError(err)
	}
	if client.NodeID != nil {
		err = s.Nodes.SetCategoryTx(ctx, tx, u, *client.NodeID, category)
	} else if err = router.ValidateCategory(tx, ns, "node", category); err == nil {
		err = tx.Model(&models.NodePending{}).Where("namespace=? AND client_id=? AND target_node_id IS NULL", ns, id).UpdateColumn("category", category).Error
	}
	if err != nil {
		return err
	}
	return tx.Commit().Error
}

// Targeted registrations follow the node even when its category changes before enrollment.
func (s *Service) SetPendingCategory(tx *gorm.DB, ns, nodeID, category string) error {
	return tx.Model(&models.NodePending{}).Where("namespace=? AND target_node_id=?", ns, nodeID).UpdateColumn("category", category).Error
}
