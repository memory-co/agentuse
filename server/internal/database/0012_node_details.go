package database

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

// The former installation rows are observations, not credentials. Keep the
// entire list, including unknown states and repeated installations of a kind.
type componentSnapshot struct {
	ID             string `json:"id"`
	InstallationID string `json:"installationID"`
	Kind           string `json:"kind"`
	ContainerName  string `json:"containerName,omitempty"`
	Installed      *bool  `json:"installed"`
	Running        *bool  `json:"running"`
	Version        string `json:"version,omitempty"`
	Source         string `json:"source,omitempty"`
	ObservedAt     *int64 `json:"observedAt,omitempty"`
}

// Retain every existing attempt and log reference during the upgrade.
type containerSnapshot struct {
	RuntimeRevision int64   `json:"runtimeRevision"`
	Name            string  `json:"name"`
	Attempt         int     `json:"attempt"`
	Role            string  `json:"role"`
	InitOrder       *int    `json:"initOrder,omitempty"`
	Image           string  `json:"image"`
	ImageDigest     string  `json:"imageDigest,omitempty"`
	ContainerID     string  `json:"containerID,omitempty"`
	State           string  `json:"state"`
	Ready           bool    `json:"ready"`
	Started         bool    `json:"started"`
	ExitCode        *int    `json:"exitCode,omitempty"`
	Reason          string  `json:"reason,omitempty"`
	LogFileUseID    *string `json:"logFileUseID,omitempty"`
	StartedAt       *int64  `json:"startedAt,omitempty"`
	FinishedAt      *int64  `json:"finishedAt,omitempty"`
	ObservedAt      int64   `json:"observedAt"`
}

var inlineColumns = map[string]map[string]bool{
	"nodes":     {"components": true, "containers": true, "workspace_id": true, "name": true, "owner": true, "cloud_profile_ref": true, "ports": true, "runtime": true, "external_identity": true, "identity_hash": true},
	"ingresses": {"preview_id": true, "binding": true, "device_id": true, "listener_node_id": true, "runtime_revision": true, "lease_until": true},
	"node_operations": {
		"cleanup_target": true, "snapshot": true, "history": true, "actor_type": true,
		"user_id": true, "agent_id": true, "run_id": true, "actor_node_id": true,
		"actor_conversation_id": true, "conversation_id": true, "parent_conversation_id": true,
	},
	"devices": {"node_id": true},
}

func inlineNodeDetails(db *gorm.DB) error {
	m := db.Migrator()
	node := &models.Node{}
	// SQLite HasColumn can match a suffix. Compare exact column names.
	legacy, providerID := false, false
	for _, model := range append(nodeModels(), &models.Device{}) {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			return err
		}
		extra := inlineColumns[stmt.Table]
		if len(extra) == 0 {
			continue
		}
		cols, err := m.ColumnTypes(model)
		if err != nil {
			return err
		}
		existing := make(map[string]bool, len(cols))
		for _, c := range cols {
			existing[c.Name()] = true
		}
		if stmt.Table == "nodes" {
			legacy = existing["management_workspace_id"]
			providerID = existing["provider_id"]
		}
		for _, column := range stmt.Schema.DBNames {
			if extra[column] && !existing[column] {
				if err := m.AddColumn(model, column); err != nil {
					return err
				}
			}
		}
	}
	if !m.HasIndex(&models.Device{}, "devices_node_workspace") {
		if err := m.CreateIndex(&models.Device{}, "devices_node_workspace"); err != nil {
			return err
		}
	}
	// The legacy column stays until the last DDL step for safe MySQL retries.
	if !legacy {
		return nil
	}
	providers := m.HasTable("node_providers")
	workspaces := m.HasTable("node_workspaces")
	components := m.HasTable("node_components")
	linked := m.HasTable("node_connections")
	containers := m.HasTable("node_containers")
	if (providers && !m.HasIndex("node_providers", "node_provider_name")) || (workspaces && !m.HasIndex("node_workspaces", "node_workspace_target")) ||
		(components && !m.HasIndex("node_components", "node_installation")) ||
		(linked && (!components || !m.HasIndex("node_connections", "idx_node_connections_component_id"))) ||
		(containers && (!m.HasColumn("node_containers", "runtime_revision") || !m.HasColumn("node_containers", "log_file_use_id"))) {
		return fmt.Errorf("unexpected legacy node schema, refusing to remove tables")
	}

	// MySQL commits DDL separately. Finish the copies in one transaction
	// before dropping anything. Replaying after a partial drop is safe.
	if err := db.Transaction(func(tx *gorm.DB) error {
		if workspaces {
			if err := copyNodeWorkspaces(tx); err != nil {
				return err
			}
		}
		if providers {
			if err := copyCloudProfiles(tx); err != nil {
				return err
			}
		}
		if providerID {
			if err := tx.Exec("UPDATE nodes SET cloud_profile_ref = provider_id").Error; err != nil {
				return err
			}
		}
		if components {
			if err := copyNodeSnapshots[componentSnapshot](tx, "components", "kind, id"); err != nil {
				return err
			}
		}
		if containers {
			if err := copyNodeSnapshots[containerSnapshot](tx, "containers", "runtime_revision, name, attempt"); err != nil {
				return err
			}
		}
		if err := copyRuntimeDetails(tx); err != nil {
			return err
		}
		if !linked {
			return nil
		}
		var missing int64
		if err := tx.Table("node_connections AS l").
			Joins("LEFT JOIN devices d ON d.id = l.device_id").
			Joins("LEFT JOIN node_components c ON c.id = l.component_id").
			Joins("LEFT JOIN nodes n ON n.id = c.node_id").
			Where("d.id IS NULL OR n.id IS NULL OR d.workspace_id <> n.workspace_id OR (d.node_id IS NOT NULL AND d.node_id <> c.node_id)").Count(&missing).Error; err != nil {
			return err
		}
		if missing > 0 {
			return fmt.Errorf("cannot migrate %d orphaned or conflicting node connections", missing)
		}
		return tx.Exec(`UPDATE devices SET node_id = (
   SELECT c.node_id FROM node_connections l JOIN node_components c ON c.id = l.component_id
   WHERE l.device_id = devices.id
  ) WHERE id IN (SELECT device_id FROM node_connections)`).Error
	}); err != nil {
		return err
	}

	for _, model := range []any{node, &models.Ingress{}, &models.NodeOperation{}} {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			return err
		}
		for _, idx := range stmt.Schema.ParseIndexes() {
			if !m.HasIndex(model, idx.Name) {
				if err := m.CreateIndex(model, idx.Name); err != nil {
					return err
				}
			}
		}
	}
	// Use the migration lock's pinned connection, including on MySQL.
	for _, table := range []string{"node_connections", "node_components", "node_containers", "node_workspaces", "node_providers", "node_ports", "node_identities", "node_runtimes", "ingress_bindings", "ingress_events", "node_events"} {
		if m.HasTable(table) {
			if err := db.Exec("DROP TABLE " + table).Error; err != nil {
				return err
			}
		}
	}
	if providerID {
		if m.HasIndex(node, "idx_nodes_provider_id") {
			if err := m.DropIndex(node, "idx_nodes_provider_id"); err != nil {
				return err
			}
		}
		if err := db.Exec("ALTER TABLE nodes DROP COLUMN provider_id").Error; err != nil {
			return err
		}
	}
	const oldIndex = "idx_nodes_management_workspace_id"
	if m.HasIndex(node, oldIndex) {
		if err := m.DropIndex(node, oldIndex); err != nil {
			return err
		}
	}
	return db.Exec("ALTER TABLE nodes DROP COLUMN management_workspace_id").Error
}

// The old schema permitted many projections. Never guess which workspace
// should receive a shared resource or silently combine their grants.
func copyNodeWorkspaces(tx *gorm.DB) error {
	var conflicts int64
	if err := tx.Raw(`SELECT COUNT(*) FROM nodes n WHERE
	 (SELECT COUNT(*) FROM node_workspaces w WHERE w.node_id=n.id) <> 1
	 OR EXISTS (SELECT 1 FROM node_workspaces w WHERE w.node_id=n.id AND w.workspace_id<>n.management_workspace_id)`).Scan(&conflicts).Error; err != nil {
		return err
	}
	if conflicts != 0 {
		return fmt.Errorf("%d nodes need exactly one matching workspace before migration", conflicts)
	}
	return tx.Exec(`UPDATE nodes SET
	 workspace_id = (SELECT workspace_id FROM node_workspaces w WHERE w.node_id=nodes.id),
	 name = (SELECT name FROM node_workspaces w WHERE w.node_id=nodes.id),
	 owner = (SELECT owner FROM node_workspaces w WHERE w.node_id=nodes.id)`).Error
}

func copyNodeSnapshots[T any](tx *gorm.DB, column, order string) error {
	table := "node_" + column
	var ids []string
	if err := tx.Table(table).Distinct("node_id").Pluck("node_id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		var rows []T
		if err := tx.Table(table).Where("node_id = ?", id).Order(order).Find(&rows).Error; err != nil {
			return err
		}
		data, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		var count int64
		target := tx.Model(&models.Node{}).Where("id = ?", id).Session(&gorm.Session{})
		if err := target.Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return fmt.Errorf("cannot migrate %s for missing node %q", column, id)
		}
		var value any = models.JSON(data)
		if ports, ok := any(rows).([]models.NodePort); ok {
			value = models.NodePorts(ports)
		}
		if err := target.UpdateColumn(column, value).Error; err != nil {
			return err
		}
	}
	return nil
}

// Retain the original profile IDs and only store credential references.
func copyCloudProfiles(tx *gorm.DB) error {
	var profiles []struct {
		ID            string       `json:"id"`
		WorkspaceID   string       `json:"workspaceID"`
		Name          string       `json:"name"`
		Provider      string       `json:"provider"`
		Account       string       `json:"account"`
		Region        string       `json:"region"`
		CredentialRef string       `json:"credentialRef"`
		Config        *models.JSON `json:"config,omitempty"`
		Owner         string       `json:"owner"`
		LastSyncAt    *int64       `json:"lastSyncAt,omitempty"`
		CreatedAt     int64        `json:"createdAt"`
		UpdatedAt     int64        `json:"updatedAt"`
	}
	if err := tx.Table("node_providers").Order("id").Find(&profiles).Error; err != nil || len(profiles) == 0 {
		return err
	}
	data, err := json.Marshal(profiles)
	if err != nil {
		return err
	}
	setting := models.Setting{Key: "node.cloudProfiles"}
	err = tx.First(&setting).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		setting.Value = data
		return tx.Create(&setting).Error
	}
	if err != nil {
		return err
	}
	if !bytes.Equal(data, setting.Value) {
		return fmt.Errorf("conflicting node.cloudProfiles setting")
	}
	return nil
}

// 0011 shipped before the runtime API. Never discard manually seeded
// histories or ambiguous external resources when consolidating the schema.
func copyRuntimeDetails(tx *gorm.DB) error {
	m := tx.Migrator()
	for table, column := range map[string]string{
		"node_identities": "identity_hash", "node_runtimes": "runtime_revision", "node_ports": "container_port",
		"ingress_bindings": "activation_revision", "ingress_events": "actor_conversation_id", "node_events": "actor_conversation_id",
	} {
		if !m.HasTable(table) {
			continue
		}
		if !m.HasColumn(table, column) {
			return fmt.Errorf("unexpected legacy table %s", table)
		}
		if table == "node_ports" {
			if err := copyNodeSnapshots[models.NodePort](tx, "ports", "id"); err != nil {
				return err
			}
			continue
		}
		var count int64
		if err := tx.Table(table).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return fmt.Errorf("cannot remove nonempty legacy table %s: review its manually populated rows before upgrading", table)
		}
	}
	return nil
}
