package database

import (
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Older installations stored desired state on the channel. Preserve it when
// creating the node before removing the old column. Fresh schemas have no flag.
func migrateChannelNodes(tx *gorm.DB) error {
	m := tx.Migrator()
	if !m.HasColumn(&models.Channel{}, "NodeID") {
		if err := m.AddColumn(&models.Channel{}, "NodeID"); err != nil {
			return err
		}
	}
	if m.HasColumn(&models.Channel{}, "enabled") {
		var rows []struct {
			ID, Namespace, Name, CreatedBy string
			Enabled                        bool
		}
		if err := tx.Model(&models.Channel{}).Select("id, namespace, name, created_by, enabled").Where("node_id IS NULL OR node_id=''").Find(&rows).Error; err != nil {
			return err
		}
		for _, c := range rows {
			ref := models.ProcessRef{Kind: "channel", ID: c.ID, Name: c.Name}
			n, err := CreateProcessNode(tx, c.Namespace, c.CreatedBy, ref, c.Enabled, time.Now().Unix())
			if err != nil {
				return err
			}
			if err = tx.Model(&models.Channel{}).Where("id=?", c.ID).UpdateColumn("node_id", n.ID).Error; err != nil {
				return err
			}
		}
		// SQLite's table-rebuilding ORM fallback drops the other unique indexes.
		if err := tx.Exec("ALTER TABLE v2_channels DROP COLUMN enabled").Error; err != nil {
			return err
		}
	}
	if !m.HasIndex(&models.Channel{}, "v2_channels_node") {
		return m.CreateIndex(&models.Channel{}, "v2_channels_node")
	}
	return nil
}
