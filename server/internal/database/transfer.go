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
	"os"
	"reflect"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

// This private, offline format includes credentials. Never expose it through
// the redacted export API. All identifiers come from the compiled schema.
const migrationFormat = "agentuse.database.v1"

type transferManifest struct {
	Format string          `json:"format"`
	Driver string          `json:"driver"`
	Tables []transferEntry `json:"tables"`
}
type transferEntry struct {
	Table   string   `json:"table"`
	Columns []string `json:"columns"`
	Rows    int64    `json:"rows"`
	LastID  int64    `json:"last_id,omitempty"`
	SHA256  string   `json:"sha256"`
}

type transferTable struct {
	source, target      string
	oldColumns, columns []string
	types               []reflect.Type
	auto                string
}

func transferTables(db *gorm.DB) ([]transferTable, error) {
	var tables []transferTable
	for _, model := range append(legacyModels(), &models.ServerExport{}) {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			return nil, err
		}
		t := transferTable{target: stmt.Schema.Table}
		t.source = strings.TrimPrefix(strings.TrimPrefix(t.target, models.TablePrefix), "import_")
		switch t.source {
		case "routers":
			continue
		case "items":
			t.source = "issues"
		case "item_versions", "item_updates", "item_update_messages":
			t.source = "issue" + strings.TrimPrefix(t.source, "item")
		case "node_harnesses":
			t.source = "device_harnesses"
		case "clients":
			t.source = "devices"
		case "namespaces":
			t.source = "workspaces"
		case "namespace_members":
			t.source = "workspace_members"
		}
		for _, col := range stmt.Schema.DBNames {
			field := stmt.Schema.FieldsByDBName[col]
			if !field.Creatable || col == "category" || (t.source == "ingresses" && (col == "display_name" || col == "agent_id" || col == "parent_agent_id")) {
				continue
			} // The database computes generated columns.
			t.columns = append(t.columns, col)
			if field.AutoIncrement {
				t.auto = col
			}
			typ := field.IndirectFieldType
			// Preserve JSON literally, including unknown port fields and JSON null.
			if t.source == "nodes" && col == "status" {
				t.oldColumns = append(t.oldColumns, "runtime_revision", "runtime")
				t.types = append(t.types, reflect.TypeOf(""))
				continue
			}
			if t.source == "nodes" && col == "ports" {
				typ = reflect.TypeOf("")
			}
			t.types = append(t.types, typ)
			if t.source == "devices" && col == "id" {
				t.oldColumns = append(t.oldColumns, "credential_generation")
			}
			if t.source == "conversation_voice_calls" && col == "public_key_hash" {
				col = "generation"
			}
			if col == "namespace" {
				switch t.source {
				case "nodes", "ingresses", "operations", "resource_metadata":
				case "harnesses":
					col = "scope_id"
				default:
					col = "workspace_id"
				}
			}
			if col == "item_id" && (t.source == "issues" || t.source == "issue_versions" || t.source == "issue_updates") {
				col = "issue_id"
			}
			t.oldColumns = append(t.oldColumns, col)
		}
		if t.source == "workspaces" {
			t.oldColumns = []string{"id", "name", "item_code", "item_name", "item_icon", "navigation", "created_by", "created_at"}
		}
		tables = append(tables, t)
	}
	return tables, nil
}

func (t transferTable) destinations() []any {
	row := make([]any, len(t.types))
	for i, typ := range t.types {
		row[i] = reflect.New(reflect.PointerTo(typ)).Interface()
	}
	return row
}

var legacyMigrations = []string{
	"0001_resource_inbox",
	"0002_agent_avatar",
	"0003_decisions",
	"0004_decision_continuations",
	"0005_device_harness_models",
	"0006_conversation_voice_calls",
	"0007_device_harness_usage",
	"0008_voice_messages",
	"0009_server_exports",
	"0010_workspace_navigation",
	"0011_nodes_ingresses",
	"0012_node_details",
	"0013_operations",
}

func checkLegacy(db *gorm.DB) error {
	var ids []string
	if err := db.Table("schema_migrations").Order("id").Pluck("id", &ids).Error; err != nil {
		return fmt.Errorf("cannot read v1 schema history: %w", err)
	}
	if !slices.Equal(ids, legacyMigrations) {
		return errors.New("unsupported v1 schema: first upgrade with the last v1 server through 0013_operations")
	}
	return nil
}

// ExportV1 reads a consistent database snapshot. Blob objects stay in fileService.
func ExportV1(ctx context.Context, config Config, path string) (err error) {
	store, err := connect(config, true)
	if err != nil {
		return err
	}
	defer store.Close()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(path)
		}
	}()
	z := zip.NewWriter(f)
	err = store.ReadSnapshot(ctx, func(tx *gorm.DB) error {
		if err := checkLegacy(tx); err != nil {
			return err
		}
		// MySQL caches AUTO_INCREMENT in information_schema. Read the
		// current counter even if all recent events were archived.
		if tx.Name() == "mysql" {
			if err := tx.Exec("SET SESSION information_schema_stats_expiry=0").Error; err != nil {
				return err
			}
		}
		tables, err := transferTables(tx)
		if err != nil {
			return err
		}
		m := transferManifest{Format: migrationFormat, Driver: tx.Name()}
		for _, t := range tables {
			entry, err := t.export(tx, z)
			if err != nil {
				return fmt.Errorf("export %s: %w", t.source, err)
			}
			m.Tables = append(m.Tables, entry)
		}
		w, err := z.Create("manifest.json")
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(m)
	})
	if err != nil {
		return err
	}
	if err = z.Close(); err != nil {
		return err
	}
	return f.Sync()
}

func (t transferTable) export(tx *gorm.DB, z *zip.Writer) (transferEntry, error) {
	e := transferEntry{Table: t.source, Columns: t.oldColumns}
	if t.auto != "" {
		// Deleted rows (notably archived run events) can leave a high-water
		// mark above MAX(id). Retain it to avoid reusing those IDs.
		var err error
		switch tx.Name() {
		case "sqlite":
			err = tx.Raw("SELECT COALESCE(MAX(seq),0) FROM sqlite_sequence WHERE name=?", t.source).Row().Scan(&e.LastID)
		case "postgres":
			err = tx.Raw("SELECT COALESCE(pg_sequence_last_value(pg_get_serial_sequence(?,?)::regclass),0)", t.source, t.auto).Row().Scan(&e.LastID)
		case "mysql":
			err = tx.Raw("SELECT COALESCE(AUTO_INCREMENT,1)-1 FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name=?", t.source).Row().Scan(&e.LastID)
		}
		if err != nil {
			return e, err
		}
	}
	stmt := &gorm.Statement{DB: tx}
	cols := make([]string, len(t.oldColumns))
	for i, col := range t.oldColumns {
		cols[i] = stmt.Quote(col)
	}
	rows, err := tx.Table(t.source).Select(strings.Join(cols, ",")).Rows()
	if err != nil {
		return e, err
	}
	defer rows.Close()
	w, err := z.Create(t.source + ".jsonl")
	if err != nil {
		return e, err
	}
	h := sha256.New()
	enc := json.NewEncoder(io.MultiWriter(w, h))
	if t.source == "workspaces" {
		t.types = slices.Insert(t.types, 2, reflect.TypeOf(""), reflect.TypeOf(""), reflect.TypeOf(""), reflect.TypeOf(models.JSON("")))
	}
	if t.source == "nodes" {
		t.types = slices.Insert(t.types, slices.Index(t.columns, "status"), reflect.TypeOf(int64(0)))
	}
	if t.source == "devices" {
		t.types = slices.Insert(t.types, slices.Index(t.oldColumns, "credential_generation"), reflect.TypeOf(int64(0)))
	}
	if t.source == "conversation_voice_calls" {
		t.types[slices.Index(t.oldColumns, "generation")] = reflect.TypeOf(int64(0))
	}
	row := t.destinations()
	for rows.Next() {
		if err := rows.Scan(row...); err != nil {
			return e, err
		}
		if err := enc.Encode(row); err != nil {
			return e, err
		}
		e.Rows++
	}
	e.SHA256 = hex.EncodeToString(h.Sum(nil))
	return e, rows.Err()
}
