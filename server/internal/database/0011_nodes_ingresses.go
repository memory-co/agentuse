package database

import (
	"fmt"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func nodeModels() []any {
	return []any{
		&models.Node{}, &models.NodeClosure{}, &models.NodeWorkspace{},
		&models.NodeProvider{}, &models.NodeIdentity{}, &models.NodeRuntime{},
		&models.NodeContainer{}, &models.NodeComponent{}, &models.NodeConnection{},
		&models.NodePort{}, &models.NodeOperation{}, &models.NodeEvent{},
		&models.Ingress{}, &models.IngressBinding{}, &models.IngressEvent{},
	}
}

// Add storage only. An existing device is not proof of a node identity.
// Fresh baselines and partially applied MySQL upgrades can already have tables.
func migrateNodes(db *gorm.DB) error {
	if db.Dialector.Name() == "mysql" {
		db = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
	}
	m := db.Migrator()
	for _, model := range nodeModels() {
		if !m.HasTable(model) {
			if err := m.CreateTable(model); err != nil {
				return err
			}
			continue
		}
		// These names (especially nodes) can collide in a shared database.
		// Never adopt an unrelated table into the export allowlist.
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			return err
		}
		columns, err := m.ColumnTypes(model)
		if err != nil {
			return err
		}
		names := make(map[string]bool, len(columns))
		for _, col := range columns {
			names[col.Name()] = true
		}
		for _, name := range stmt.Schema.DBNames {
			if !names[name] {
				return fmt.Errorf("incompatible table %s: missing column %s", stmt.Table, name)
			}
		}
	}
	return nil
}
