package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/memory-co/agentuse/internal/workspace"
	"reflect"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/identity"

	"gorm.io/gorm"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	skillservice "github.com/memory-co/agentuse/server/internal/service/skill"
)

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
	var count int
	if err = database.Row(ctx, tx, `SELECT count(*) FROM agents a JOIN agent_versions v ON v.id=a.current_version_id WHERE a.user_id=? AND a.deleted_at IS NULL AND a.id<>? AND v.name=? AND a.workspace_id=?`, user, id, c.Name, workspace.ID(ctx)).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("已经有叫 %q 的 agent", c.Name)
	}
	if c.Skills == nil {
		c.Skills = []agentuse.SkillRef{}
	}
	if len(c.Skills) > 64 {
		return fmt.Errorf("too many skills (maximum 64)")
	}
	names, ids := map[string]bool{}, map[string]bool{}
	for _, ref := range c.Skills {
		v, e := s.Skills.Version(ctx, tx, agentuse.User{ID: user}, ref.SkillID, ref.SkillVersionID, true)
		if e != nil {
			return e
		}
		key := strings.ToLower(v.Name)
		if names[key] || ids[ref.SkillID] {
			return fmt.Errorf("duplicate skill or native skill name %q", v.Name)
		}
		names[key] = true
		ids[ref.SkillID] = true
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
	_, err = database.Exec(ctx, tx, `INSERT INTO agent_versions(workspace_id,id,agent_id,version,name,description,manager,executors,instructions,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, workspace.ID(ctx), v.ID, v.AgentID, v.Version, v.Name, v.Description, string(manager), string(executors), v.Instructions, v.CreatedAt)
	if err != nil {
		return err
	}
	for i, ref := range v.Skills {
		if _, err = database.Exec(ctx, tx, `INSERT INTO agent_version_skills(workspace_id,agent_version_id,skill_id,skill_version_id,position) VALUES(?,?,?,?,?)`, workspace.ID(ctx), v.ID, ref.SkillID, ref.SkillVersionID, i); err != nil {
			return err
		}
	}
	return nil
}
func projection(id, user string, visibility agentuse.AgentVisibility, created, updated int64, v agentuse.AgentVersion) agentuse.Agent {
	return agentuse.Agent{WorkspaceID: v.WorkspaceID, ID: id, UserID: user, Visibility: visibility, CurrentVersionID: v.ID, Version: v.Version, Name: v.Name, Description: v.Description, Manager: &v.Manager, Executors: v.Executors, Instructions: v.Instructions, Skills: v.Skills, CreatedAt: created, UpdatedAt: updated}
}
func (s *Service) CreateConfiguredAgent(ctx context.Context, user, id string, visibility agentuse.AgentVisibility, c agentuse.AgentConfig) (agentuse.Agent, error) {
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
	if _, err = database.Exec(ctx, tx, `INSERT INTO agents(workspace_id,id,user_id,visibility,current_version_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, workspace.ID(ctx), id, user, visibility, v.ID, now, now); err != nil {
		return agentuse.Agent{}, agentWriteErr(err, id)
	}
	if err = s.writeAgentVersion(ctx, tx, v); err != nil {
		return agentuse.Agent{}, err
	}
	if err = tx.Commit().Error; err != nil {
		return agentuse.Agent{}, err
	}
	s.publishChange(ctx, id, user, visibility == agentuse.AgentVisibilityWorkspace)
	return projection(id, user, visibility, now, now, v), nil
}
func (s *Service) ReadVersion(ctx context.Context, q *gorm.DB, id string) (agentuse.AgentVersion, error) {
	v := agentuse.AgentVersion{WorkspaceID: workspace.ID(ctx)}
	var manager, executors string
	err := database.Row(ctx, q, `SELECT id,agent_id,version,name,description,manager,executors,instructions,created_at FROM agent_versions WHERE id=? AND workspace_id=?`, id, workspace.ID(ctx)).Scan(&v.ID, &v.AgentID, &v.Version, &v.Name, &v.Description, &manager, &executors, &v.Instructions, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = database.ErrNotFound
	}
	if err != nil {
		return v, err
	}
	if err = json.Unmarshal([]byte(manager), &v.Manager); err != nil {
		return v, err
	}
	if err = json.Unmarshal([]byte(executors), &v.Executors); err != nil {
		return v, err
	}
	rows, err := database.Rows(ctx, q, `SELECT skill_id,skill_version_id FROM agent_version_skills WHERE agent_version_id=? ORDER BY position`, id)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	v.Skills = []agentuse.SkillRef{}
	for rows.Next() {
		var ref agentuse.SkillRef
		if err = rows.Scan(&ref.SkillID, &ref.SkillVersionID); err != nil {
			return v, err
		}
		v.Skills = append(v.Skills, ref)
	}
	return v, rows.Err()
}
func (s *Service) GetAgentVersion(ctx context.Context, u agentuse.User, id, version string) (agentuse.AgentVersion, error) {
	var owner string
	err := database.Row(ctx, s.DB, `SELECT user_id FROM agents WHERE id=? AND workspace_id=?`, id, workspace.ID(ctx)).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		err = database.ErrNotFound
	}
	if err != nil {
		return agentuse.AgentVersion{}, err
	}
	if !u.IsAdmin() && owner != u.ID {
		return agentuse.AgentVersion{}, database.ErrNotFound
	}
	v, err := s.ReadVersion(ctx, s.DB, version)
	if err == nil && v.AgentID != id {
		err = database.ErrNotFound
	}
	return v, err
}
func (s *Service) AgentVersions(ctx context.Context, u agentuse.User, id string) ([]agentuse.AgentVersion, error) {
	if _, err := s.managedAgent(ctx, s.DB, u, id); err != nil {
		return nil, err
	}
	rows, err := database.Rows(ctx, s.DB, `SELECT id FROM agent_versions WHERE agent_id=? ORDER BY version DESC`, id)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	out := []agentuse.AgentVersion{}
	for _, id := range ids {
		v, e := s.ReadVersion(ctx, s.DB, id)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}
func (s *Service) PublishAgentVersion(ctx context.Context, u agentuse.User, id, base string, c agentuse.AgentConfig) (agentuse.Agent, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return agentuse.Agent{}, err
	}
	defer tx.Rollback()
	var owner, head string
	var visibility agentuse.AgentVisibility
	var created, updated int64
	err = database.Row(ctx, tx, `SELECT user_id,visibility,current_version_id,created_at,updated_at FROM agents WHERE id=? AND deleted_at IS NULL AND workspace_id=?`, id, workspace.ID(ctx)).Scan(&owner, &visibility, &head, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		err = database.ErrNotFound
	}
	if err != nil {
		return agentuse.Agent{}, err
	}
	if !u.IsAdmin() && u.ID != owner {
		return agentuse.Agent{}, database.ErrNotFound
	}
	if base == "" || base != head {
		return agentuse.Agent{}, skillservice.ErrConflict
	}
	if err = s.validateAgentConfig(ctx, tx, owner, id, &c); err != nil {
		return agentuse.Agent{}, err
	}
	old, err := s.ReadVersion(ctx, tx, head)
	if err != nil {
		return agentuse.Agent{}, err
	}
	if reflect.DeepEqual(c, old.AgentConfig) {
		if err = tx.Commit().Error; err != nil {
			return agentuse.Agent{}, err
		}
		s.publishChange(ctx, id, owner, visibility == agentuse.AgentVisibilityWorkspace)
		return projection(id, owner, visibility, created, updated, old), nil
	}
	now := s.Now().Unix()
	v := agentuse.AgentVersion{WorkspaceID: workspace.ID(ctx), ID: uuid.NewString(), AgentID: id, Version: old.Version + 1, AgentConfig: c, CreatedAt: now}
	if err = s.writeAgentVersion(ctx, tx, v); err != nil {
		return agentuse.Agent{}, err
	}
	if _, err = database.Exec(ctx, tx, `UPDATE agents SET current_version_id=?,updated_at=? WHERE id=?`, v.ID, now, id); err != nil {
		return agentuse.Agent{}, err
	}
	if err = tx.Commit().Error; err != nil {
		return agentuse.Agent{}, err
	}
	s.publishChange(ctx, id, owner, visibility == agentuse.AgentVisibilityWorkspace)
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
	if _, err = database.Exec(ctx, tx, `UPDATE agents SET deleted_at=?,updated_at=? WHERE id=?`, s.Now().Unix(), s.Now().Unix(), id); err != nil {
		return err
	}
	err = tx.Commit().Error
	if err == nil {
		s.publishChange(ctx, id, a.UserID, a.Visibility == agentuse.AgentVisibilityWorkspace)
		if s.ConversationService != nil {
			s.ConversationService.ParentAgentDeleted(ctx, id)
		}
	}
	return err
}
func (s *Service) managedAgent(ctx context.Context, db *gorm.DB, u agentuse.User, id string) (agentuse.Agent, error) {
	a, err := database.ScanAgent(database.Row(ctx, db, database.AgentCols+` WHERE id=? AND workspace_id=?`, id, workspace.ID(ctx)))
	if err == nil && !u.IsAdmin() && a.UserID != u.ID {
		err = database.ErrNotFound
	}
	return a, err
}

func (s *Service) GetAgent(ctx context.Context, u agentuse.User, id string) (agentuse.Agent, error) {
	a, err := database.ScanAgent(database.Row(ctx, s.DB, database.AgentCols+` WHERE id=? AND workspace_id=?`, id, workspace.ID(ctx)))
	if err != nil {
		return a, err
	}
	if !u.IsAdmin() && a.UserID != u.ID && a.Visibility != agentuse.AgentVisibilityWorkspace {
		return agentuse.Agent{}, database.ErrNotFound
	}
	err = s.loadVisibleConfig(ctx, u, &a)
	return a, err
}

func (s *Service) loadVisibleConfig(ctx context.Context, u agentuse.User, a *agentuse.Agent) error {
	if !u.IsAdmin() && a.UserID != u.ID {
		a.Instructions = ""
		a.Manager = nil
		a.Executors = nil
		a.Skills = []agentuse.SkillRef{}
		return nil
	}
	v, err := s.ReadVersion(ctx, s.DB, a.CurrentVersionID)
	a.Skills = v.Skills
	return err
}

func (s *Service) ListAgents(ctx context.Context, u agentuse.User, filters agentuse.AgentFilterGroups) ([]agentuse.Agent, error) {
	return s.listAgents(ctx, u, false, filters)
}

func (s *Service) ListSharedAgents(ctx context.Context, filters agentuse.AgentFilterGroups) ([]agentuse.Agent, error) {
	return s.listAgents(ctx, agentuse.User{}, true, filters)
}

func (s *Service) listAgents(ctx context.Context, u agentuse.User, sharedOnly bool, filters agentuse.AgentFilterGroups) ([]agentuse.Agent, error) {
	q := database.AgentCols + " WHERE workspace_id=?"
	args := []any{workspace.ID(ctx)}
	if sharedOnly {
		q += ` AND visibility=?`
		args = append(args, agentuse.AgentVisibilityWorkspace)
	} else if !u.IsAdmin() {
		q += ` AND (user_id=? OR visibility=?)`
		args = append(args, u.ID, agentuse.AgentVisibilityWorkspace)
	}
	if len(filters) > 0 {
		if !filters.Valid() {
			return nil, errors.New("invalid agent filter groups")
		}
		var groups []string
		for _, group := range filters {
			var conditions []string
			for _, condition := range group {
				switch condition.Field {
				case "user_id", "visibility":
					conditions = append(conditions, condition.Field+"=?")
					args = append(args, condition.Value)
				case "harness":
					// A filter must not reveal configuration hidden by loadVisibleConfig.
					if !u.IsAdmin() {
						conditions = append(conditions, "user_id=?")
						args = append(args, u.ID)
					}
					conditions = append(conditions, database.AgentHarnessMatch(s.DB))
					args = append(args, condition.Value, condition.Value)
				}
			}
			groups = append(groups, "("+strings.Join(conditions, " AND ")+")")
		}
		q += " AND (" + strings.Join(groups, " OR ") + ")"
	}
	q += ` ORDER BY name,id`
	rows, err := database.Rows(ctx, s.DB, q, args...)
	if err != nil {
		return nil, err
	}
	out := []agentuse.Agent{}
	for rows.Next() {
		a, e := database.ScanAgent(rows)
		if e != nil {
			rows.Close()
			return nil, e
		}
		out = append(out, a)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for i := range out {
		if err := s.loadVisibleConfig(ctx, u, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}
