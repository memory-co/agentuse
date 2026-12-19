package database

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

// ImportV2 creates an independent schema. No v1 table is ever updated or dropped.
func ImportV2(ctx context.Context, config Config, path string) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer z.Close()
	f, err := z.Open("manifest.json")
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return err
	}
	var m transferManifest
	if err = json.Unmarshal(data, &m); err != nil || m.Format != migrationFormat {
		return errors.New("expected an offline database export-v1 archive")
	}
	store, err := connect(config, false)
	if err != nil {
		return err
	}
	defer store.Close()
	db := store.db.WithContext(ctx)
	tables, err := transferTables(db)
	if err != nil {
		return err
	}
	if db.Name() != m.Driver || len(tables) != len(m.Tables) || len(z.File) != len(tables)+1 {
		return errors.New("incompatible database driver or incomplete v1 archive")
	}
	for i, t := range tables {
		e := m.Tables[i]
		if e.Table != t.source || !slices.Equal(e.Columns, t.oldColumns) || e.Rows < 0 || e.LastID < 0 || len(e.SHA256) != 64 || z.File[i].Name != t.source+".jsonl" {
			return fmt.Errorf("invalid archive entry for %s", t.source)
		}
	}
	return withMigrationLock(db, func(tx *gorm.DB) error {
		if err := prepareImport(tx); err != nil {
			return err
		}
		// MySQL commits DDL implicitly. Keep its pending marker until all
		// imported rows and the final migration ID commit in a single transaction.
		if tx.Name() == "mysql" {
			for i, t := range tables {
				if last := m.Tables[i].LastID; t.auto != "" && last > 0 {
					if err := tx.Exec(fmt.Sprintf("ALTER TABLE %s AUTO_INCREMENT = %d", t.target, last+1)).Error; err != nil {
						return err
					}
				}
			}
		}
		load := func(q *gorm.DB) error {
			if err := q.Exec("DELETE FROM v2_namespaces WHERE id=?", "default").Error; err != nil {
				return err
			}
			// Clients precede calls in the v1 archive. Bind only calls whose
			// original registration still matches, never a replacement key.
			keys := map[legacyRegistration]string{}
			for i, t := range tables {
				if err := t.load(ctx, q, z.File[i], m.Tables[i], keys); err != nil {
					return fmt.Errorf("import %s: %w", t.source, err)
				}
			}
			var count int64
			if err := q.Model(&models.Namespace{}).Where("id=?", "default").Count(&count).Error; err != nil {
				return err
			}
			if count != 1 {
				return errors.New("missing default namespace")
			}
			if err := migrateNodeTypes(q); err != nil {
				return err
			}
			if err := mergeRegistrations(q); err != nil {
				return err
			}
			if err := retireLegacyDispatches(q); err != nil {
				return err
			}
			result := q.Table(migrationTable).Where("id=?", pendingImport).Update("id", InitialMigration)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errors.New("missing import marker")
			}
			return nil
		}
		if tx.Name() == "mysql" {
			if err := tx.Transaction(load); err != nil {
				return err
			}
		} else if err := load(tx); err != nil {
			return err
		}
		// Use the connection already pinned by withMigrationLock. The MySQL
		// migrator's DropTable would try to acquire another connection.
		for _, stmt := range []string{"DROP TABLE v2_import_device_ports", "DROP TABLE v2_import_device_port_events", "DROP TABLE v2_import_device_capabilities", "DROP TABLE v2_import_node_closure", "DROP TABLE v2_import_nodes", "DROP TABLE v2_import_clients"} {
			if err := tx.Exec(stmt).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func prepareImport(db *gorm.DB) error {
	tables, err := db.Migrator().GetTables()
	if err != nil {
		return err
	}
	if slices.Contains(tables, migrationTable) {
		var ids []string
		if err := db.Table(migrationTable).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if slices.Equal(ids, []string{pendingImport}) {
			return nil
		}
		return errors.New("refusing to overwrite an existing v2 database")
	}
	for _, table := range tables {
		if strings.HasPrefix(table, models.TablePrefix) {
			return fmt.Errorf("refusing to overwrite existing table %s", table)
		}
	}
	opts := *gormigrate.DefaultOptions
	opts.TableName = migrationTable
	return gormigrate.New(db, &opts, []*gormigrate.Migration{{ID: pendingImport, Migrate: func(q *gorm.DB) error {
		if err := createInitialSchema(q); err != nil {
			return err
		}
		return q.Migrator().CreateTable(&legacyNode{}, &legacyNodeClosure{}, &legacyClient{}, &legacyDeviceCapability{}, &legacyDevicePort{}, &legacyDevicePortEvent{})
	}}}).Migrate()
}

type legacyRegistration struct {
	Namespace, Device string
	Generation        int64
}

func (t transferTable) load(ctx context.Context, tx *gorm.DB, file *zip.File, e transferEntry, keys map[legacyRegistration]string) error {
	r, err := file.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	hash := sha256.New()
	dec := json.NewDecoder(io.TeeReader(r, hash))
	stmt := &gorm.Statement{DB: tx}
	cols := make([]string, len(t.columns))
	for i, c := range t.columns {
		cols[i] = stmt.Quote(c)
	}
	stmt.WriteString("INSERT INTO " + stmt.Quote(t.target) + " (" + strings.Join(cols, ",") + ") VALUES (")
	args := make([]any, len(cols))
	stmt.AddVar(stmt, args...)
	stmt.WriteByte(')')
	insert, err := tx.Statement.ConnPool.PrepareContext(ctx, stmt.SQL.String())
	if err != nil {
		return err
	}
	defer insert.Close()
	dest := t.destinations()
	var cells []json.RawMessage
	var rows int64
	for {
		if err := dec.Decode(&cells); err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		if len(cells) != len(t.oldColumns) || rows >= e.Rows {
			return errors.New("unexpected row shape or count")
		}
		if t.source == "workspaces" {
			if err := importRoutes(tx, cells); err != nil {
				return err
			}
			cells = slices.Concat(cells[:2], cells[6:])
		}
		if t.source == "devices" || t.source == "conversation_voice_calls" {
			var reg legacyRegistration
			isClient := t.source == "devices"
			idCol, generationCol := "device_id", "generation"
			if isClient {
				idCol, generationCol = "id", "credential_generation"
			}
			i := slices.Index(t.oldColumns, generationCol)
			if err := json.Unmarshal(cells[i], &reg.Generation); err != nil {
				return err
			}
			if err := json.Unmarshal(cells[slices.Index(t.oldColumns, "workspace_id")], &reg.Namespace); err != nil {
				return err
			}
			if err := json.Unmarshal(cells[slices.Index(t.oldColumns, idCol)], &reg.Device); err != nil {
				return err
			}
			if isClient {
				var hash string
				if err := json.Unmarshal(cells[slices.Index(t.oldColumns, "public_key_hash")], &hash); err != nil {
					return err
				}
				keys[reg] = hash
				cells = slices.Delete(cells, i, i+1)
			} else {
				cells[i], _ = json.Marshal(keys[reg])
			}
		}
		if t.source == "nodes" {
			i := slices.Index(t.columns, "status")
			var revision int64
			var runtime string
			if err := json.Unmarshal(cells[i], &revision); err != nil {
				return err
			}
			if err := json.Unmarshal(cells[i+1], &runtime); err != nil {
				return err
			}
			status, err := mergeNodeStatus(runtime, revision)
			if err != nil {
				return fmt.Errorf("invalid runtime on row %d: %w", rows+1, err)
			}
			cells[i], _ = json.Marshal(status)
			cells = slices.Delete(cells, i+1, i+2)
		}
		for i, cell := range cells {
			if err := json.Unmarshal(cell, dest[i]); err != nil {
				return fmt.Errorf("invalid row %d column %s", rows+1, t.columns[i])
			}
			v := reflect.ValueOf(dest[i]).Elem()
			args[i] = nil
			if !v.IsNil() {
				args[i] = v.Elem().Interface()
			}
		}
		if t.source == "views" {
			kind := args[slices.Index(t.columns, "kind")]
			switch kind {
			case "device":
				args[slices.Index(t.columns, "kind")] = "node"
			case "issue":
				args[slices.Index(t.columns, "kind")] = "item"
			case "navigation":
				idx := slices.Index(t.columns, "config")
				var cfg struct {
					Items []string `json:"items"`
				}
				raw, ok := args[idx].(models.JSON)
				if !ok {
					return errors.New("missing navigation config")
				}
				if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
					return err
				}
				for i, item := range cfg.Items {
					switch item {
					case "issues":
						cfg.Items[i] = "items"
					case "devices":
						cfg.Items[i] = "node"
					}
				}
				data, err := json.Marshal(cfg)
				if err != nil {
					return err
				}
				args[idx] = string(data)
			}
		}
		if _, err := insert.ExecContext(ctx, args...); err != nil {
			return fmt.Errorf("write row %d: %w", rows+1, err)
		}
		rows++
	}
	if rows != e.Rows || hex.EncodeToString(hash.Sum(nil)) != e.SHA256 {
		return errors.New("row count or checksum mismatch")
	}
	if t.auto != "" {
		switch tx.Name() {
		case "postgres":
			return tx.Exec("SELECT setval(pg_get_serial_sequence(?,?),n,true) FROM (SELECT GREATEST(COALESCE(MAX("+stmt.Quote(t.auto)+"),0),?) AS n FROM "+stmt.Quote(t.target)+") s WHERE n>0", t.target, t.auto, e.LastID).Error
		case "sqlite":
			if e.LastID > 0 {
				// sqlite_sequence.name has no unique constraint.
				if err := tx.Exec("INSERT INTO sqlite_sequence(name,seq) SELECT ?,? WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name=?)", t.target, e.LastID, t.target).Error; err != nil {
					return err
				}
				return tx.Exec("UPDATE sqlite_sequence SET seq=MAX(seq,?) WHERE name=?", e.LastID, t.target).Error
			}
		}
	}
	return nil
}

// The offline v1 archive stores web aliases on the workspace itself.
func importRoutes(tx *gorm.DB, cells []json.RawMessage) error {
	var id, code, name, icon, nav string
	var created int64
	for i, v := range map[int]any{0: &id, 2: &code, 3: &name, 4: &icon, 5: &nav, 7: &created} {
		if err := json.Unmarshal(cells[i], v); err != nil {
			return err
		}
	}
	add := func(module, code, name, icon string) error {
		return tx.Create(&models.Router{Namespace: id, Module: module, Name: name, Icon: icon, Path: &code, Aliases: "[]", CreatedAt: created, UpdatedAt: created}).Error
	}
	if err := add("item", code, name, icon); err != nil {
		return err
	}
	if nav == "" {
		return nil
	}
	var menu []struct{ ID, Code, Name, Icon string }
	if err := json.Unmarshal([]byte(nav), &menu); err != nil {
		return err
	}
	for _, entry := range menu {
		module := strings.TrimSuffix(entry.ID, "s")
		base := module
		switch entry.ID {
		case "explore":
			module, base = "explorer", "explorer"
		case "devices":
			module, base = "node", "node"
		}
		if entry.Code == "" || entry.Code == entry.ID {
			entry.Code = base
		}
		if err := add(module, entry.Code, entry.Name, entry.Icon); err != nil {
			return err
		}
	}
	return nil
}
