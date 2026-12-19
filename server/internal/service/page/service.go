// Package page owns versioned JSX dashboards and the server-side renderer.
package page

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/asset"
	"github.com/memory-co/agentuse/server/internal/service/file"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"github.com/memory-co/agentuse/server/internal/service/router"
)

var (
	ErrInvalid = errors.New("页面定义或参数无效")
	ErrDenied  = errors.New("没有页面操作权限")
	validName  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

type Service struct {
	DB          *gorm.DB
	Permissions *permission.Service
	Files       *file.Service
	Assets      *asset.Service
	Now         func() time.Time
	compiler    compiler
}

// Published revisions are visible to readers. Only editors can see drafts.
func readable(ctx context.Context, db *gorm.DB, u sdk.User) *gorm.DB {
	q := db.WithContext(ctx).Model(&models.Page{}).Where("namespace=? AND deleted_at IS NULL", workspace.ID(ctx))
	if !u.IsAdmin() {
		q = q.Where(clause.Or(
			permission.Allowed(db, permission.Page, "v2_pages", "owner", u.ID, permission.Editor),
			clause.And(clause.Gt{Column: "published", Value: 0}, permission.Allowed(db, permission.Page, "v2_pages", "owner", u.ID, permission.Viewer)),
		))
	}
	return q
}

func view(p models.Page, u sdk.User, grants []sdk.AccessGrant) sdk.Page {
	info := permission.Info(grants, u.ID, p.Owner)
	if !u.IsAdmin() && info.AccessRole != permission.Owner && info.AccessRole != permission.Editor {
		p.Version = p.Published
	}
	return sdk.Page{Category: p.Category, PagePath: "/" + url.PathEscape(p.Namespace) + "/pages/" + p.Name, ConversationID: p.ConversationID, RunID: p.RunID,
		Name: p.Name, Title: p.Title, Owner: p.Owner, AccessInfo: info, Version: p.Version, Published: p.Published, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
}

func (s *Service) load(ctx context.Context, db *gorm.DB, u sdk.User, name string) (models.Page, []sdk.AccessGrant, error) {
	var p models.Page
	if err := readable(ctx, db, u).Take(&p, "name=?", name).Error; err != nil {
		return p, nil, err
	}
	grants, err := s.Permissions.Grants(ctx, db, permission.Page, name)
	if err == nil && !u.IsAdmin() && !permission.Allows(grants, u.ID, p.Owner, permission.Viewer) {
		err = database.ErrNotFound
	}
	return p, grants, err
}

func (s *Service) Get(ctx context.Context, u sdk.User, name string) (sdk.Page, error) {
	p, grants, err := s.load(ctx, s.DB, u, name)
	if err != nil {
		return sdk.Page{}, err
	}
	return view(p, u, grants), nil
}

// Execution is populated exclusively from an authenticated run on the server.
type Execution struct {
	ConversationID, RunID string
	Assets                []sdk.AssetRef
}

func (s *Service) List(ctx context.Context, u sdk.User, name string, filters sdk.PageFilterGroups) ([]sdk.Page, error) {
	return s.list(ctx, u, name, filters, nil)
}

func (s *Service) ListForRun(ctx context.Context, u sdk.User, run Execution) ([]sdk.Page, error) {
	return s.list(ctx, u, "", nil, &run)
}

func (s *Service) list(ctx context.Context, u sdk.User, name string, filters sdk.PageFilterGroups, run *Execution) ([]sdk.Page, error) {
	if !filters.Valid() {
		return nil, ErrInvalid
	}
	q := readable(ctx, s.DB, u).Scopes(router.Filter(ctx, "page", "v2_pages"))
	if run != nil {
		if run.ConversationID == "" || run.RunID == "" {
			return nil, ErrDenied
		}
		q = q.Where("owner=? AND conversation_id=?", u.ID, run.ConversationID)
	}
	if name != "" {
		q = q.Where("name=?", name)
	}
	if len(filters) > 0 {
		groups := make([]clause.Expression, 0, len(filters))
		for _, group := range filters {
			terms := make([]clause.Expression, 0, len(group))
			for _, c := range group {
				switch c.Field {
				case "access":
					terms = append(terms, permission.AccessFilter(s.DB, permission.Page, "v2_pages", c.Value))
				case "owner":
					terms = append(terms, clause.Eq{Column: c.Field, Value: c.Value})
				case "status":
					// A draft saved after publishing leaves the live page published.
					if c.Value == "published" {
						terms = append(terms, clause.Gt{Column: "published", Value: 0})
					} else {
						terms = append(terms, clause.Eq{Column: "published", Value: 0})
					}
				}
			}
			groups = append(groups, clause.And(terms...))
		}
		q = q.Where(clause.And(clause.Or(groups...)))
	}
	var rows []models.Page
	if err := q.Order("updated_at DESC,name").Find(&rows).Error; err != nil {
		return nil, err
	}
	names := make([]string, len(rows))
	for i := range rows {
		names[i] = rows[i].Name
	}
	access, err := s.Permissions.ListMany(ctx, s.DB, permission.Page, names)
	if err != nil {
		return nil, err
	}
	out := []sdk.Page{}
	for _, row := range rows {
		out = append(out, view(row, u, access[row.Name]))
	}
	return out, nil
}

func scope(p models.Page) file.Scope {
	return file.Scope{WorkspaceID: p.Namespace, Kind: "page", ID: p.ID}
}

func publish(tx *gorm.DB, p *models.Page, v int64) error {
	if v <= 0 || v > p.Version {
		return ErrInvalid
	}
	p.Published = v
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.PagePublication{PageID: p.ID, Version: v}).Error
}

func (s *Service) Save(ctx context.Context, u sdk.User, in sdk.PageInput, meta *database.ResourceWrite) (sdk.Page, error) {
	return s.save(ctx, u, in, meta, nil)
}

func (s *Service) SaveForRun(ctx context.Context, u sdk.User, in sdk.PageInput, run Execution) (sdk.Page, error) {
	if run.ConversationID == "" || run.RunID == "" || len(in.Assets) != 0 || (in.BaseVersion != 0 && in.Access != nil) {
		return sdk.Page{}, ErrDenied
	}
	// A run may share a new publication for viewing. A run cannot
	// delegate source or edit access, or change grants on an existing page.
	for _, grant := range in.Access {
		if grant.Role != permission.Viewer {
			return sdk.Page{}, ErrDenied
		}
	}
	// Evaluate under the same restrictions as a preview, before taking a write lock.
	// Persist only queried data sources, never unrelated files or skills.
	used := map[string]int64{}
	_, err := s.render(ctx, u, sdk.RenderRequest{Source: in.Source, Assets: run.Assets}, run.allowed(), used)
	if err != nil {
		return sdk.Page{}, err
	}
	for _, ref := range run.Assets {
		if used[ref.AssetID] == ref.AssetVersion {
			in.Assets = append(in.Assets, ref)
		}
	}
	return s.save(ctx, u, in, nil, &run)
}

func (r Execution) allowed() map[string]int64 {
	pins := map[string]int64{}
	for _, ref := range r.Assets {
		pins[ref.AssetID] = ref.AssetVersion
	}
	return pins
}

func (s *Service) RenderForRun(ctx context.Context, u sdk.User, req sdk.RenderRequest, run Execution) (sdk.PageRender, error) {
	if req.Source == "" || req.Name != "" || run.ConversationID == "" || run.RunID == "" {
		return sdk.PageRender{}, ErrDenied
	}
	req.Assets = run.Assets
	return s.Render(ctx, u, req, run.allowed())
}

func (s *Service) save(ctx context.Context, u sdk.User, in sdk.PageInput, meta *database.ResourceWrite, run *Execution) (sdk.Page, error) {
	in.Title = strings.TrimSpace(in.Title)
	if !validName.MatchString(in.Name) || strings.HasPrefix(in.Name, "x-") || in.Name == "render" || in.Title == "" || utf8.RuneCountInString(in.Title) > 191 || len(in.Assets) > 32 || strings.ContainsRune(in.Title, 0) {
		return sdk.Page{}, ErrInvalid
	}
	if _, err := s.compiler.compile(in.Source); err != nil {
		return sdk.Page{}, err
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Page{}, err
	}
	defer tx.Rollback()
	now := s.Now().Unix()
	p := models.Page{ID: uuid.NewString(), Name: in.Name, Namespace: workspace.ID(ctx), CreatedAt: now, Owner: u.ID}
	if run != nil {
		p.ConversationID, p.RunID = run.ConversationID, run.RunID
	}
	var previous []sdk.AccessGrant
	if in.BaseVersion != 0 {
		p, previous, err = s.load(ctx, tx, u, in.Name)
		if err != nil {
			return sdk.Page{}, err
		}
		if !u.IsAdmin() && !permission.Allows(previous, u.ID, p.Owner, permission.Editor) {
			return sdk.Page{}, ErrDenied
		}
		if run != nil && (p.Owner != u.ID || p.ConversationID != run.ConversationID) {
			return sdk.Page{}, ErrDenied
		}
	} else {
		var count int64
		if err = router.ValidateCategory(tx, p.Namespace, "page", in.Category); err != nil {
			return sdk.Page{}, err
		}
		p.Category = in.Category
		if err = tx.Model(&models.Page{}).Where("namespace=? AND name=?", p.Namespace, p.Name).Count(&count).Error; err != nil {
			return sdk.Page{}, err
		}
		if count > 0 {
			return sdk.Page{}, database.ErrResourceConflict
		}
	}
	r := permission.Resource{Kind: permission.Page, ID: p.Name, Owner: p.Owner}
	grants := previous
	if in.Access != nil {
		if err = s.Permissions.Replace(ctx, tx, u, r, in.Access); err != nil {
			return sdk.Page{}, err
		}
		grants = in.Access
	}
	p.Title, p.UpdatedAt = in.Title, now
	use := models.FileUse{ID: uuid.NewString(), Path: "index.jsx", Filename: "index.jsx", ContentType: "text/jsx", CreatedBy: u.ID, CreatedAt: now}
	if err = s.Files.PutUse(ctx, tx, scope(p), &use, strings.NewReader(in.Source), fmt.Sprintf("%x", sha256.Sum256([]byte(in.Source))), int64(len(in.Source)), &in.BaseVersion); err != nil {
		return sdk.Page{}, err
	}
	p.Version = use.Version
	seen := map[string]bool{}
	for _, ref := range in.Assets {
		if seen[ref.AssetID] {
			return sdk.Page{}, ErrInvalid
		}
		seen[ref.AssetID] = true
		v, e := s.Assets.Version(ctx, tx, u, ref.AssetID, ref.AssetVersion)
		if e != nil {
			return sdk.Page{}, e
		}
		if v.Kind != "database" && v.Kind != "timeseries" {
			return sdk.Page{}, ErrInvalid
		}
		if err = tx.Create(&models.PageAsset{PageID: p.ID, Version: p.Version, AssetID: ref.AssetID, AssetVersion: ref.AssetVersion}).Error; err != nil {
			return sdk.Page{}, err
		}
	}
	if in.Publish {
		if err = publish(tx, &p, p.Version); err != nil {
			return sdk.Page{}, err
		}
	}
	if err = tx.Save(&p).Error; err != nil {
		return sdk.Page{}, err
	}
	if err = meta.Save(tx, p.Namespace, "pages", p.Name); err != nil {
		return sdk.Page{}, err
	}
	if err = tx.Commit().Error; err != nil {
		return sdk.Page{}, err
	}
	s.Permissions.Publish(ctx, r, previous, grants)
	return view(p, u, grants), nil
}

func (s *Service) Change(ctx context.Context, u sdk.User, name string, rev sdk.PageRevision, remove bool) (sdk.Page, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Page{}, err
	}
	defer tx.Rollback()
	p, grants, err := s.load(ctx, tx, u, name)
	if err != nil {
		return sdk.Page{}, err
	}
	r := permission.Resource{Kind: permission.Page, ID: p.Name, Owner: p.Owner}
	if !r.Manage(u) && (remove || !permission.Allows(grants, u.ID, p.Owner, permission.Editor)) {
		return sdk.Page{}, ErrDenied
	}
	now := s.Now().Unix()
	p.UpdatedAt = now
	if remove {
		p.DeletedAt = &now
		if err = s.Permissions.DeleteAccess(ctx, tx, permission.Page, p.Name); err != nil {
			return sdk.Page{}, err
		}
	} else {
		if rev.BaseVersion != p.Version {
			return sdk.Page{}, file.ErrVersionConflict
		}
		if err = publish(tx, &p, rev.Version); err != nil {
			return sdk.Page{}, err
		}
	}
	if err = tx.Save(&p).Error; err != nil {
		return sdk.Page{}, err
	}
	if err = tx.Commit().Error; err != nil {
		return sdk.Page{}, err
	}
	s.Permissions.Publish(ctx, r, grants)
	return view(p, u, grants), nil
}

func (s *Service) Versions(ctx context.Context, u sdk.User, name string) ([]sdk.PageVersion, error) {
	p, grants, err := s.load(ctx, s.DB, u, name)
	if err != nil {
		return nil, err
	}
	q := scope(p).Uses(ctx, s.DB)
	if !u.IsAdmin() && !permission.Allows(grants, u.ID, p.Owner, permission.Editor) {
		q = q.Where("version IN (?)", s.DB.Model(&models.PagePublication{}).Select("version").Where("page_id=?", p.ID))
	}
	out := []sdk.PageVersion{}
	err = q.Select("version,created_at,created_by").Order("version DESC").Scan(&out).Error
	return out, err
}

// Render resolves the active publication by default. Editing explicitly asks
// for the head and a viewer may only select revisions that were published.
func (s *Service) Source(ctx context.Context, u sdk.User, name string, v int64, head bool) (sdk.PageSource, error) {
	var out sdk.PageSource
	p, grants, err := s.load(ctx, s.DB, u, name)
	if err != nil {
		return out, err
	}
	if head && !u.IsAdmin() && !permission.Allows(grants, u.ID, p.Owner, permission.Use) {
		return out, ErrDenied
	}
	manage := u.IsAdmin() || permission.Allows(grants, u.ID, p.Owner, permission.Editor)
	if v == 0 {
		v = p.Published
		if head && manage {
			v = p.Version
		}
	}
	if (!manage || !head) && v != p.Published {
		var pub models.PagePublication
		if err := s.DB.WithContext(ctx).Take(&pub, "page_id=? AND version=?", p.ID, v).Error; err != nil {
			return out, err
		}
	}
	var use models.FileUse
	if err := scope(p).Uses(ctx, s.DB).Take(&use, "version=? AND file_sha256 IS NOT NULL", v).Error; err != nil {
		return out, err
	}
	stream, _, err := s.Files.OpenUse(ctx, s.DB, p.Namespace, *use.FileSHA256)
	if err != nil {
		return out, err
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, MaxSource+1))
	if err != nil {
		return out, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != *use.FileSHA256 {
		return out, ErrInvalid
	}
	out.Source, out.Version, out.Assets = string(data), v, []sdk.AssetRef{}
	err = s.DB.WithContext(ctx).Model(&models.PageAsset{}).Where("page_id=? AND version=?", p.ID, v).Order("asset_id").Scan(&out.Assets).Error
	return out, err
}

// SetCategory updates the resource itself without publishing a content revision.
func (s *Service) SetCategory(ctx context.Context, u sdk.User, id string, category string) error {
	return router.Move(ctx, s.DB, "page", category, func(q *gorm.DB) *gorm.DB {
		if !u.IsAdmin() {
			q = q.Where("owner=?", u.ID)
		}
		return q.Where("name=?", id)
	})
}
