package file

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/memory-co/agentuse/internal/attachment"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrVersionConflict = errors.New("file version has changed")
	ErrPathConflict    = errors.New("file path conflicts with an existing file or directory")
	ErrTooLarge        = errors.New("file exceeds size limit")
)

type Scope struct {
	WorkspaceID string
	Kind        string
	ID          string
}

func (s Scope) Uses(ctx context.Context, db *gorm.DB) *gorm.DB {
	return db.WithContext(ctx).Model(&models.FileUse{}).
		Where("file_use.workspace_id=? AND file_use.scope_kind=? AND file_use.scope_id=?", s.WorkspaceID, s.Kind, s.ID)
}

// CurrentVersion matches the latest revision, including deletion markers.
const CurrentVersion = `NOT EXISTS (SELECT 1 FROM file_use newer
	WHERE newer.workspace_id=f.workspace_id AND newer.scope_kind=f.scope_kind AND newer.scope_id=f.scope_id
	AND newer.path_hash=f.path_hash AND newer.version>f.version)`

const blobPrefix = "blobs/sha256/"

func blobPath(digest string) string {
	return blobPrefix + digest[:2] + "/" + digest
}

func pathDigest(path string) string {
	hash := sha256.Sum256([]byte(path))
	return hex.EncodeToString(hash[:])
}

// Stage hashes the input before opening a database transaction. The caller closes the staged file.
func Stage(src io.Reader, maxBytes int64) (*os.File, string, int64, error) {
	temp, err := os.CreateTemp("", "agentuse-file-*")
	if err != nil {
		return nil, "", 0, err
	}
	hash := sha256.New()
	limit := &io.LimitedReader{R: src, N: maxBytes}
	n, err := io.Copy(io.MultiWriter(temp, hash), limit)
	if err == nil && limit.N == 0 {
		var probe [1]byte
		if _, e := io.ReadFull(src, probe[:]); e == nil {
			err = ErrTooLarge
		} else if !errors.Is(e, io.EOF) {
			err = e
		}
	}
	if err == nil {
		_, err = temp.Seek(0, io.SeekStart)
	}
	if err != nil {
		temp.Close()
		os.Remove(temp.Name())
		return nil, "", 0, err
	}
	return temp, hex.EncodeToString(hash.Sum(nil)), n, nil
}

// PutUse publishes the staged content, then records an immutable revision.
// Its caller holds the shared database writer lock until commit.
func (s *Service) PutUse(ctx context.Context, tx *gorm.DB, scope Scope, use *models.FileUse, src io.ReadSeeker, digest string, expected *int64) error {
	if !validDigest(digest) {
		return fmt.Errorf("invalid file digest")
	}
	if _, err := nextVersion(ctx, tx, scope, use, expected); err != nil {
		return err
	}
	blob := models.File{SHA256: digest, StoragePath: blobPath(digest)}
	err := s.backend.Put(ctx, blob.StoragePath, src, use.SizeBytes, true)
	if errors.Is(err, ErrExists) {
		stream, size, openErr := s.backend.Get(ctx, blob.StoragePath)
		if openErr != nil {
			return openErr
		}
		hash := sha256.New()
		_, copyErr := io.Copy(hash, stream)
		closeErr := stream.Close()
		if copyErr != nil || closeErr != nil {
			return errors.Join(copyErr, closeErr)
		}
		if size != use.SizeBytes || hex.EncodeToString(hash.Sum(nil)) != digest {
			return fmt.Errorf("stored file failed integrity check")
		}
	} else if err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&blob).Error; err != nil {
		return err
	}
	use.FileSHA256 = &digest
	return tx.WithContext(ctx).Create(use).Error
}

func nextVersion(ctx context.Context, tx *gorm.DB, scope Scope, use *models.FileUse, expected *int64) (models.FileUse, error) {
	path := string(use.Path)
	if _, err := attachment.RelativePath(path); err != nil {
		return models.FileUse{}, err
	}
	last, err := scope.revision(ctx, tx, path, 0)
	if err != nil && !errors.Is(err, database.ErrNotFound) {
		return models.FileUse{}, err
	}
	if expected != nil && *expected != last.Version {
		return models.FileUse{}, ErrVersionConflict
	}
	use.WorkspaceID, use.ScopeKind, use.ScopeID = scope.WorkspaceID, scope.Kind, scope.ID
	use.PathHash, use.Version = pathDigest(path), last.Version+1
	return last, nil
}

func (s Scope) revision(ctx context.Context, db *gorm.DB, path string, version int64) (models.FileUse, error) {
	var use models.FileUse
	query := s.Uses(ctx, db).Where("path_hash=?", pathDigest(path))
	if version != 0 {
		query = query.Where("version=?", version)
	}
	err := query.Order("version DESC").Take(&use).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return use, database.ErrNotFound
	}
	if err == nil && string(use.Path) != path {
		return models.FileUse{}, ErrPathConflict
	}
	return use, err
}

func (s Scope) Resolve(ctx context.Context, db *gorm.DB, path string, version int64) (models.FileUse, error) {
	use, err := s.revision(ctx, db, path, version)
	if err == nil && use.FileSHA256 == nil {
		err = database.ErrNotFound
	}
	return use, err
}

func (s *Service) OpenUse(ctx context.Context, db *gorm.DB, digest string, expectedSize int64) (io.ReadCloser, int64, error) {
	var blob models.File
	if err := db.WithContext(ctx).Take(&blob, "sha256=?", digest).Error; err != nil {
		return nil, 0, err
	}
	stream, size, err := s.backend.Get(ctx, blob.StoragePath)
	if err == nil && expectedSize != size {
		stream.Close()
		return nil, 0, fmt.Errorf("stored file size differs")
	}
	return stream, size, err
}

func (s Scope) LivePaths(ctx context.Context, db *gorm.DB) ([]string, error) {
	paths := []string{}
	err := db.WithContext(ctx).Table("file_use f").
		Where("f.workspace_id=? AND f.scope_kind=? AND f.scope_id=? AND f.file_sha256 IS NOT NULL", s.WorkspaceID, s.Kind, s.ID).
		Where(CurrentVersion).Pluck("f.path", &paths).Error
	return paths, err
}

func (s Scope) ListVersions(ctx context.Context, db *gorm.DB, path string) ([]models.FileUse, error) {
	versions := []models.FileUse{}
	err := s.Uses(ctx, db).Where("path_hash=? AND path=?", pathDigest(path), path).
		Order("version DESC").Find(&versions).Error
	return versions, err
}

// DeletePath appends a marker. It leaves fixed versions available by ID.
func (s Scope) DeletePath(ctx context.Context, tx *gorm.DB, marker *models.FileUse, expected *int64) error {
	last, err := nextVersion(ctx, tx, s, marker, expected)
	if err != nil {
		return err
	}
	if last.FileSHA256 == nil {
		return database.ErrNotFound
	}
	return tx.WithContext(ctx).Create(marker).Error
}

func validDigest(digest string) bool {
	if len(digest) != 64 {
		return false
	}
	for _, c := range digest {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// RemoveUse releases one unpinned revision. When removing the head, the caller
// first records a deletion marker to preserve the path's version sequence.
func (s Scope) RemoveUse(ctx context.Context, tx *gorm.DB, id string) error {
	return s.Uses(ctx, tx).Where("id=?", id).Delete(&models.FileUse{}).Error
}

func (s Scope) Clear(ctx context.Context, tx *gorm.DB) error {
	return s.Uses(ctx, tx).Delete(&models.FileUse{}).Error
}

func DetachDevice(ctx context.Context, tx *gorm.DB, device string) error {
	return tx.WithContext(ctx).Model(&models.FileUse{}).
		Where("device_id=?", device).Update("device_id", nil).Error
}
