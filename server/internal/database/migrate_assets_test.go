package database

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestAssetMigrationKeepsFixedFileAndLegacyRepositoryData(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("report")))
	blob := models.File{WorkspaceID: "default", SHA256: digest, SizeBytes: 6, StorageBackend: "local", StoragePath: "/report"}
	if err := db.db.Create(&blob).Error; err != nil {
		t.Fatal(err)
	}
	source := models.FileUse{
		ID: "old-version", WorkspaceID: "default", ScopeKind: "conversation", ScopeID: "source", Path: "report.txt",
		PathHash: fmt.Sprintf("%x", sha256.Sum256([]byte("report.txt"))), Version: 3, FileSHA256: &digest,
		Filename: "report.txt", ContentType: "text/plain", CreatedAt: 1, CreatedBy: "owner",
	}
	if err := db.db.Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.db.Migrator().DropTable(&models.Asset{}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"CREATE TABLE asset_references (id VARCHAR(128) PRIMARY KEY, workspace_id VARCHAR(128), kind VARCHAR(16), name VARCHAR(191), owner VARCHAR(128), url TEXT, conversation_id VARCHAR(128), attachment_id VARCHAR(128), created_at BIGINT)",
		"INSERT INTO asset_references VALUES ('collected','default','artifact','Report','owner','','source','old-version',2)",
		"INSERT INTO asset_references VALUES ('registered','default','repository','Repository','owner','https://example.test/repo','','',2)",
		"DELETE FROM schema_migrations WHERE id='0003_v4_assets'",
	} {
		if err := db.db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var assets []models.Asset
	if err := db.db.Find(&assets).Error; err != nil || len(assets) != 1 ||
		assets[0].ID != "collected" || assets[0].AttachmentID != source.ID || assets[0].UpdatedAt != 2 {
		t.Fatal(err, assets)
	}
	var versions []models.FileUse
	if err := db.db.Find(&versions, "scope_kind=? AND scope_id=?", "asset", "collected").Error; err != nil ||
		len(versions) != 1 || versions[0].Version != 1 || versions[0].FileSHA256 == nil ||
		*versions[0].FileSHA256 != digest || versions[0].Filename != source.Filename {
		t.Fatal(err, versions)
	}
	var stored int64
	if err := db.db.Model(&models.File{}).Count(&stored).Error; err != nil || stored != 1 {
		t.Fatal(err, stored)
	}
	var legacyURL string
	if err := db.db.Table("asset_references").Select("url").Where("id=?", "registered").Row().Scan(&legacyURL); err != nil || legacyURL != "https://example.test/repo" {
		t.Fatal(err, legacyURL)
	}
}
