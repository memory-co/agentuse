// Package harness registers immutable adapter packages and workspace selections.
package harness

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"github.com/google/uuid"
	builtins "github.com/memory-co/agentuse/harnessctl"
	"github.com/memory-co/agentuse/internal/adapterarchive"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/notification"
	"github.com/memory-co/agentuse/server/internal/service/file"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const builtinScope = models.BuiltinHarnessScope

var ErrConflict = errors.New("harness version already contains different bytes")

type Service struct {
	DB      *gorm.DB
	Files   *file.Service
	Now     func() time.Time
	Changes *notification.Broker
}

func (s *Service) ImportBuiltins(ctx context.Context) error {
	paths, err := fs.Glob(builtins.Bundles, "bundles/*.zip")
	if err != nil {
		return err
	}
	for _, path := range paths {
		data, err := builtins.Bundles.ReadFile(path)
		if err == nil {
			_, err = s.publish(ctx, builtinScope, "server", data)
		}
		if err != nil {
			return fmt.Errorf("import %s: %w", path, err)
		}
	}
	return nil
}

func (s *Service) Publish(ctx context.Context, user string, data io.Reader) (agentuse.HarnessPackageVersion, error) {
	raw, err := io.ReadAll(io.LimitReader(data, adapterarchive.MaxArchive+1))
	if err != nil {
		return agentuse.HarnessPackageVersion{}, err
	}
	version, err := s.publish(ctx, workspace.ID(ctx), user, raw)
	if err == nil {
		s.notify(ctx)
	}
	return version, err
}

func (s *Service) publish(ctx context.Context, scope, user string, raw []byte) (out agentuse.HarnessPackageVersion, err error) {
	bundle, err := adapterarchive.Read(raw)
	if err != nil {
		return out, err
	}
	if s.Files == nil {
		return out, errors.New("file storage unavailable")
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	name := adapterarchive.Name(bundle.Manifest.Name)
	row := models.Harness{}
	err = tx.Take(&row, "scope_id=? AND name=?", scope, name).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = models.Harness{ID: uuid.NewString(), ScopeID: scope, Name: name}
		if err = tx.Create(&row).Error; err != nil {
			return out, err
		}
	} else if err != nil {
		return out, err
	}
	var release models.HarnessVersion
	err = tx.Take(&release, "harness_id=? AND version=?", row.ID, bundle.Manifest.Version).Error
	if err == nil {
		if release.SHA256 != digest {
			return out, ErrConflict
		}
		if err = s.Files.RestoreContent(ctx, tx, scope, digest, bytes.NewReader(raw), int64(len(raw)), scope == builtinScope); err != nil {
			return out, err
		}
		return view(release), tx.Commit().Error
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return out, err
	}

	var manifest json.RawMessage = bundle.Files["manifest.json"]
	release = models.HarnessVersion{ID: uuid.NewString(), HarnessID: row.ID, Version: bundle.Manifest.Version,
		FileUseID: uuid.NewString(), SHA256: digest, Revision: bundle.Revision, SizeBytes: int64(len(raw)),
		Manifest: models.Text(manifest), CreatedAt: s.Now().Unix()}
	filename := release.Version + ".zip"
	use := models.FileUse{ID: release.FileUseID, Path: models.Text("harness/" + name + "/" + filename), Filename: filename,
		ContentType: "application/zip", CreatedAt: release.CreatedAt, CreatedBy: user}
	if err = s.Files.PutUse(ctx, tx, file.Scope{WorkspaceID: scope, Kind: "harness", ID: row.ID}, &use,
		bytes.NewReader(raw), digest, release.SizeBytes, nil); err != nil {
		return out, err
	}
	if err = tx.Create(&release).Error; err != nil {
		return out, err
	}
	if row.DefaultVersionID == "" {
		if err = tx.Model(&row).UpdateColumn("default_version_id", release.ID).Error; err != nil {
			return out, err
		}
	}
	return view(release), tx.Commit().Error
}

func view(row models.HarnessVersion) agentuse.HarnessPackageVersion {
	var m adapterarchive.Manifest
	_ = json.Unmarshal([]byte(row.Manifest), &m)
	platforms := append([]string{}, m.Platforms...)
	return agentuse.HarnessPackageVersion{ID: row.ID, Version: row.Version, Protocol: m.Protocol, Platforms: platforms,
		SHA256: row.SHA256, Revision: row.Revision, SizeBytes: row.SizeBytes, CreatedAt: row.CreatedAt}
}

func (s *Service) Catalog(ctx context.Context) ([]agentuse.HarnessPackage, error) {
	scope := workspace.ID(ctx)
	var rows []models.Harness
	err := s.DB.WithContext(ctx).Where("scope_id IN ?", []string{scope, builtinScope}).Order("name,scope_id").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	var picks []models.WorkspaceHarness
	if err := s.DB.WithContext(ctx).Where("workspace_id=?", scope).Find(&picks).Error; err != nil {
		return nil, err
	}
	selected := make(map[string]string, len(picks)+len(rows))
	for _, row := range rows {
		if selected[row.Name] == "" || row.ScopeID == builtinScope {
			selected[row.Name] = row.DefaultVersionID
		}
	}
	for _, match := range picks {
		selected[match.Name] = match.VersionID
	}
	out := make([]agentuse.HarnessPackage, 0, len(rows))
	for _, row := range rows {
		source := "custom"
		if row.ScopeID == builtinScope {
			source = "builtin"
		}
		var releases []models.HarnessVersion
		if err := s.DB.WithContext(ctx).Where("harness_id=?", row.ID).Order("created_at DESC,version DESC").Find(&releases).Error; err != nil {
			return nil, err
		}
		item := agentuse.HarnessPackage{ID: row.ID, Name: row.Name, Source: source, Versions: make([]agentuse.HarnessPackageVersion, 0, len(releases))}
		for _, release := range releases {
			item.Versions = append(item.Versions, view(release))
			if selected[row.Name] == release.ID {
				item.SelectedVersionID = release.ID
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) Selected(ctx context.Context) ([]agentuse.HarnessPackage, error) {
	var rows []struct {
		models.HarnessVersion
		Name string
	}
	scope := workspace.ID(ctx)
	err := s.DB.WithContext(ctx).Raw(`SELECT v.*, h.name FROM harnesses h
		LEFT JOIN workspace_harnesses w ON w.workspace_id=? AND w.name=h.name
		LEFT JOIN harnesses b ON b.scope_id=? AND b.name=h.name
		JOIN harness_versions v ON v.harness_id=h.id AND v.id=COALESCE(w.version_id,b.default_version_id,h.default_version_id)
		WHERE h.scope_id IN (?,?) ORDER BY h.name`, scope, builtinScope, scope, builtinScope).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	selected := make([]agentuse.HarnessPackage, 0, len(rows))
	for _, release := range rows {
		selected = append(selected, agentuse.HarnessPackage{Name: release.Name, SelectedVersionID: release.ID,
			Versions: []agentuse.HarnessPackageVersion{view(release.HarnessVersion)}})
	}
	return selected, nil
}

func (s *Service) Select(ctx context.Context, family, version string) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	row, rel, err := lookup(ctx, tx, version)
	if err != nil {
		return err
	}
	if row.ID != family {
		return database.ErrNotFound
	}
	pick := models.WorkspaceHarness{WorkspaceID: workspace.ID(ctx), Name: row.Name, VersionID: rel.ID}
	err = tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "workspace_id"}, {Name: "name"}},
		DoUpdates: clause.AssignmentColumns([]string{"version_id"})}).Create(&pick).Error
	if err != nil {
		return err
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	s.notify(ctx)
	return nil
}

func lookup(ctx context.Context, db *gorm.DB, version string) (models.Harness, models.HarnessVersion, error) {
	var row models.Harness
	var release models.HarnessVersion
	if err := db.WithContext(ctx).Take(&release, "id=?", version).Error; err != nil {
		return row, release, notFound(err)
	}
	err := db.WithContext(ctx).Take(&row, "id=? AND scope_id IN ?", release.HarnessID, []string{workspace.ID(ctx), builtinScope}).Error
	return row, release, notFound(err)
}

func (s *Service) Open(ctx context.Context, version string) (agentuse.HarnessPackageVersion, io.ReadCloser, error) {
	row, release, err := lookup(ctx, s.DB, version)
	if err != nil {
		return agentuse.HarnessPackageVersion{}, nil, err
	}
	if s.Files == nil {
		return agentuse.HarnessPackageVersion{}, nil, errors.New("file storage unavailable")
	}
	var use models.FileUse
	scope := file.Scope{WorkspaceID: row.ScopeID, Kind: "harness", ID: row.ID}
	if err = scope.Uses(ctx, s.DB).Take(&use, "id=? AND file_sha256=?", release.FileUseID, release.SHA256).Error; err != nil {
		return agentuse.HarnessPackageVersion{}, nil, notFound(err)
	}
	reader, size, err := s.Files.OpenUse(ctx, s.DB, row.ScopeID, release.SHA256)
	if err == nil && size != release.SizeBytes {
		reader.Close()
		return agentuse.HarnessPackageVersion{}, nil, fmt.Errorf("harness archive size changed")
	}
	return view(release), reader, err
}

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return database.ErrNotFound
	}
	return err
}

func (s *Service) notify(ctx context.Context) {
	s.Changes.PublishWorkspace(notification.Change{WorkspaceID: workspace.ID(ctx), Resource: "harness_catalog"})
}
