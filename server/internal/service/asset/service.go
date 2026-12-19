// Package asset manages workspace assets and publishes their file revisions.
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
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/attachment"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/file"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"github.com/memory-co/agentuse/server/internal/service/router"
)

var (
	ErrInvalid            = errors.New("资产参数不合法")
	ErrStorageUnavailable = errors.New("文件存储不可用")
)

type Service struct {
	Permissions   *permission.Service
	Engine        *QueryEngine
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

func (s *Service) readable(ctx context.Context, db *gorm.DB, user sdk.User, minimum string) *gorm.DB {
	query := db.WithContext(ctx).Table("v2_asset a").
		Joins("LEFT JOIN v2_conversations ON v2_conversations.namespace=a.namespace AND v2_conversations.id=a.conversation_id").
		Where("a.namespace=? AND a.deleted_at IS NULL", workspace.ID(ctx))
	if !user.IsAdmin() {
		access := permission.Allowed(db, permission.Asset, "a", "owner", user.ID, minimum)
		if minimum != permission.Editor {
			access = clause.Or(clause.Neq{Column: "a.conversation_id", Value: ""}, access)
		}
		query = query.Where(access)
	}
	return query.Where("(a.conversation_id='' OR v2_conversations.id IS NOT NULL)")
}

func (s *Service) withHead(ctx context.Context, db *gorm.DB, user sdk.User) *gorm.DB {
	return s.readable(ctx, db, user, permission.Viewer).
		Select("a.*, f.filename, f.version AS current_version").
		Joins("JOIN v2_file_use f ON f.namespace=a.namespace AND f.scope_kind=? AND f.scope_id=a.id AND f.path=?",
			models.AssetScopeKind, models.AssetContentPath).
		Where("f.file_sha256 IS NOT NULL").Where(file.CurrentVersion)
}

func (s *Service) List(ctx context.Context, user sdk.User, filters sdk.AssetFilterGroups) ([]sdk.Asset, error) {
	if !filters.Valid() {
		return nil, ErrInvalid
	}
	query := s.withHead(ctx, s.DB, user).Scopes(router.Filter(ctx, "asset", "a"))
	if len(filters) > 0 {
		groups := make([]clause.Expression, 0, len(filters))
		for _, group := range filters {
			terms := make([]clause.Expression, 0, len(group))
			for _, c := range group {
				switch c.Field {
				case "kind", "owner":
					terms = append(terms, clause.Eq{Column: clause.Column{Table: "a", Name: c.Field}, Value: c.Value})
				case "access":
					// A collected file inherits conversation access regardless of its stored default.
					if c.Value == "conversation" {
						terms = append(terms, clause.Neq{Column: "a.conversation_id", Value: ""})
					} else {
						terms = append(terms, clause.Eq{Column: "a.conversation_id", Value: ""}, permission.AccessFilter(s.DB, permission.Asset, "a", c.Value))
					}
				}
			}
			groups = append(groups, clause.And(terms...))
		}
		query = query.Where(clause.And(clause.Or(groups...)))
	}
	items := []sdk.Asset{}
	err := query.Order("a.updated_at DESC,a.id DESC").Scan(&items).Error
	if err != nil {
		return nil, err
	}
	return items, s.decorate(ctx, user, items)
}

func (s *Service) decorate(ctx context.Context, u sdk.User, items []sdk.Asset) error {
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	grants, err := s.Permissions.ListMany(ctx, s.DB, permission.Asset, ids)
	if err != nil {
		return err
	}
	for i := range items {
		a := &items[i]
		a.AccessInfo = permission.Info(grants[a.ID], u.ID, a.Owner)
		if a.ConversationID != "" && u.ID != a.Owner {
			a.AccessRole = permission.Use
		}
	}
	return nil
}

func (s *Service) Get(ctx context.Context, user sdk.User, id string) (sdk.Asset, error) {
	var item sdk.Asset
	result := s.withHead(ctx, s.DB, user).Where("a.id=?", id).Scan(&item)
	if err := readResult(result); err != nil {
		return sdk.Asset{}, err
	}
	items := []sdk.Asset{item}
	err := s.decorate(ctx, user, items)
	return items[0], err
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
	query := s.readable(ctx, tx, user, permission.Editor).Select("a.*").Where("a.id=? AND (a.code IS NULL OR a.code<>?)", id, BuiltinCode)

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
	return models.Asset{ID: uuid.NewString(), Namespace: workspace.ID(ctx), Kind: "file", Name: name, Owner: user.ID,
		CreatedAt: now, UpdatedAt: now}, nil
}

func assetView(row models.Asset, use models.FileUse) sdk.Asset {
	var code string
	if row.Code != nil {
		code = *row.Code
	}
	return sdk.Asset{Category: row.Category, Code: code, ID: row.ID, WorkspaceID: row.Namespace, Kind: row.Kind, Name: row.Name, Description: string(row.Description),
		Owner: row.Owner, ConversationID: row.ConversationID, AttachmentID: row.AttachmentID, Filename: use.Filename,
		CurrentVersion: use.Version, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

func newUse(user sdk.User, now int64) models.FileUse {
	return models.FileUse{ID: uuid.NewString(), Path: models.AssetContentPath, CreatedBy: user.ID, CreatedAt: now}
}

// Collect pins the exact source revision and links its blob into an asset-owned version.
func (s *Service) Collect(ctx context.Context, user sdk.User, input sdk.CreateAsset) (sdk.Asset, error) {
	if input.Kind != "file" || input.ConversationID == "" || input.AttachmentID == "" {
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
	if err = router.ValidateCategory(tx, item.Namespace, "asset", input.Category); err != nil {
		return sdk.Asset{}, err
	}
	item.Category = input.Category
	item.ConversationID, item.AttachmentID = input.ConversationID, input.AttachmentID
	use := newUse(user, item.CreatedAt)
	if err := assetScope(item.Namespace, item.ID).LinkUse(ctx, tx, &use, source); err != nil {
		return sdk.Asset{}, err
	}
	if err := tx.Create(&item).Error; err != nil {
		return sdk.Asset{}, err
	}
	return s.commit(ctx, tx, user, item, use)
}

func (s *Service) commit(ctx context.Context, tx *gorm.DB, u sdk.User, item models.Asset, use models.FileUse) (sdk.Asset, error) {
	grants, err := s.Permissions.Grants(ctx, tx, permission.Asset, item.ID)
	if err != nil {
		return sdk.Asset{}, err
	}
	a := assetView(item, use)
	a.AccessInfo = permission.Info(grants, u.ID, item.Owner)
	if err := tx.Commit().Error; err != nil {
		return sdk.Asset{}, err
	}
	s.Permissions.Publish(ctx, permission.Resource{Kind: permission.Asset, ID: item.ID, Owner: item.Owner}, grants)
	return a, nil
}

// Upload creates an asset or appends a revision against the supplied base version.
func (s *Service) Upload(ctx context.Context, user sdk.User, id string, base int64, input sdk.AssetUpload, src io.Reader, maxBytes int64) (sdk.Asset, error) {
	if s.Files == nil {
		return sdk.Asset{}, ErrStorageUnavailable
	}
	filename, err := attachment.Filename(input.Filename)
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

	// Resolve the kind before inspecting an update, then recheck permission under the writer lock.
	if id != "" {
		existing, e := s.writable(ctx, s.DB, user, id)
		if e != nil {
			return sdk.Asset{}, e
		}
		input.Kind = existing.Kind
	} else {
		if input.Kind == "" {
			input.Kind = "file"
		}
	}
	meta, err := inspect(input.Kind, staged, size)
	if err != nil {
		return sdk.Asset{}, err
	}
	if _, err = staged.Seek(0, io.SeekStart); err != nil {
		return sdk.Asset{}, err
	}
	if input.Kind == "skill" {
		input.Name = meta.Name
		input.Description = meta.Description
	}
	if strings.ContainsRune(input.Description, 0) || len(input.Description) > 16384 || !utf8.ValidString(input.Description) {
		return sdk.Asset{}, ErrInvalid
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Asset{}, err
	}
	defer tx.Rollback()
	var item models.Asset
	if id == "" {
		if err = router.ValidateCategory(tx, workspace.ID(ctx), "asset", input.Category); err != nil {
			return sdk.Asset{}, err
		}
		item, err = s.newAsset(ctx, user, input.Name, filename)
		item.Category = input.Category
		item.Kind, item.Description = input.Kind, models.Text(input.Description)
		if item.Kind == "timeseries" || item.Kind == "database" {
			code := strings.TrimSpace(input.Code)
			if code == "" {
				code = item.ID
			}
			if !identifier.MatchString(code) || strings.EqualFold(code, BuiltinCode) {
				return sdk.Asset{}, fmt.Errorf("%w: 数据源标识无效或已保留", ErrInvalid)
			}
			item.Code = &code
		}
	} else {
		item, err = s.writable(ctx, tx, user, id)
		item.UpdatedAt = s.Now().Unix()
	}
	if err != nil {
		return sdk.Asset{}, err
	}
	if item.Kind == "skill" {
		if item.Name != meta.Name {
			return sdk.Asset{}, fmt.Errorf("%w: 新版本须保留 SKILL.md 中的技能名称", ErrInvalid)
		}
		item.Description = models.Text(meta.Description)
	}
	use := newUse(user, item.UpdatedAt)
	use.Filename, use.ContentType = filename, http.DetectContentType(head)
	if err := s.Files.PutUse(ctx, tx, assetScope(item.Namespace, item.ID), &use, staged, digest, size, &base); err != nil {
		return sdk.Asset{}, err
	}
	if id == "" {
		err = tx.Create(&item).Error
		if err == nil && len(input.Access) > 0 {
			err = s.Permissions.Replace(ctx, tx, user, permission.Resource{Kind: permission.Asset, ID: item.ID, Owner: item.Owner}, input.Access)
		}
	} else {
		err = tx.Model(&item).UpdateColumns(map[string]any{"updated_at": item.UpdatedAt, "description": item.Description}).Error
	}
	if err != nil {
		return sdk.Asset{}, err
	}
	return s.commit(ctx, tx, user, item, use)
}

func revisions(q *gorm.DB) *gorm.DB {
	return q.Joins("JOIN v2_file_use f ON f.namespace=a.namespace AND f.scope_kind=? AND f.scope_id=a.id AND f.path=?", models.AssetScopeKind, models.AssetContentPath).
		Joins(database.FileUseBlobJoin).Select("a.id AS asset_id,a.kind,a.code,a.name,f.id,f.version,f.filename,f.content_type,storage_file.size_bytes,storage_file.sha256,f.created_by,f.created_at")
}

func downloadPath(ctx context.Context, v sdk.AssetVersion) string {
	return workspace.PublicPath(workspace.ID(ctx), "/api/assets/"+v.AssetID+"/versions/"+strconv.FormatInt(v.Version, 10)+"/content")
}

func (s *Service) Versions(ctx context.Context, user sdk.User, id string) ([]sdk.AssetVersion, error) {
	rows := []sdk.AssetVersion{}
	err := revisions(s.readable(ctx, s.DB, user, permission.Use)).Where("a.id=?", id).Order("f.version DESC").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, database.ErrNotFound
	}
	for i := range rows {
		rows[i].DownloadPath = downloadPath(ctx, rows[i])
	}
	return rows, nil
}

func revision(ctx context.Context, q *gorm.DB, id string, version int64) (sdk.AssetVersion, error) {
	var v sdk.AssetVersion
	result := revisions(q).Where("a.id=? AND f.version=?", id, version).Scan(&v)
	if err := readResult(result); err != nil {
		return v, err
	}
	v.DownloadPath = downloadPath(ctx, v)
	return v, nil
}

func (s *Service) Version(ctx context.Context, db *gorm.DB, user sdk.User, id string, version int64) (sdk.AssetVersion, error) {
	return revision(ctx, s.readable(ctx, db, user, permission.Use), id, version)
}

// AssignedVersion permits a retired revision only through a pinned agent binding.
func (s *Service) AssignedVersion(ctx context.Context, agentVersion, id string, version int64) (sdk.AssetVersion, error) {
	q := s.DB.WithContext(ctx).Table("v2_asset a").Where("a.namespace=?", workspace.ID(ctx)).
		Joins("JOIN v2_agent_assets aa ON aa.namespace=a.namespace AND aa.asset_id=a.id AND aa.agent_version_id=? AND aa.asset_version=?", agentVersion, version)
	return revision(ctx, q, id, version)
}

func (s *Service) Open(ctx context.Context, v sdk.AssetVersion) (io.ReadCloser, int64, error) {
	if s.Files == nil {
		return nil, 0, ErrStorageUnavailable
	}
	return s.Files.OpenUse(ctx, s.DB, workspace.ID(ctx), v.SHA256)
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
	if !user.IsAdmin() && item.Owner != user.ID {
		return database.ErrNotFound
	}
	grants, err := s.Permissions.Grants(ctx, tx, permission.Asset, id)
	if err != nil {
		return err
	}
	if err = s.Permissions.DeleteAccess(ctx, tx, permission.Asset, id); err != nil {
		return err
	}
	if err := tx.Model(&item).UpdateColumn("deleted_at", s.Now().Unix()).Error; err != nil {
		return err
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	s.Permissions.Publish(ctx, permission.Resource{Kind: permission.Asset, ID: item.ID, Owner: item.Owner}, grants)
	return nil
}

func (s *Service) ReferencesAttachment(ctx context.Context, tx *gorm.DB, conversation, id string) (bool, error) {
	var count int64
	err := tx.WithContext(ctx).Model(&models.Asset{}).
		Where("namespace=? AND conversation_id=? AND attachment_id=? AND deleted_at IS NULL", workspace.ID(ctx), conversation, id).
		Count(&count).Error
	return count > 0, err
}

func (s *Service) RemoveConversationAssets(ctx context.Context, tx *gorm.DB, conversation string) error {
	space := workspace.ID(ctx)
	return tx.WithContext(ctx).Model(&models.Asset{}).Where("namespace=? AND conversation_id=? AND deleted_at IS NULL", space, conversation).UpdateColumn("deleted_at", s.Now().Unix()).Error
}

// SetCategory updates the resource itself without publishing a content revision.
func (s *Service) SetCategory(ctx context.Context, u sdk.User, id string, category string) error {
	return router.Move(ctx, s.DB, "asset", category, func(q *gorm.DB) *gorm.DB {
		if !u.IsAdmin() {
			q = q.Where("owner=?", u.ID)
		}
		return q.Where("id=? AND (code IS NULL OR code<>?)", id, BuiltinCode)
	})
}
