package export

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestTableParts(t *testing.T) {
	for _, count := range []int{0, rowsPerPart, rowsPerPart + 1} {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		table := &tableWriter{progress: &progress{}, zip: z, name: "messages", info: &tableInfo{}}
		for i := 0; i < count; i++ {
			if err := table.add(map[string]int{"id": i}); err != nil {
				t.Fatal(err)
			}
		}
		if err := table.finish(); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		archive, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		if err != nil {
			t.Fatal(err)
		}
		if len(archive.File) != max(1, (count+rowsPerPart-1)/rowsPerPart) || int(table.info.Rows) != count {
			t.Fatal(table.info)
		}
		seen := 0
		for i, part := range archive.File {
			if part.Name != table.info.Parts[i] {
				t.Fatal(part.Name)
			}
			src, err := part.Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(src)
			src.Close()
			var records []map[string]int
			if err != nil || json.Unmarshal(data, &records) != nil || records == nil || len(records) > rowsPerPart {
				t.Fatal(part.Name, err)
			}
			for _, row := range records {
				if row["id"] != seen {
					t.Fatal(row, seen)
				}
				seen++
			}
		}
		if seen != count {
			t.Fatal(seen, count)
		}
	}
}

// A migration adding a new table must explicitly choose whether to export it.
func TestTableCoverage(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	covered := map[string]bool{"v2_store_locks": true, "v2_schema_migrations": true, "v2_server_exports": true}
	for _, model := range database.DataModels() {
		stmt := &gorm.Statement{DB: db.Connection()}
		if err = stmt.Parse(model); err != nil {
			t.Fatal(err)
		}
		if covered[stmt.Schema.Table] {
			t.Fatalf("duplicate or internal table %s", stmt.Schema.Table)
		}
		covered[stmt.Schema.Table] = true
	}
	tables, err := db.Connection().Migrator().GetTables()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range tables {
		if !covered[name] && !strings.HasPrefix(name, "sqlite_") {
			t.Errorf("unclassified table %s", name)
		}
	}
}

func TestExportOmitsProviderCredentials(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p := models.Provider{ID: "one", Namespace: "default", Name: "inventory", Type: "aws", Account: "12345", AuthType: "access_key", Credentials: []byte("opaque"), Spec: "{}", Status: "{}"}
	if err := db.Connection().Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, err := writeTable(db.Connection(), z, &manifest{Tables: map[string]*tableInfo{}}, &models.Provider{}, &progress{})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.finish(); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	f, err := archive.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil || bytes.Contains(data, []byte("credentials")) || !bytes.Contains(data, []byte("inventory")) {
		t.Fatal(err, string(data))
	}
}
