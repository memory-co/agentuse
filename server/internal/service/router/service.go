// Package router owns namespace web routes and the category registry.
package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

type Service struct {
	DB  *gorm.DB
	Now func() time.Time
}

type module struct {
	id, menu, path string
	categories     bool
}

// Defaults also reserve their paths permanently, even after a rename.
var modules = []module{
	{"explorer", "explore", "explorer", false},
	{"item", "items", workspace.DefaultItemCode, true},
	{"agent", "agents", "agents", true},
	// The node menu contains Client registrations. Their API and saved
	// views use "device", and only registrations belong to categories.
	{"device", "node", "node", true},
	{"model", "models", "models", false},
	{"asset", "assets", "assets", true},
	{"page", "pages", "pages", true},
}

func lookup(id string) (module, bool) {
	for _, m := range modules {
		if m.id == id {
			return m, true
		}
	}
	return module{}, false
}

func SupportsCategory(id string) bool {
	m, ok := lookup(id)
	return ok && m.categories
}

func reserved(path string) bool {
	if path == "issues" || path == "routers" || path == "decisions" {
		return true
	}
	for _, m := range modules {
		if path == m.id || path == m.menu || path == m.path {
			return true
		}
	}
	return false
}

// Load all namespaces in one query when building the namespace list.
func ListIn(tx *gorm.DB, ids ...string) (map[string][]sdk.Route, error) {
	result := make(map[string][]sdk.Route, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var rows []models.Router
	if err := tx.Where("namespace IN ?", ids).Order("module,category").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, id := range ids {
		for _, m := range modules {
			result[id] = append(result[id], sdk.Route{RouteDefinition: sdk.RouteDefinition{Module: m.id, Path: m.path}, SupportsCategory: m.categories})
		}
	}
	for _, row := range rows {
		m, ok := lookup(row.Module)
		if !ok {
			return nil, fmt.Errorf("unknown module %q", row.Module)
		}
		r := sdk.Route{RouteDefinition: sdk.RouteDefinition{Module: m.id, Category: row.Category, Name: row.Name, Icon: row.Icon}, SupportsCategory: m.categories}
		if row.Path != nil {
			r.Path = *row.Path
		}
		if err := json.Unmarshal([]byte(row.Aliases), &r.Aliases); err != nil {
			return nil, err
		}
		if row.Category == "" {
			result[row.Namespace][slices.Index(modules, m)] = r
		} else {
			result[row.Namespace] = append(result[row.Namespace], r)
		}
	}
	for _, id := range ids {
		for i, m := range modules {
			r := &result[id][i]
			paths := []string{m.path, m.menu}
			if m.id != "device" {
				paths = append(paths, m.id)
			}
			if m.id == "item" {
				paths = append(paths, "issues")
			}
			for _, path := range paths {
				if path != r.Path && !slices.Contains(r.Aliases, path) {
					r.Aliases = append(r.Aliases, path)
				}
			}
		}
	}
	return result, nil
}

func (s *Service) List(ctx context.Context, id string) ([]sdk.Route, error) {
	all, err := ListIn(s.DB.WithContext(ctx), id)
	return all[id], err
}

func (s *Service) Resolve(ctx context.Context, id, path string) (sdk.Route, bool) {
	if path == "" {
		return sdk.Route{}, false
	}
	routes, err := s.List(ctx, id)
	if err != nil {
		return sdk.Route{}, false
	}
	for _, r := range routes {
		if r.Path == path || slices.Contains(r.Aliases, path) {
			return r, true
		}
	}
	return sdk.Route{}, false
}

func validate(input *sdk.RouteDefinition) error {
	m, ok := lookup(input.Module)
	if !ok {
		return errors.New("未知模块")
	}
	input.Name = strings.TrimSpace(input.Name)
	if !utf8.ValidString(input.Name) || utf8.RuneCountInString(input.Name) > 40 || strings.IndexFunc(input.Name, unicode.IsControl) >= 0 {
		return errors.New("名称最多 40 个可显示字符")
	}
	if input.Icon != "" && !workspace.ValidItemIcon(input.Icon) {
		return errors.New("图标无效")
	}
	if input.Category != "" {
		if !m.categories {
			return errors.New("此模块不支持分类")
		}
		if !workspace.ValidCategory(input.Category) || input.Name == "" {
			return errors.New("请填写分类名称和有效的分类标识")
		}
		if input.Path == "" {
			return nil
		}
	} else {
		if input.Path == "" {
			input.Path = m.path
		}
		if input.Path == m.path || (input.Path == m.id && m.id != "device") || input.Path == m.menu {
			return nil
		}
	}
	if reserved(input.Path) || !workspace.ValidItemCode(input.Path) {
		return errors.New("路径无效或与系统路径冲突")
	}
	return nil
}

// ApplyIn only updates the submitted keys. The caller holds the namespace
// lock so concurrent edits cannot steal a historical path.
func ApplyIn(tx *gorm.DB, id string, inputs []sdk.RouteDefinition, now int64) ([]sdk.Route, error) {
	all, err := ListIn(tx, id)
	if err != nil {
		return nil, err
	}
	type key struct{ module, category string }
	current := map[key]sdk.Route{}
	paths := map[string]key{}
	for _, r := range all[id] {
		k := key{r.Module, r.Category}
		current[k] = r
		if r.Path != "" {
			paths[r.Path] = k
		}
		for _, a := range r.Aliases {
			paths[a] = k
		}
	}
	seen := map[key]bool{}
	for _, input := range inputs {
		if err := validate(&input); err != nil {
			return nil, err
		}
		k := key{input.Module, input.Category}
		if seen[k] {
			return nil, errors.New("重复的模块或分类")
		}
		seen[k] = true
		row := models.Router{Namespace: id, Module: k.module, Category: k.category, Name: input.Name, Icon: input.Icon, CreatedAt: now, UpdatedAt: now}
		if input.Path != "" {
			if owner, ok := paths[input.Path]; ok && owner != k {
				return nil, fmt.Errorf("路径 %s 已被使用或保留为历史路径", input.Path)
			}
			row.Path = &input.Path
			paths[input.Path] = k
		}
		old := current[k]
		aliases := []string{}
		for _, a := range append(old.Aliases, old.Path) {
			if a != "" && a != input.Path && !reserved(a) && !slices.Contains(aliases, a) {
				aliases = append(aliases, a)
			}
		}
		raw, err := json.Marshal(aliases)
		if err != nil {
			return nil, err
		}
		row.Aliases = models.JSON(raw)
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "namespace"}, {Name: "module"}, {Name: "category"}},
			DoUpdates: clause.AssignmentColumns([]string{"path", "name", "icon", "aliases", "updated_at"}),
		}).Create(&row).Error; err != nil {
			return nil, err
		}
	}
	all, err = ListIn(tx, id)
	return all[id], err
}

func (s *Service) change(ctx context.Context, actor string, f func(*gorm.DB, string) error) error {
	ns := workspace.ID(ctx)
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var space models.Namespace
	if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&space, "id=?", ns).Error; err != nil {
		return database.RecordError(err)
	}
	var member models.NamespaceMember
	if err = tx.Take(&member, "namespace=? AND user_id=? AND role=?", ns, actor, sdk.RoleAdmin).Error; err != nil {
		return database.RecordError(err)
	}
	if err = f(tx, ns); err != nil {
		return err
	}
	return tx.Commit().Error
}

func (s *Service) Update(ctx context.Context, actor string, changes []sdk.RouteDefinition) ([]sdk.Route, error) {
	if len(changes) == 0 {
		return nil, errors.New("请提供需要保存的路由")
	}
	var result []sdk.Route
	err := s.change(ctx, actor, func(tx *gorm.DB, id string) error {
		var err error
		result, err = ApplyIn(tx, id, changes, s.Now().Unix())
		return err
	})
	return result, err
}

// ValidateCategory runs inside the resource write transaction. A shared lock
// prevents removal between validation and commit.
func ValidateCategory(tx *gorm.DB, ns, moduleID, category string) error {
	if category == "" {
		return nil
	}
	m, ok := lookup(moduleID)
	if !ok || !m.categories || !workspace.ValidCategory(category) {
		return ErrCategory
	}
	var r models.Router
	err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Take(&r, "namespace=? AND module=? AND category=?", ns, moduleID, category).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrCategory
	}
	return err
}

var ErrCategory = errors.New("该分类未在当前空间和模块中注册")
var ErrInUse = errors.New("请先移出分类下的资源并删除相关视图")

func (s *Service) Delete(ctx context.Context, actor, mod, category string) error {
	if category == "" {
		return errors.New("不能删除模块")
	}
	return s.change(ctx, actor, func(tx *gorm.DB, ns string) error {
		var row models.Router
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row, "namespace=? AND module=? AND category=?", ns, mod, category).Error; err != nil {
			return database.RecordError(err)
		}
		q, err := resources(tx, ns, mod)
		if err != nil {
			return err
		}
		q = q.Where("category=?", category)
		checks := []*gorm.DB{q, tx.Model(&models.View{}).Where("namespace=? AND kind=? AND category=?", ns, mod, category)}
		if mod == "device" {
			checks = append(checks, tx.Model(&models.NodePending{}).Where("namespace=? AND category=?", ns, category))
		}
		for _, q := range checks {
			var found int
			if err := q.Select("1").Limit(1).Scan(&found).Error; err != nil {
				return err
			}
			if found != 0 {
				return ErrInUse
			}
		}
		return tx.Delete(&row).Error
	})
}

type MenuModule struct{ ID, Module, DefaultPath string }

func MenuModules() []MenuModule {
	result := make([]MenuModule, 0, len(modules))
	for _, m := range modules {
		result = append(result, MenuModule{m.menu, m.id, m.path})
	}
	return result
}

type filterKey string

func WithCategory(ctx context.Context, moduleID, category string) context.Context {
	return context.WithValue(ctx, filterKey(moduleID), category)
}

func Category(ctx context.Context, moduleID string) string {
	category, _ := ctx.Value(filterKey(moduleID)).(string)
	return category
}

// Filter is independent of view predicates and applies before pagination.
func Filter(ctx context.Context, moduleID, table string) func(*gorm.DB) *gorm.DB {
	return func(q *gorm.DB) *gorm.DB {
		if c := Category(ctx, moduleID); c != "" {
			return q.Where(clause.Eq{Column: clause.Column{Table: table, Name: "category"}, Value: c})
		}
		return q
	}
}

// resources defines the live rows counted for both reassignment and removal.
func resources(tx *gorm.DB, ns, mod string) (*gorm.DB, error) {
	q := tx.Where("namespace=?", ns)
	switch mod {
	case "device":
		return q.Model(&models.Node{}), nil
	case "item":
		q = q.Model(&models.Item{})
	case "agent":
		q = q.Model(&models.Agent{})
	case "asset":
		q = q.Model(&models.Asset{})
	case "page":
		q = q.Model(&models.Page{})
	default:
		return nil, ErrCategory
	}
	return q.Where("deleted_at IS NULL"), nil
}

// Move changes only the category. The caller scopes the query to a single
// resource that the actor may edit. Lock it so an unchanged value also succeeds.
func Move(ctx context.Context, db *gorm.DB, moduleID, category string, target func(*gorm.DB) *gorm.DB) error {
	tx, err := database.Begin(ctx, db)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ns := workspace.ID(ctx)
	if err = ValidateCategory(tx, ns, moduleID, category); err != nil {
		return err
	}
	q, err := resources(tx, ns, moduleID)
	if err != nil {
		return err
	}
	q = target(q).Session(&gorm.Session{})
	var found int
	lock := clause.Locking{Strength: "UPDATE"}
	err = q.Clauses(lock).Select("1").Take(&found).Error
	if moduleID == "device" && errors.Is(err, gorm.ErrRecordNotFound) {
		q = target(tx.Model(&models.NodePending{}).Where("namespace=?", ns)).Session(&gorm.Session{})
		err = q.Clauses(lock).Select("1").Take(&found).Error
	}
	if err != nil {
		return database.RecordError(err)
	}
	if err = q.UpdateColumn("category", category).Error; err != nil {
		return err
	}
	return tx.Commit().Error
}
