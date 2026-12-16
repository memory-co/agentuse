package file

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/memory-co/agentuse/internal/attachment"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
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

const blobPrefix = "blobs/workspaces/"

func blobKey(workspaceID, digest string) (string, error) {
	if _, err := Key(workspaceID, "_"); err != nil || !validDigest(digest) {
		return "", fmt.Errorf("invalid workspace or file digest")
	}
	return blobPrefix + workspaceID + "/sha256/" + digest[:2] + "/" + digest, nil
}

func (s *Service) storedKey(blob models.File) (string, error) {
	key, err := blobKey(blob.WorkspaceID, blob.SHA256)
	if err != nil {
		return "", err
	}
	kind, address := s.backend.Location(key)
	if kind != blob.StorageBackend || address != string(blob.StoragePath) {
		return "", fmt.Errorf("file storage location does not match the configured backend")
	}
	return key, nil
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
func (s *Service) PutUse(ctx context.Context, tx *gorm.DB, scope Scope, use *models.FileUse, src io.ReadSeeker, digest string, size int64, expected *int64) error {
	if src == nil {
		return errors.New("missing file content")
	}
	return s.putUse(ctx, tx, scope, use, src, digest, size, expected)
}

// PrepareVerifiedUse uploads a large immutable object outside the shared writer
// lock. The returned function must run inside the caller's writer transaction.
// A failed or abandoned publication is covered by normal orphan collection.
func (s *Service) PrepareVerifiedUse(ctx context.Context, scope Scope, use models.FileUse, src io.ReadSeeker, digest string, size int64) (func(*gorm.DB) error, error) {
	key, err := blobKey(scope.WorkspaceID, digest)
	if err != nil {
		return nil, err
	}
	if err = s.backend.Put(ctx, key, src, size, true); err != nil && !errors.Is(err, ErrExists) {
		return nil, err
	}
	if err = s.verifyBlob(ctx, key, digest, size); err != nil {
		return nil, err
	}
	return func(tx *gorm.DB) error {
		// GC may have removed an unreferenced upload before we acquired the lock.
		// Check range support and the stored size while GC is excluded.
		probe, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		reader, stored, err := s.backend.GetRange(probe, key, 0, 1)
		if err != nil {
			return err
		}
		defer reader.Close()
		var first [1]byte
		if _, err = io.ReadFull(reader, first[:]); err != nil {
			return err
		}
		if stored != size {
			return ErrRange
		}
		zero := int64(0)
		return s.putUse(ctx, tx, scope, &use, nil, digest, size, &zero)
	}, nil
}

func (s *Service) putUse(ctx context.Context, tx *gorm.DB, scope Scope, use *models.FileUse, src io.ReadSeeker, digest string, size int64, expected *int64) error {
	key, err := blobKey(scope.WorkspaceID, digest)
	if err != nil {
		return err
	}
	if _, err := nextVersion(ctx, tx, scope, use, expected); err != nil {
		return err
	}

	var blob models.File
	err = tx.WithContext(ctx).Take(&blob, "workspace_id=? AND sha256=?", scope.WorkspaceID, digest).Error
	newBlob := errors.Is(err, gorm.ErrRecordNotFound)
	if newBlob {
		kind, address := s.backend.Location(key)
		blob = models.File{WorkspaceID: scope.WorkspaceID, SHA256: digest, SizeBytes: size, StorageBackend: kind, StoragePath: models.Text(address)}
	} else {
		if err != nil {
			return err
		}
		if blob.SizeBytes != size {
			return fmt.Errorf("stored file size differs")
		}
		if _, err := s.storedKey(blob); err != nil {
			return err
		}
	}

	if src != nil {
		if err := s.publishBlob(ctx, key, src, digest, size); err != nil {
			return err
		}
	}
	if newBlob {
		if err := tx.WithContext(ctx).Create(&blob).Error; err != nil {
			return err
		}
	}
	use.FileSHA256 = &digest
	return tx.WithContext(ctx).Create(use).Error
}

// LinkUse records a revision for already stored bytes within the same workspace.
// Like PutUse, it runs under the shared writer lock.
func (s Scope) LinkUse(ctx context.Context, tx *gorm.DB, use *models.FileUse, source models.FileUse) error {
	if source.WorkspaceID != s.WorkspaceID || source.FileSHA256 == nil {
		return database.ErrNotFound
	}
	if _, err := nextVersion(ctx, tx, s, use, nil); err != nil {
		return err
	}
	use.FileSHA256, use.Filename, use.ContentType = source.FileSHA256, source.Filename, source.ContentType
	return tx.WithContext(ctx).Create(use).Error
}

func (s *Service) publishBlob(ctx context.Context, key string, src io.ReadSeeker, digest string, size int64) error {
	err := s.backend.Put(ctx, key, src, size, true)
	if !errors.Is(err, ErrExists) {
		return err
	}
	return s.verifyBlob(ctx, key, digest, size)
}

func (s *Service) verifyBlob(ctx context.Context, key, digest string, size int64) error {
	stream, storedSize, err := s.backend.Get(ctx, key)
	if err != nil {
		return err
	}
	defer stream.Close()
	if storedSize != size {
		return fmt.Errorf("stored file size differs")
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, stream); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != digest {
		return fmt.Errorf("stored file failed integrity check")
	}
	return nil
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

func (s *Service) OpenUse(ctx context.Context, db *gorm.DB, workspaceID, digest string) (io.ReadCloser, int64, error) {
	var blob models.File
	err := db.WithContext(ctx).Take(&blob, "workspace_id=? AND sha256=?", workspaceID, digest).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, 0, database.ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	return s.OpenBlob(ctx, blob)
}

// OpenBlob reads an immutable blob identified in an earlier database snapshot.
func (s *Service) OpenBlob(ctx context.Context, blob models.File) (io.ReadCloser, int64, error) {
	key, err := s.storedKey(blob)
	if err != nil {
		return nil, 0, err
	}
	stream, size, err := s.backend.Get(ctx, key)
	return checkStoredSize(stream, size, blob.SizeBytes, err)
}

func checkStoredSize(stream io.ReadCloser, size, expected int64, err error) (io.ReadCloser, int64, error) {
	if err == nil && expected != size {
		stream.Close()
		return nil, 0, fmt.Errorf("stored file size differs")
	}
	return stream, size, err
}

// UsedBytes counts each retained revision against the owning file tree's quota.
func (s Scope) UsedBytes(ctx context.Context, db *gorm.DB) (int64, error) {
	var used int64
	err := db.WithContext(ctx).Table("file_use f").Joins(database.FileUseBlobJoin).
		Where("f.workspace_id=? AND f.scope_kind=? AND f.scope_id=?", s.WorkspaceID, s.Kind, s.ID).
		Select("COALESCE(SUM(storage_file.size_bytes),0)").Scan(&used).Error
	return used, err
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

// ClearScopes releases file revisions for the selected scope IDs in a workspace.
func ClearScopes(ctx context.Context, tx *gorm.DB, workspaceID, kind string, ids *gorm.DB) error {
	return tx.WithContext(ctx).Where("workspace_id=? AND scope_kind=? AND scope_id IN (?)", workspaceID, kind, ids).
		Delete(&models.FileUse{}).Error
}

// RestoreContent republishes verified bytes without changing any file_use
// reference.
// The caller holds the writer lock.
func (s *Service) RestoreContent(ctx context.Context, tx *gorm.DB, workspaceID, digest string, src io.ReadSeeker, size int64) error {
	var blob models.File
	if err := tx.WithContext(ctx).Take(&blob, "workspace_id=? AND sha256=?", workspaceID, digest).Error; err != nil {
		return err
	}
	if blob.SizeBytes != size {
		return fmt.Errorf("stored file size differs")
	}
	key, err := s.storedKey(blob)
	if err != nil {
		return err
	}
	return s.publishBlob(ctx, key, src, digest, size)
}
