package database

import (
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Keep the UID, resource name and device bindings. Both discovery and cloud
// lifecycle checks hash the canonical, compact JSON identity tuple.
func migrateNodeTypes(tx *gorm.DB) error {
	var nodes []models.Node
	return tx.Model(&models.Node{}).Select("id,type,spec,external_identity,identity_hash").
		Where("type IN ?", []string{"physical", "vm", "service"}).
		FindInBatches(&nodes, 100, func(batch *gorm.DB, _ int) error {
			for _, n := range nodes {
				kind := "machine"
				if n.Type == "service" {
					kind = "container"
				}
				updates := map[string]any{"type": kind}
				if n.Spec != nil {
					var spec map[string]json.RawMessage
					if err := json.Unmarshal([]byte(*n.Spec), &spec); err != nil || spec == nil {
						return fmt.Errorf("invalid spec on node %s", n.ID)
					}
					spec["type"], _ = json.Marshal(kind)
					raw, err := json.Marshal(spec)
					if err != nil {
						return err
					}
					updates["spec"] = string(raw)
				}
				if n.ExternalIdentity != nil {
					var parts []string
					if err := json.Unmarshal([]byte(*n.ExternalIdentity), &parts); err != nil || len(parts) != 5 || parts[3] != n.Type {
						return fmt.Errorf("invalid external identity on node %s", n.ID)
					}
					old, _ := json.Marshal(parts)
					if n.IdentityHash != nil && *n.IdentityHash != identity.HashSecret(string(old)) {
						return fmt.Errorf("identity mismatch on node %s", n.ID)
					}
					parts[3] = kind
					raw, _ := json.Marshal(parts)
					updates["external_identity"] = string(raw)
					if n.IdentityHash != nil {
						updates["identity_hash"] = identity.HashSecret(string(raw))
					}
				}
				if err := batch.Model(&models.Node{}).Where("id=?", n.ID).UpdateColumns(updates).Error; err != nil {
					return err
				}
			}
			return nil
		}).Error
}
