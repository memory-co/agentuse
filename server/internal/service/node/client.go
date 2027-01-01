package node

import (
	"encoding/json"
	"strings"

	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

// RegisterClient owns the Node write within the caller's enrollment transaction.
func (*Service) RegisterClient(tx *gorm.DB, pending models.NodePending, sn, hostname string, container bool, now int64) error {
	keyHash := pending.ClientPublicKeyHash
	host := strings.TrimSpace(hostname)
	if !protocol.ValidHostname(host) {
		host = ""
	}
	kind := "machine"
	if container {
		kind = "container"
	}
	if pending.TargetNodeID != nil {
		if *pending.TargetNodeID != sn {
			return database.ErrResourceConflict
		}
		result := tx.Model(&models.Node{}).Where("namespace=? AND id=? AND owner=? AND type=? AND created_by<>'system' AND phase<>? AND client_public_key_hash IS NULL AND client_id IS NULL", pending.Namespace, sn, pending.Owner, kind, "Deleting").Updates(map[string]any{"client_id": pending.ClientID, "client_public_key_hash": keyHash, "client_status": agentuse.DeviceOffline, "hostname": host, "schedulable": true})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return database.ErrResourceConflict
		}
	} else {
		name := pending.Name
		if name == "" {
			name = host
		}
		if name == "" || len(name) > 253 {
			name = sn
		}
		var count int64
		if err := tx.Model(&models.Node{}).Where("namespace=? AND id=?", pending.Namespace, sn).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return database.ErrResourceConflict
		}
		if err := tx.Model(&models.Node{}).Where("namespace=? AND name=?", pending.Namespace, name).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			name = sn
		}
		n := models.Node{ID: sn, Namespace: pending.Namespace, Name: name, Category: pending.Category, Owner: pending.Owner, Type: kind, Provider: "local", CreatedBy: "human", Hostname: host, ClientID: &pending.ClientID, ClientPublicKeyHash: &keyHash, ClientStatus: agentuse.DeviceOffline, Schedulable: true, Status: models.NodeStatus{Generation: 1, ObservedGeneration: 1}, CreatedAt: now, UpdatedAt: now}
		return database.InsertNode(tx, &n)
	}
	return nil
}
func (*Service) ClearClient(tx *gorm.DB, d agentuse.Device) error {
	r := tx.Model(&models.Node{}).Where("namespace=? AND id=? AND client_id=?", d.WorkspaceID, d.SN, d.ID).Updates(map[string]any{"client_id": nil, "client_public_key_hash": nil, "client_status": "", "client_version": "", "client_last_seen_at": nil, "schedulable": false, "metrics": nil, "capabilities": models.JSON("[]")})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return database.ErrResourceConflict
	}
	return nil
}

// Store the latest sample in the same write as the heartbeat. A Client
// without telemetry clears stale measurements after a reconnect or downgrade.
func heartbeatUpdates(metrics *agentuse.DeviceMetrics, now int64) (map[string]any, error) {
	updates := map[string]any{"client_last_seen_at": now, "metrics": nil}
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
	updates["hostname"], updates["local_ip"] = d.Hostname, string(ips)
	updates["public_ipv4"], updates["public_ipv6"] = d.PublicIPv4, d.PublicIPv6
	return updates, nil
}

func (*Service) ReportClient(tx *gorm.DB, d agentuse.Device, now int64, connect bool) error {
	updates, err := networkUpdates(d, now)
	if err != nil {
		return err
	}
	q := tx.Model(&models.Node{}).Where("namespace=? AND client_id=?", d.WorkspaceID, d.ID)
	if connect {
		caps, _ := json.Marshal(d.Capabilities)
		updates["capabilities"] = models.JSON(caps)
		updates["client_status"] = agentuse.DeviceOnline
		updates["client_version"] = d.ClientVersion
	} else {
		q = q.Where("client_status=?", agentuse.DeviceOnline)
	}
	return q.UpdateColumns(updates).Error
}

func (*Service) TouchClient(tx *gorm.DB, ns, id string, metrics *agentuse.DeviceMetrics, now int64) error {
	updates, err := heartbeatUpdates(metrics, now)
	if err != nil {
		return err
	}
	return tx.Model(&models.Node{}).Where("namespace=? AND client_id=? AND client_status=?", ns, id, agentuse.DeviceOnline).UpdateColumns(updates).Error
}

func (*Service) DisconnectClient(tx *gorm.DB, id string, now int64) error {
	return tx.Model(&models.Node{}).Where("client_id=? AND client_status=?", id, agentuse.DeviceOnline).
		UpdateColumns(map[string]any{"client_status": agentuse.DeviceOffline, "client_last_seen_at": now}).Error
}

func (*Service) MarkClientsOffline(tx *gorm.DB) error {
	return tx.Model(&models.Node{}).Where("client_status=?", agentuse.DeviceOnline).UpdateColumn("client_status", agentuse.DeviceOffline).Error
}

func (*Service) RenameClient(tx *gorm.DB, ns, id, name string) error {
	if name == "" || len(name) > 253 {
		return database.ErrResourceConflict
	}
	return tx.Model(&models.Node{}).Where("client_id=? AND namespace=?", id, ns).Update("name", name).Error
}
