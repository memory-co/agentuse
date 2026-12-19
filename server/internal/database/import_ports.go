package database

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

// Rebuild targets only from verified client links. The v1 rows are read
// exclusively by the offline importer and dropped after a successful load.
func importPortData(tx *gorm.DB) error {
	var nodes []models.Node
	if err := tx.Select("id,namespace,client_id,owner").Where("client_id IS NOT NULL").Find(&nodes).Error; err != nil {
		return err
	}
	type key struct{ ns, id string }
	byClient := map[key]models.Node{}
	for _, n := range nodes {
		byClient[key{n.Namespace, *n.ClientID}] = n
	}
	var caps []legacyDeviceCapability
	if err := tx.Order("capability").Find(&caps).Error; err != nil {
		return err
	}
	groups := map[key][]string{}
	for _, c := range caps {
		k := key{c.Namespace, c.DeviceID}
		groups[k] = append(groups[k], c.Capability)
	}
	for k, names := range groups {
		raw, _ := json.Marshal(names)
		if err := tx.Model(&models.Node{}).Where("namespace=? AND client_id=?", k.ns, k.id).UpdateColumn("capabilities", models.JSON(raw)).Error; err != nil {
			return err
		}
	}

	var ports []legacyDevicePort
	if err := tx.Find(&ports).Error; err != nil {
		return err
	}
	targets := map[key]string{}
	for _, v := range ports {
		n, ok := byClient[key{v.Namespace, v.DeviceID}]
		if !ok {
			return fmt.Errorf("port %s has no verified node, remove it before migration", v.ID)
		}
		var p models.NodePort
		err := tx.Where("namespace=? AND node_id=? AND protocol='TCP' AND port=?", v.Namespace, n.ID, v.Port).Take(&p).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			p = models.NodePort{ID: v.ID, NodeID: n.ID, Namespace: v.Namespace, Protocol: "TCP", Name: v.Name, ContainerPort: v.Port, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
			err = tx.Create(&p).Error
		}
		if err != nil {
			return err
		}
		targets[key{v.Namespace, v.ID}] = p.ID
		row := models.PortPreview{
			ID: v.ID, Namespace: v.Namespace, NodeID: n.ID, DeviceID: v.DeviceID, TargetID: p.ID,
			Port: v.Port, Name: v.Name, Enabled: v.Enabled, TTLMinutes: v.TTLMinutes, ExpiresAt: v.ExpiresAt,
			ConversationID: v.ConversationID, ParentConversationID: v.ParentConversationID,
			AgentID: v.AgentID, ParentAgentID: v.ParentAgentID, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		}
		route := row.Route(n.Owner, "")
		if err := tx.Create(&route).Error; err != nil {
			return err
		}
	}

	var events []legacyDevicePortEvent
	return tx.FindInBatches(&events, 500, func(batch *gorm.DB, _ int) error {
		ops := make([]models.Operation, 0, len(events))
		for _, e := range events {
			n := byClient[key{e.Namespace, e.DeviceID}]
			target := targets[key{e.Namespace, e.PortID}]
			if target == "" {
				target = e.PortID
			}
			raw, _ := json.Marshal(models.PortSnapshot{
				NodeID: n.ID, DeviceID: e.DeviceID, PortID: e.PortID, Name: e.Name, Port: e.Port,
				TTLMinutes: e.TTLMinutes, ExpiresAt: e.ExpiresAt, UserID: e.UserID, ActorDeviceID: e.ActorDeviceID,
				ActorConversationID: e.ActorConversationID, ConversationID: e.ConversationID, ParentConversationID: e.ParentConversationID,
			})
			req := models.JSON(raw)
			op := models.Operation{ID: fmt.Sprintf("op_v1_port_%020d", e.ID), Namespace: e.Namespace, ResourceType: "node_port", ResourceID: target, Action: e.Action, Request: &req, Status: "succeeded", CreatedAt: e.CreatedAt, UpdatedAt: e.CreatedAt, FinishedAt: &e.CreatedAt}
			switch e.ActorType {
			case "human":
				op.ActorType, op.ActorID = "user", e.UserID
			case "system":
				op.ActorType, op.ActorID = "system", "ingress-expiry"
			case "ai":
				op.ActorType, op.ActorID, op.RunID = "agent", e.AgentID, e.RunID
				op.CoordinatorConversationID = e.ParentConversationID
				if e.ActorConversationID != e.ParentConversationID {
					op.ExecutorConversationID = e.ActorConversationID
				}
			default:
				return fmt.Errorf("unrecognized v1 port actor for event %d", e.ID)
			}
			ops = append(ops, op)
		}
		return batch.Create(&ops).Error
	}).Error
}
