package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

var ErrConflict = errors.New("agent version has changed")

// agent id 全局唯一，建好后不能改。
var agentIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func cleanAgentName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("agent 名字必填")
	}
	if utf8.RuneCountInString(name) > 64 {
		return "", errors.New("agent 名字最长 64 个字")
	}
	return name, nil
}

func agentWriteErr(err error, id string) error {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return fmt.Errorf("agent id %q 已被占用", id)
	}
	return err
}

// CreateAgent is the internal convenience form for a version-one configuration.
func (s *Service) CreateAgent(ctx context.Context, user, id, name, device, harness, description string) (agentuse.Agent, error) {
	runtime := agentuse.AgentRuntime{DeviceID: device, Harness: harness}
	return s.CreateConfiguredAgent(ctx, user, id, agentuse.AgentVisibilityPrivate, agentuse.AgentConfig{Name: name, Manager: runtime, Executors: []agentuse.AgentRuntime{runtime}, Description: description})
}

func (s *Service) validateAgentConfig(ctx context.Context, tx *gorm.DB, user, id string, c *agentuse.AgentConfig) error {
	var err error
	c.Name, err = cleanAgentName(c.Name)
	if err != nil {
		return err
	}
	if err = s.validateRuntime(ctx, tx, user, &c.Manager); err != nil {
		return fmt.Errorf("manager: %w", err)
	}
	if len(c.Executors) == 0 || len(c.Executors) > 64 {
		return fmt.Errorf("configure 1 to 64 executors")
	}
	c.Executors = append([]agentuse.AgentRuntime(nil), c.Executors...)
	seen := map[agentuse.AgentRuntime]bool{}
	for i := range c.Executors {
		runtime := &c.Executors[i]
		if err = s.validateRuntime(ctx, tx, user, runtime); err != nil {
			return fmt.Errorf("executor %d: %w", i+1, err)
		}
		if seen[*runtime] {
			return fmt.Errorf("duplicate executor %d", i+1)
		}
		seen[*runtime] = true
	}
	var count int64
	if err = database.CurrentAgents(ctx, tx).Where("a.user_id=? AND a.id<>? AND v.name=?", user, id, c.Name).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("已经有叫 %q 的 agent", c.Name)
	}
	if c.Assets == nil {
		c.Assets = []agentuse.AssetRef{}
	}
	if len(c.Assets) > 64 {
		return fmt.Errorf("too many assets (maximum 64)")
	}
	names, ids := map[string]bool{}, map[string]bool{}
	for _, ref := range c.Assets {
		v, e := s.Assets.Version(ctx, tx, agentuse.User{ID: user}, ref.AssetID, ref.AssetVersion)
		if e != nil {
			return e
		}
		key := strings.ToLower(v.Name)
		if ids[ref.AssetID] || (v.Kind == "skill" && names[key]) {
			return fmt.Errorf("duplicate asset or native skill name %q", v.Name)
		}
		if v.Kind == "skill" {
			names[key] = true
		}
		ids[ref.AssetID] = true
	}
	return nil
}

func (s *Service) validateRuntime(ctx context.Context, tx *gorm.DB, user string, runtime *agentuse.AgentRuntime) error {
	runtime.DeviceID = strings.TrimSpace(runtime.DeviceID)
	runtime.Harness = strings.TrimSpace(runtime.Harness)
	runtime.Model = strings.TrimSpace(runtime.Model)
	return s.DeviceService.CheckRuntime(ctx, tx, user, runtime.DeviceID, runtime.Harness)
}

func (s *Service) writeAgentVersion(ctx context.Context, tx *gorm.DB, v agentuse.AgentVersion) error {
	manager, err := json.Marshal(v.Manager)
	if err != nil {
		return err
	}
	executors, err := json.Marshal(v.Executors)
	if err != nil {
		return err
	}
	err = tx.Create(&models.AgentVersion{
		WorkspaceID: workspace.ID(ctx), ID: v.ID, AgentID: v.AgentID, Version: int64(v.Version), Name: models.Text(v.Name), Description: models.Text(v.Description),
		Manager: models.Text(manager), Executors: models.Text(executors), Instructions: models.Text(v.Instructions), CreatedAt: v.CreatedAt,
	}).Error
	if err != nil {
		return err
	}
	if len(v.Assets) == 0 {
		return nil
	}
	refs := make([]models.AgentAsset, len(v.Assets))
	for i, ref := range v.Assets {
		refs[i] = models.AgentAsset{WorkspaceID: workspace.ID(ctx), AgentVersionID: v.ID, AssetID: ref.AssetID, AssetVersion: ref.AssetVersion, Position: int64(i)}
	}
	return tx.Create(&refs).Error
}

func projection(id, user string, visibility agentuse.AgentVisibility, created, updated int64, v agentuse.AgentVersion) agentuse.Agent {
	return agentuse.Agent{WorkspaceID: v.WorkspaceID, ID: id, UserID: user, Visibility: visibility, CurrentVersionID: v.ID, Version: v.Version, Name: v.Name, Description: v.Description, Manager: &v.Manager, Executors: v.Executors, Instructions: v.Instructions, Assets: v.Assets, CreatedAt: created, UpdatedAt: updated}
}

func (s *Service) CreateConfiguredAgent(ctx context.Context, user, id string, visibility agentuse.AgentVisibility, c agentuse.AgentConfig) (agentuse.Agent, error) {
	return s.CreateConfiguredAgentResource(ctx, user, agentuse.CreateAgentRequest{ID: id, Visibility: visibility, AgentConfig: c}, nil)
}

func (s *Service) CreateConfiguredAgentResource(ctx context.Context, user string, req agentuse.CreateAgentRequest, metadata *database.ResourceWrite) (agentuse.Agent, error) {
	id, c, visibility, grants := req.ID, req.AgentConfig, req.Visibility, req.Access
	if grants == nil {
		grants = permission.NamespaceUse(visibility == agentuse.AgentVisibilityWorkspace)
	} else if visibility != "" {
		return agentuse.Agent{}, permission.ErrInvalid
	} else {
		visibility = agentuse.AgentVisibility(permission.Visibility(grants))
	}
	if visibility == "" {
		visibility = agentuse.AgentVisibilityPrivate
	}
	if err := validateVisibility(visibility); err != nil {
		return agentuse.Agent{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		id = identity.NewID("ag_")
	} else if !agentIDRe.MatchString(id) {
		return agentuse.Agent{}, errors.New("agent id 只能用小写字母、数字、- 和 _,最长 64 个字符")
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return agentuse.Agent{}, err
	}
	defer tx.Rollback()
	if err = s.validateAgentConfig(ctx, tx, user, id, &c); err != nil {
		return agentuse.Agent{}, err
	}
	now := s.Now().Unix()
	v := agentuse.AgentVersion{WorkspaceID: workspace.ID(ctx), ID: uuid.NewString(), AgentID: id, Version: 1, AgentConfig: c, CreatedAt: now}
	if err = tx.Create(&models.Agent{WorkspaceID: workspace.ID(ctx), ID: id, UserID: user, Visibility: string(visibility),
		CurrentVersionID: v.ID, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		return agentuse.Agent{}, agentWriteErr(err, id)
	}
	if err = s.writeAgentVersion(ctx, tx, v); err != nil {
		return agentuse.Agent{}, err
	}
	if len(grants) > 0 {
		if err = s.Permissions.Replace(ctx, tx, agentuse.User{ID: user}, permission.Resource{Kind: permission.Agent, ID: id, Owner: user}, grants); err != nil {
			return agentuse.Agent{}, err
		}
	}
	if err = metadata.Save(tx, workspace.ID(ctx), "agents", id); err != nil {
		return agentuse.Agent{}, err
	}
	if err = tx.Commit().Error; err != nil {
		return agentuse.Agent{}, err
	}
	s.Permissions.Publish(ctx, permission.Resource{Kind: permission.Agent, ID: id, Owner: user}, grants)
	a := projection(id, user, visibility, now, now, v)
	a.AccessRole, a.Shared = permission.Owner, len(grants) > 0
	return a, nil
}

// Fetch the ordered asset references for the requested versions in bounded batches.
// An empty list is part of the version config and matters for no-op publication.
func versionAssets(ctx context.Context, db *gorm.DB, ids []string) (map[string][]agentuse.AssetRef, error) {
	byVersion := make(map[string][]agentuse.AssetRef, len(ids))
	for _, id := range ids {
		byVersion[id] = []agentuse.AssetRef{}
	}
	for batch := range slices.Chunk(ids, 500) {
		var refs []models.AgentAsset
		err := db.WithContext(ctx).Select("agent_version_id,asset_id,asset_version").
			Where("workspace_id=? AND agent_version_id IN ?", workspace.ID(ctx), batch).
			Order("agent_version_id,position").Find(&refs).Error
		if err != nil {
			return nil, err
		}
		for _, ref := range refs {
			byVersion[ref.AgentVersionID] = append(byVersion[ref.AgentVersionID], agentuse.AssetRef{
				AssetID: ref.AssetID, AssetVersion: ref.AssetVersion,
			})
		}
	}
	return byVersion, nil
}

func readVersions(ctx context.Context, db *gorm.DB, rows []models.AgentVersion) ([]agentuse.AgentVersion, error) {
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	assets, err := versionAssets(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	out := make([]agentuse.AgentVersion, len(rows))
	for i, row := range rows {
		v := agentuse.AgentVersion{
			WorkspaceID: row.WorkspaceID, ID: row.ID, AgentID: row.AgentID, Version: int(row.Version), CreatedAt: row.CreatedAt,
			AgentConfig: agentuse.AgentConfig{Name: string(row.Name), Description: string(row.Description), Instructions: string(row.Instructions), Assets: assets[row.ID]},
		}
		if err := json.Unmarshal([]byte(row.Manager), &v.Manager); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(row.Executors), &v.Executors); err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func (s *Service) ReadVersion(ctx context.Context, q *gorm.DB, id string) (agentuse.AgentVersion, error) {
	var row models.AgentVersion
	if err := q.WithContext(ctx).Take(&row, "id=? AND workspace_id=?", id, workspace.ID(ctx)).Error; err != nil {
		return agentuse.AgentVersion{}, database.RecordError(err)
	}
	versions, err := readVersions(ctx, q, []models.AgentVersion{row})
	if err != nil {
		return agentuse.AgentVersion{}, err
	}
	return versions[0], nil
}

func (s *Service) GetAgentVersion(ctx context.Context, u agentuse.User, id, version string) (agentuse.AgentVersion, error) {
	var agent models.Agent
	if err := s.DB.WithContext(ctx).Select("user_id").Take(&agent, "id=? AND workspace_id=?", id, workspace.ID(ctx)).Error; err != nil {
		return agentuse.AgentVersion{}, database.RecordError(err)
	}
	if err := s.requireEditor(ctx, s.DB, u, id, agent.UserID); err != nil {
		return agentuse.AgentVersion{}, err
	}
	v, err := s.ReadVersion(ctx, s.DB, version)
	if err == nil && v.AgentID != id {
		err = database.ErrNotFound
	}
	return v, err
}

func (s *Service) AgentVersions(ctx context.Context, u agentuse.User, id string) ([]agentuse.AgentVersion, error) {
	a, err := database.CurrentAgent(ctx, s.DB, id)
	if err != nil {
		return nil, err
	}
	if err := s.requireEditor(ctx, s.DB, u, id, a.UserID); err != nil {
		return nil, err
	}
	var rows []models.AgentVersion
	if err := s.DB.WithContext(ctx).Where("agent_id=? AND workspace_id=?", id, workspace.ID(ctx)).
		Order("version DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return readVersions(ctx, s.DB, rows)
}

func (s *Service) requireEditor(ctx context.Context, db *gorm.DB, u agentuse.User, id, owner string) error {
	if u.IsAdmin() {
		return nil
	}
	ok, err := s.Permissions.Can(ctx, db, u.ID, permission.Resource{Kind: permission.Agent, ID: id, Owner: owner}, permission.Editor)
	if err != nil {
		return err
	}
	if !ok {
		return database.ErrNotFound
	}
	return nil
}

func (s *Service) PublishAgentVersion(ctx context.Context, u agentuse.User, id, base string, c agentuse.AgentConfig) (agentuse.Agent, error) {
	return s.PublishAgentVersionResource(ctx, u, id, base, c, nil, "")
}

func (s *Service) PublishAgentVersionResource(ctx context.Context, u agentuse.User, id, base string, c agentuse.AgentConfig, metadata *database.ResourceWrite, desired agentuse.AgentVisibility) (agentuse.Agent, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return agentuse.Agent{}, err
	}
	defer tx.Rollback()
	var agent models.Agent
	if err = tx.Take(&agent, "id=? AND deleted_at IS NULL AND workspace_id=?", id, workspace.ID(ctx)).Error; err != nil {
		return agentuse.Agent{}, database.RecordError(err)
	}
	owner, head := agent.UserID, agent.CurrentVersionID
	created, updated := agent.CreatedAt, agent.UpdatedAt
	if err = s.requireEditor(ctx, tx, u, id, owner); err != nil {
		return agentuse.Agent{}, err
	}
	if base == "" || base != head {
		return agentuse.Agent{}, ErrConflict
	}
	if err = s.validateAgentConfig(ctx, tx, owner, id, &c); err != nil {
		return agentuse.Agent{}, err
	}
	old, err := s.ReadVersion(ctx, tx, head)
	if err != nil {
		return agentuse.Agent{}, err
	}
	// Editors cannot attach a device or asset they cannot use themselves.
	if u.ID != owner && !u.IsAdmin() {
		for _, rt := range append([]agentuse.AgentRuntime{c.Manager}, c.Executors...) {
			if rt == old.Manager || slices.Contains(old.Executors, rt) {
				continue
			}
			if err = s.DeviceService.CheckRuntime(ctx, tx, u.ID, rt.DeviceID, rt.Harness); err != nil {
				return agentuse.Agent{}, err
			}
		}
		for _, ref := range c.Assets {
			if slices.Contains(old.Assets, ref) {
				continue
			}
			if _, err = s.Assets.Version(ctx, tx, u, ref.AssetID, ref.AssetVersion); err != nil {
				return agentuse.Agent{}, err
			}
		}
	}
	grants, err := s.Permissions.Grants(ctx, tx, permission.Agent, id)
	if err != nil {
		return agentuse.Agent{}, err
	}
	access := grants
	if metadata != nil && metadata.Access != nil {
		access = metadata.Access
	} else if desired != "" {
		if err = validateVisibility(desired); err != nil {
			return agentuse.Agent{}, err
		}
		access = permission.WithNamespace(grants, desired == agentuse.AgentVisibilityWorkspace)
	}
	r := permission.Resource{Kind: permission.Agent, ID: id, Owner: owner}
	if !slices.Equal(grants, access) {
		if err = s.Permissions.Replace(ctx, tx, u, r, access); err != nil {
			return agentuse.Agent{}, err
		}
	}
	visibility := agentuse.AgentVisibility(permission.Visibility(access))
	if err = metadata.Save(tx, workspace.ID(ctx), "agents", id); err != nil {
		return agentuse.Agent{}, err
	}
	if reflect.DeepEqual(c, old.AgentConfig) {
		if err = tx.Commit().Error; err != nil {
			return agentuse.Agent{}, err
		}
		s.Permissions.Publish(ctx, r, grants, access)
		return projection(id, owner, visibility, created, updated, old), nil
	}
	now := s.Now().Unix()
	v := agentuse.AgentVersion{WorkspaceID: workspace.ID(ctx), ID: uuid.NewString(), AgentID: id, Version: old.Version + 1, AgentConfig: c, CreatedAt: now}
	if err = s.writeAgentVersion(ctx, tx, v); err != nil {
		return agentuse.Agent{}, err
	}
	if err = tx.Model(&agent).Updates(map[string]any{"current_version_id": v.ID, "updated_at": now}).Error; err != nil {
		return agentuse.Agent{}, err
	}
	if err = tx.Commit().Error; err != nil {
		return agentuse.Agent{}, err
	}
	s.Permissions.Publish(ctx, r, grants, access)
	return projection(id, owner, visibility, created, now, v), nil
}

func (s *Service) DeleteAgent(ctx context.Context, u agentuse.User, id string) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	a, err := s.managedAgent(ctx, tx, u, id)
	if err != nil {
		return err
	}
	now := s.Now().Unix()
	if err = tx.Model(&models.Agent{}).Where("id=? AND workspace_id=?", id, a.WorkspaceID).
		Updates(map[string]any{"deleted_at": now, "updated_at": now}).Error; err != nil {
		return err
	}
	grants, err := s.Permissions.Grants(ctx, tx, permission.Agent, id)
	if err != nil {
		return err
	}
	if err = s.Permissions.DeleteAccess(ctx, tx, permission.Agent, id); err != nil {
		return err
	}
	err = tx.Commit().Error
	if err == nil {
		s.Permissions.Publish(ctx, permission.Resource{Kind: permission.Agent, ID: id, Owner: a.UserID}, grants)
		if s.ConversationService != nil {
			s.ConversationService.ParentAgentDeleted(ctx, id)
		}
	}
	return err
}

func (s *Service) managedAgent(ctx context.Context, db *gorm.DB, u agentuse.User, id string) (agentuse.Agent, error) {
	a, err := database.CurrentAgent(ctx, db, id)
	if err == nil && !u.IsAdmin() && a.UserID != u.ID {
		err = database.ErrNotFound
	}
	return a, err
}

func (s *Service) GetAgent(ctx context.Context, u agentuse.User, id string) (agentuse.Agent, error) {
	query := s.visibleAgents(ctx, u, permission.Viewer).Where("a.id=?", id)
	agents, err := s.readAgents(ctx, u, query, false)
	if err != nil {
		return agentuse.Agent{}, err
	}
	if len(agents) == 0 {
		return agentuse.Agent{}, database.ErrNotFound
	}
	return agents[0], nil
}

// RecentRuns spans pinned agent versions and includes child conversations.
func (s *Service) RecentRuns(ctx context.Context, u agentuse.User, id string) ([]agentuse.AgentRun, error) {
	var agent models.Agent
	if err := s.visibleAgents(ctx, u, permission.Use).Select("a.id").Where("a.id=?", id).Take(&agent).Error; err != nil {
		return nil, database.RecordError(err)
	}
	rows := []agentuse.AgentRun{}
	err := s.DB.WithContext(ctx).Table("runs r").
		Joins("JOIN conversations c ON c.workspace_id=r.workspace_id AND c.id=r.conversation_id").
		Where("r.workspace_id=? AND r.agent_id=?", workspace.ID(ctx), agent.ID).
		Select("r.id,r.conversation_id,c.title AS conversation_title,r.first_message_id,r.harness,r.status,r.created_at").
		Order("r.created_at DESC,r.id DESC").Limit(10).Scan(&rows).Error
	return rows, err
}

func (s *Service) visibleAgents(ctx context.Context, u agentuse.User, minimum string) *gorm.DB {
	return database.CurrentAgents(ctx, s.DB).Scopes(s.Permissions.Scope(ctx, u, permission.Agent, "a", "user_id", minimum))
}

func (s *Service) readAgents(ctx context.Context, u agentuse.User, q *gorm.DB, execution bool) ([]agentuse.Agent, error) {
	var rows []database.AgentSnapshot
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	keys := make([]string, len(rows))
	for i := range rows {
		keys[i] = rows[i].ID
	}
	grants, err := s.Permissions.ListMany(ctx, s.DB, permission.Agent, keys)
	if err != nil {
		return nil, err
	}
	out := make([]agentuse.Agent, len(rows))
	var ids []string
	for i, row := range rows {
		a := row.View()
		a.AccessRole = permission.Effective(grants[a.ID], u.ID, a.UserID)
		a.Shared = len(grants[a.ID]) > 0
		a.Visibility = agentuse.AgentVisibility(permission.Visibility(grants[a.ID]))
		if !execution && (u.IsAdmin() || a.UserID == u.ID || a.AccessRole == permission.Editor) {
			ids = append(ids, a.CurrentVersionID)
		} else {
			a.Instructions = ""
			a.Manager = nil
			a.Executors = nil
			a.Assets = []agentuse.AssetRef{}
		}
		out[i] = a
	}
	assets, err := versionAssets(ctx, s.DB, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if refs, ok := assets[out[i].CurrentVersionID]; ok {
			out[i].Assets = refs
		}
	}
	return out, nil
}

func (s *Service) ListAgents(ctx context.Context, u agentuse.User, filters agentuse.AgentFilterGroups) ([]agentuse.Agent, error) {
	return s.listAgents(ctx, u, false, filters)
}

// A coordinator can choose usable agents, but its execution ticket does not
// authorize access to other agents' private instructions or attached assets.
// A coordinator running on another user's device sees namespace grants only.
func (s *Service) ListUsableAgents(ctx context.Context, userID string, filters agentuse.AgentFilterGroups) ([]agentuse.Agent, error) {
	return s.listAgents(ctx, agentuse.User{ID: userID}, true, filters)
}

func (s *Service) listAgents(ctx context.Context, u agentuse.User, execution bool, filters agentuse.AgentFilterGroups) ([]agentuse.Agent, error) {
	minimum := permission.Viewer
	if execution {
		minimum = permission.Use
	}
	q := s.visibleAgents(ctx, u, minimum)
	if !filters.Valid() {
		return nil, errors.New("invalid agent filter groups")
	}
	if len(filters) > 0 {
		groups := make([]clause.Expression, 0, len(filters))
		for _, group := range filters {
			var terms []clause.Expression
			for _, condition := range group {
				switch condition.Field {
				case "visibility":
					terms = append(terms, permission.VisibilityFilter(s.DB, permission.Agent, "a", condition.Value))
				case "user_id":
					terms = append(terms, clause.Eq{Column: clause.Column{Table: "a", Name: condition.Field}, Value: condition.Value})
				case "harness":
					// Match only configuration that readAgents can disclose.
					if execution {
						terms = append(terms, clause.Expr{SQL: "1=0"})
						continue
					}
					if !u.IsAdmin() {
						terms = append(terms, permission.Allowed(s.DB, permission.Agent, "a", "user_id", u.ID, permission.Editor))
					}
					terms = append(terms, clause.Expr{SQL: database.AgentHarnessMatch(s.DB), Vars: []any{condition.Value, condition.Value}})
				}
			}
			groups = append(groups, clause.And(terms...))
		}
		// Keep the entire disjunction inside the workspace and access restrictions.
		q = q.Where(clause.And(clause.Or(groups...)))
	}
	return s.readAgents(ctx, u, q.Order("v.name,a.id"), execution)
}
