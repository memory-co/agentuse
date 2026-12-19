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
			for i, t := range tables {
				if err := t.load(ctx, q, z.File[i], m.Tables[i]); err != nil {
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
			result := q.Table(migrationTable).Where("id=?", pendingImport).Update("id", InitialMigration)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errors.New("missing import marker")
			}
			// Imported rows still have the original v1 node types. Apply the
			// same data migration as an existing v2 installation before commit.
			return runMigrations(q)
		}
		if tx.Name() == "mysql" {
			return tx.Transaction(load)
		}
		return load(tx)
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
	return gormigrate.New(db, &opts, []*gormigrate.Migration{{ID: pendingImport, Migrate: createInitialSchema}}).Migrate()
}

func (t transferTable) load(ctx context.Context, tx *gorm.DB, file *zip.File, e transferEntry) error {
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
		if len(cells) != len(cols) || rows >= e.Rows {
			return errors.New("unexpected row shape or count")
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
		if t.source == "workspaces" || t.source == "views" {
			if err := t.importNavigation(args); err != nil {
				return fmt.Errorf("navigation row %d: %w", rows+1, err)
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

// Only the menu ID changes. Keep aliases, custom paths and device view filters intact.
func (t transferTable) importNavigation(row []any) error {
	var col int
	if t.source == "workspaces" {
		col = slices.Index(t.columns, "navigation")
		if row[col] == nil {
			return nil
		}
		var aliases []map[string]json.RawMessage
		if err := json.Unmarshal([]byte(row[col].(models.JSON)), &aliases); err != nil {
			return err
		}
		for _, entry := range aliases {
			if string(entry["id"]) == `"devices"` {
				entry["id"] = json.RawMessage(`"node"`)
			}
		}
		raw, err := json.Marshal(aliases)
		row[col] = models.JSON(raw)
		return err
	}
	if row[slices.Index(t.columns, "kind")] != "navigation" {
		return nil
	}
	col = slices.Index(t.columns, "config")
	var config struct {
		Items []string `json:"items"`
	}
	if err := json.Unmarshal([]byte(row[col].(models.JSON)), &config); err != nil {
		return err
	}
	for i, id := range config.Items {
		if id == "devices" {
			config.Items[i] = "node"
		}
	}
	raw, err := json.Marshal(config)
	row[col] = models.JSON(raw)
	return err
}
