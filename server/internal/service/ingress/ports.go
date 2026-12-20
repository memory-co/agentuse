package ingress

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
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/nodequery"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

func portQuery(ctx context.Context, db *gorm.DB, deviceID string) *gorm.DB {
	return nodequery.Previews(db.WithContext(ctx)).Where("namespace = ? AND device_id = ?", workspace.ID(ctx), deviceID)
}

func portView(row models.PortPreview, now int64) agentuse.DevicePort {
	if row.ExpiresAt > 0 && row.ExpiresAt <= now {
		row.Enabled = false
	}
	return agentuse.DevicePort{
		ID: row.ID, NodeID: row.NodeID, DeviceID: row.DeviceID, Name: row.Name, Port: row.Port, Enabled: row.Enabled,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		TTLMinutes: row.TTLMinutes, ExpiresAt: row.ExpiresAt, ConversationID: row.ConversationID,
		ParentConversationID: row.ParentConversationID, AgentID: row.AgentID,
		DevicePath: "/" + url.PathEscape(row.Namespace) + "/node?device_id=" + url.QueryEscape(row.DeviceID),
	}
}

func activePorts(q *gorm.DB, now int64) *gorm.DB {
	return q.Where("enabled = ? AND (expires_at=0 OR expires_at>?)", true, now)
}

func listPorts(q *gorm.DB, now int64) ([]agentuse.DevicePort, error) {
	var rows []models.PortPreview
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

// ProxyPorts is an internal snapshot. Never send the subject list over the device tunnel.
func (s *Service) ProxyPorts(ctx context.Context, deviceID string) ([]agentuse.DevicePort, map[string][]agentuse.AccessGrant, error) {
	ports, err := s.EnabledPorts(ctx, deviceID)
	if err != nil {
		return nil, nil, err
	}
	if len(ports) > 0 {
		var host string
		if err := nodequery.Registered(s.DB.WithContext(ctx)).Select("id").Where("namespace=? AND client_id=?", workspace.ID(ctx), deviceID).Row().Scan(&host); err != nil {
			return nil, nil, err
		}
		for i := range ports {
			ports[i].Workload = ports[i].NodeID != host
		}
	}
	ids := make([]string, len(ports))
	for i := range ports {
		ids[i] = ports[i].ID
	}
	acl, err := s.Permissions.ListMany(ctx, s.DB, permission.Port, ids)
	return ports, acl, err
}

func (s *Service) NamespacePorts(ctx context.Context, u agentuse.User) ([]agentuse.DevicePort, error) {
	return s.VisiblePorts(ctx, u, "")
}

// Sharing a port never delegates the device, and vice versa. Editors can
// re-enable a stopped port. Other recipients see only live targets.
func (s *Service) VisiblePorts(ctx context.Context, u agentuse.User, deviceID string) ([]agentuse.DevicePort, error) {
	now := s.Now().Unix()
	var rows []struct {
		models.PortPreview
		Owner string
	}
	q := nodequery.Previews(s.DB.WithContext(ctx)).Select("dp.*, d.user_id AS owner").
		Joins("JOIN (?) d ON d.namespace=dp.namespace AND d.id=dp.device_id", nodequery.Clients(s.DB, workspace.ID(ctx)).Select("id,user_id,namespace")).
		Where("dp.namespace=?", workspace.ID(ctx)).
		Where(clause.Or(
			clause.Eq{Column: "d.user_id", Value: u.ID},
			permission.Allowed(s.DB, permission.Port, "dp", "", u.ID, permission.Editor),
			clause.And(clause.Expr{SQL: "dp.enabled=? AND (dp.expires_at=0 OR dp.expires_at>?)", Vars: []any{true, now}},
				permission.Allowed(s.DB, permission.Port, "dp", "", u.ID, permission.Viewer))))
	if deviceID != "" {
		q = q.Where("dp.device_id=?", deviceID)
	}
	if err := q.Order("dp.device_id,dp.port").Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	grants, err := s.Permissions.ListMany(ctx, s.DB, permission.Port, ids)
	if err != nil {
		return nil, err
	}
	ports := make([]agentuse.DevicePort, 0, len(rows))
	for _, row := range rows {
		p := portView(row.PortPreview, now)
		p.AccessInfo = permission.Info(grants[row.ID], u.ID, row.Owner)
		if p.AccessRole == "" {
			continue
		}
		ports = append(ports, p)
	}
	return ports, nil
}

// ChangePort creates (empty id), replaces or removes (nil request) one port.
// Only the device owner may grant access to services on the machine.
func (s *Service) ChangePort(ctx context.Context, u agentuse.User, deviceID, id string, req *agentuse.DevicePortRequest) (agentuse.DevicePort, error) {
	return s.changePort(ctx, u, deviceID, id, req, "", nil)
}

func (s *Service) changePort(ctx context.Context, u agentuse.User, deviceID, id string, req *agentuse.DevicePortRequest, conversation string, reported *models.Node) (agentuse.DevicePort, error) {
	var out agentuse.DevicePort
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	actor := portActor{ActorType: "human", UserID: u.ID}
	var source models.Conversation
	now := s.Now().Unix()
	if conversation != "" {
		actor, source, err = s.runPortActor(ctx, tx, u, conversation)
		if err != nil {
			return out, err
		}
		if req == nil {
			var target models.PortPreview
			if err := activePorts(runPorts(tx, actor, source), now).Where("id=?", id).Take(&target).Error; err != nil {
				return out, database.RecordError(err)
			}
			deviceID = target.DeviceID
		} else {
			deviceID = actor.ActorDeviceID
		}
	}
	var record nodequery.Client
	if err := nodequery.Clients(tx, workspace.ID(ctx)).Where("id=?", deviceID).Take(&record).Error; err != nil {
		return out, database.RecordError(err)
	}
	if record.NodeID == nil || !record.TargetLocked {
		return out, database.ErrNotFound
	}
	device := agentuse.Device{ID: record.ID, WorkspaceID: record.Namespace, UserID: record.UserID}
	owner := device.UserID == u.ID
	if !owner && (id == "" || req == nil || conversation != "" || req.Access != nil) {
		return out, database.ErrNotFound
	}
	row := models.PortPreview{NodeID: *record.NodeID, TTLMinutes: 60, Namespace: device.WorkspaceID, DeviceID: deviceID, CreatedAt: now, Enabled: true}
	if reported != nil {
		row.NodeID = reported.ID
	}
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
	if reported != nil && reported.ID != row.NodeID {
		return out, database.ErrResourceConflict
	}
	if row.NodeID != *record.NodeID {
		var n models.Node
		if err := tx.Where("namespace=? AND id=? AND parent_node_id=? AND owner=? AND phase='Running'", row.Namespace, row.NodeID, *record.NodeID, record.UserID).Take(&n).Error; err != nil {
			return out, database.RecordError(err)
		}
		if n.Status.DeviceID != deviceID || n.Status.Report.StartedAt == "" {
			return out, database.ErrNotFound
		}
		if reported != nil && n.Status.OperationID != reported.Status.OperationID {
			return out, database.ErrResourceConflict
		}
		if reported == nil && req != nil && row.Port != req.Port {
			return out, errors.New("cannot repoint a workload preview")
		}
	}
	var previous []agentuse.AccessGrant
	if row.ID != "" {
		previous, err = s.Permissions.Grants(ctx, tx, permission.Port, row.ID)
		if err != nil {
			return out, err
		}
	}
	// An editor can manage availability, never repoint the tunnel at another
	// local service or take control of an agent's temporary port.
	if !owner && (row.ConversationID != "" || row.Port != req.Port || !permission.Allows(previous, u.ID, device.UserID, permission.Editor)) {
		return out, database.ErrNotFound
	}
	var action string
	if row.Enabled && row.ExpiresAt > 0 && row.ExpiresAt <= now {
		if err := s.writePortEvent(ctx, tx, row, "expire", portActor{ActorType: "system"}); err != nil {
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
		err = s.remove(tx, row)
	} else {
		action, err = configurePort(ctx, tx, &row, *req, source, actor.AgentID, now)
		if err != nil {
			return out, err
		}
		err = s.save(tx, &row, device.UserID, actor.RunID)
	}
	if err != nil {
		return out, err
	}
	r := permission.Resource{Kind: permission.Port, ID: row.ID, Owner: device.UserID, DeviceID: deviceID}
	grants := previous
	if req == nil || conversation != "" {
		grants = nil
		err = s.Permissions.DeleteAccess(ctx, tx, permission.Port, row.ID)
	} else if req.Access != nil {
		grants = req.Access
		err = s.Permissions.Replace(ctx, tx, u, r, grants)
	}
	if err != nil {
		return out, err
	}
	if err = s.writePortEvent(ctx, tx, row, action, actor); err != nil {
		return out, err
	}
	if err = tx.Commit().Error; err != nil {
		return out, err
	}
	s.portChanged(device)
	s.Permissions.Publish(ctx, r, previous, grants)
	out = portView(row, now)
	out.AccessInfo = permission.Info(grants, u.ID, device.UserID)
	return out, nil
}

func configurePort(ctx context.Context, tx *gorm.DB, row *models.PortPreview, req agentuse.DevicePortRequest, source models.Conversation, agentID string, now int64) (string, error) {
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
		if source.ParentConversationID != nil && source.ParentAgentID != nil {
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

func (s *Service) VerifyListener(ctx context.Context, device, id string) error {
	var row models.PortPreview
	if err := activePorts(portQuery(ctx, s.DB, device), s.Now().Unix()).Where("id=?", id).Take(&row).Error; err != nil {
		return err
	}
	var n models.Node
	if err := s.DB.WithContext(ctx).Where("namespace=? AND id=?", row.Namespace, row.NodeID).Take(&n).Error; err != nil {
		return err
	}
	if n.Status.DeviceID != device {
		return database.ErrNotFound
	}
	return s.Nodes.CheckWorkload(ctx, n, row.Port)
}
