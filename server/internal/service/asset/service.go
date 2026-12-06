// Package asset manages workspace file assets and publishes their file revisions.
package asset

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/attachment"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/file"
	"gorm.io/gorm"
)

var (
	ErrInvalid            = errors.New("文件资产参数不合法")
	ErrStorageUnavailable = errors.New("文件存储不可用")
)

const artifact = "artifact"

type Service struct {
	DB            *gorm.DB
	Now           func() time.Time
	Files         *file.Service
	Conversations interface {
		LookupConversation(context.Context, *gorm.DB, sdk.User, string) (sdk.Conversation, error)
	}
}

func assetScope(workspaceID, id string) file.Scope {
	return file.Scope{WorkspaceID: workspaceID, Kind: models.AssetScopeKind, ID: id}
}

func (s *Service) readable(ctx context.Context, db *gorm.DB, user sdk.User) *gorm.DB {
	query := db.WithContext(ctx).Table("asset a").
		Joins("LEFT JOIN conversations c ON c.workspace_id=a.workspace_id AND c.id=a.conversation_id").
		Where("a.workspace_id=?", workspace.ID(ctx))
	if user.IsAdmin() {
		return query.Where("(a.conversation_id='' OR c.id IS NOT NULL)")
	}
	return query.Where("(a.conversation_id='' OR c.user_id=? OR c.created_by=?)", user.ID, user.ID)
}

func (s *Service) withHead(ctx context.Context, db *gorm.DB, user sdk.User) *gorm.DB {
	return s.readable(ctx, db, user).
		Select("a.*, f.filename, f.version AS current_version").
		Joins("JOIN file_use f ON f.workspace_id=a.workspace_id AND f.scope_kind=? AND f.scope_id=a.id AND f.path=?",
			models.AssetScopeKind, models.AssetContentPath).
		Where("f.file_sha256 IS NOT NULL").Where(file.CurrentVersion)
}

func (s *Service) List(ctx context.Context, user sdk.User) ([]sdk.Asset, error) {
	items := []sdk.Asset{}
	err := s.withHead(ctx, s.DB, user).Order("a.updated_at DESC,a.id DESC").Scan(&items).Error
	return items, err
}

func (s *Service) Get(ctx context.Context, user sdk.User, id string) (sdk.Asset, error) {
	var item sdk.Asset
	result := s.withHead(ctx, s.DB, user).Where("a.id=?", id).Scan(&item)
	return item, readResult(result)
}

func readResult(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return database.ErrNotFound
	}
	return nil
}

func (s *Service) writable(ctx context.Context, tx *gorm.DB, user sdk.User, id string) (models.Asset, error) {
	var item models.Asset
	query := s.readable(ctx, tx, user).Select("a.*").Where("a.id=?", id)
	if !user.IsAdmin() {
		query = query.Where("a.owner=?", user.ID)
	}
	result := query.Scan(&item)
	return item, readResult(result)
}

func (s *Service) newAsset(ctx context.Context, user sdk.User, name, filename string) (models.Asset, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		// The file name is separately retained, including when it is too long for a title.
		name = string([]rune(filename)[:min(utf8.RuneCountInString(filename), 191)])
	}
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 191 || strings.ContainsRune(name, 0) {
		return models.Asset{}, fmt.Errorf("%w: 名称最多 191 个字符", ErrInvalid)
	}
	now := s.Now().Unix()
	return models.Asset{ID: uuid.NewString(), WorkspaceID: workspace.ID(ctx), Kind: artifact, Name: name, Owner: user.ID,
		CreatedAt: now, UpdatedAt: now}, nil
}

func assetView(row models.Asset, use models.FileUse) sdk.Asset {
	return sdk.Asset{ID: row.ID, WorkspaceID: row.WorkspaceID, Kind: row.Kind, Name: row.Name,
		Owner: row.Owner, ConversationID: row.ConversationID, AttachmentID: row.AttachmentID, Filename: use.Filename,
		CurrentVersion: use.Version, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

func newUse(user sdk.User, now int64) models.FileUse {
	return models.FileUse{ID: uuid.NewString(), Path: models.AssetContentPath, CreatedBy: user.ID, CreatedAt: now}
}

// Collect pins the exact source revision and links its blob into an asset-owned version.
func (s *Service) Collect(ctx context.Context, user sdk.User, input sdk.CreateAsset) (sdk.Asset, error) {
	if input.Kind != artifact || input.ConversationID == "" || input.AttachmentID == "" {
		return sdk.Asset{}, ErrInvalid
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Asset{}, err
	}
	defer tx.Rollback()
	if _, err := s.Conversations.LookupConversation(ctx, tx, user, input.ConversationID); err != nil {
		return sdk.Asset{}, err
	}
	sourceScope := file.Scope{WorkspaceID: workspace.ID(ctx), Kind: "conversation", ID: input.ConversationID}
	var source models.FileUse
	err = sourceScope.Uses(ctx, tx).Take(&source, "id=? AND file_sha256 IS NOT NULL", input.AttachmentID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return sdk.Asset{}, database.ErrNotFound
	}
	if err != nil {
		return sdk.Asset{}, err
	}
	item, err := s.newAsset(ctx, user, input.Name, source.Filename)
	if err != nil {
		return sdk.Asset{}, err
	}
	item.ConversationID, item.AttachmentID = input.ConversationID, input.AttachmentID
	use := newUse(user, item.CreatedAt)
	if err := assetScope(item.WorkspaceID, item.ID).LinkUse(ctx, tx, &use, source); err != nil {
		return sdk.Asset{}, err
	}
	if err := tx.Create(&item).Error; err != nil {
		return sdk.Asset{}, err
	}
	return assetView(item, use), tx.Commit().Error
}

// Upload creates an artifact or appends a revision against the supplied base version.
func (s *Service) Upload(ctx context.Context, user sdk.User, id string, base int64, name, filename string, src io.Reader, maxBytes int64) (sdk.Asset, error) {
	if s.Files == nil {
		return sdk.Asset{}, ErrStorageUnavailable
	}
	filename, err := attachment.Filename(filename)
	if err != nil {
		return sdk.Asset{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	staged, digest, size, err := file.Stage(src, maxBytes)
	if err != nil {
		return sdk.Asset{}, err
	}
	defer os.Remove(staged.Name())
	defer staged.Close()
	head, err := io.ReadAll(io.LimitReader(staged, 512))
	if err != nil {
		return sdk.Asset{}, err
	}
	if _, err := staged.Seek(0, io.SeekStart); err != nil {
		return sdk.Asset{}, err
	}

	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Asset{}, err
	}
	defer tx.Rollback()
	var item models.Asset
	if id == "" {
		item, err = s.newAsset(ctx, user, name, filename)
	} else {
		item, err = s.writable(ctx, tx, user, id)
		item.UpdatedAt = s.Now().Unix()
	}
	if err != nil {
		return sdk.Asset{}, err
	}
	use := newUse(user, item.UpdatedAt)
	use.Filename, use.ContentType = filename, http.DetectContentType(head)
	if err := s.Files.PutUse(ctx, tx, assetScope(item.WorkspaceID, item.ID), &use, staged, digest, size, &base); err != nil {
		return sdk.Asset{}, err
	}
	if id == "" {
		err = tx.Create(&item).Error
	} else {
		err = tx.Model(&item).UpdateColumn("updated_at", item.UpdatedAt).Error
	}
	if err != nil {
		return sdk.Asset{}, err
	}
	return assetView(item, use), tx.Commit().Error
}

func (s *Service) Versions(ctx context.Context, user sdk.User, id string) ([]sdk.AssetVersion, error) {
	item, err := s.Get(ctx, user, id)
	if err != nil {
		return nil, err
	}
	rows := []sdk.AssetVersion{}
	err = s.DB.WithContext(ctx).Table("file_use f").Joins(database.FileUseBlobJoin).
		Select("f.id,f.version,f.filename,f.content_type,storage_file.size_bytes,storage_file.sha256,f.created_by,f.created_at").
		Where("f.workspace_id=? AND f.scope_kind=? AND f.scope_id=? AND f.path=?", item.WorkspaceID, models.AssetScopeKind, id, models.AssetContentPath).
		Order("f.version DESC").Scan(&rows).Error
	for i := range rows {
		rows[i].DownloadPath = workspace.PublicPath(item.WorkspaceID, "/api/assets/"+id+"/versions/"+strconv.FormatInt(rows[i].Version, 10)+"/content")
	}
	return rows, err
}

func (s *Service) OpenVersion(ctx context.Context, user sdk.User, id string, version int64) (models.FileUse, io.ReadCloser, int64, error) {
	item, err := s.Get(ctx, user, id)
	if err != nil {
		return models.FileUse{}, nil, 0, err
	}
	if s.Files == nil {
		return models.FileUse{}, nil, 0, ErrStorageUnavailable
	}
	use, err := assetScope(item.WorkspaceID, id).Resolve(ctx, s.DB, models.AssetContentPath, version)
	if err != nil {
		return use, nil, 0, err
	}
	stream, size, err := s.Files.OpenUse(ctx, s.DB, item.WorkspaceID, *use.FileSHA256)
	return use, stream, size, err
}

func (s *Service) Delete(ctx context.Context, user sdk.User, id string) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	item, err := s.writable(ctx, tx, user, id)
	if err != nil {
		return err
	}
	if err := assetScope(item.WorkspaceID, id).Clear(ctx, tx); err != nil {
		return err
	}
	if err := tx.Delete(&item).Error; err != nil {
		return err
	}
	return tx.Commit().Error
}

func (s *Service) ReferencesAttachment(ctx context.Context, tx *gorm.DB, conversation, id string) (bool, error) {
	var count int64
	err := tx.WithContext(ctx).Model(&models.Asset{}).
		Where("workspace_id=? AND conversation_id=? AND attachment_id=?", workspace.ID(ctx), conversation, id).
		Count(&count).Error
	return count > 0, err
}

func (s *Service) RemoveConversationAssets(ctx context.Context, tx *gorm.DB, conversation string) error {
	space := workspace.ID(ctx)
	ids := tx.Model(&models.Asset{}).Select("id").Where("workspace_id=? AND conversation_id=?", space, conversation)
	if err := file.ClearScopes(ctx, tx, space, models.AssetScopeKind, ids); err != nil {
		return err
	}
	return tx.WithContext(ctx).Where("workspace_id=? AND conversation_id=?", space, conversation).Delete(&models.Asset{}).Error
}
