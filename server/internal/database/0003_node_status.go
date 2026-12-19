package database

import (
	"encoding/json"
	"fmt"
	"strconv"

	"gorm.io/gorm"
)

// Both existing v2 databases and v1 archives have separate runtime columns.
// Keep provider fields intact, even when this server doesn't recognize them.
func mergeNodeStatus(runtime string, revision int64) (string, error) {
	var fields map[string]json.RawMessage
	if runtime != "" {
		if err := json.Unmarshal([]byte(runtime), &fields); err != nil {
			return "", err
		}
	}
	if fields == nil {
		fields = make(map[string]json.RawMessage)
	}
	fields["runtimeRevision"] = json.RawMessage(strconv.FormatInt(revision, 10))
	b, err := json.Marshal(fields)
	return string(b), err
}

func migrateNodeStatus(tx *gorm.DB) error {
	// MySQL DDL commits implicitly. After a rename we can safely repeat the
	// merge until the old counter has been dropped. Fresh schemas skip both.
	cols, err := tx.Migrator().ColumnTypes("v2_nodes")
	if err != nil {
		return err
	}
	var runtime, revision bool
	for _, c := range cols {
		switch c.Name() {
		case "runtime":
			runtime = true
		case "runtime_revision":
			revision = true
		}
	}
	if runtime {
		if err := tx.Exec("ALTER TABLE v2_nodes RENAME COLUMN runtime TO status").Error; err != nil {
			return err
		}
	}
	if !revision {
		return nil
	}
	var rows []struct {
		ID              string
		Status          string
		RuntimeRevision int64
	}
	err = tx.Table("v2_nodes").Select("id, status, runtime_revision").FindInBatches(&rows, 100, func(batch *gorm.DB, _ int) error {
		for _, r := range rows {
			raw, err := mergeNodeStatus(r.Status, r.RuntimeRevision)
			if err != nil {
				return fmt.Errorf("node %s: %w", r.ID, err)
			}
			if err := batch.Table("v2_nodes").Where("id=?", r.ID).UpdateColumn("status", raw).Error; err != nil {
				return err
			}
		}
		return nil
	}).Error
	if err != nil {
		return err
	}
	return tx.Exec("ALTER TABLE v2_nodes DROP COLUMN runtime_revision").Error
}
