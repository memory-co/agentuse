// Package skill owns shared skills and immutable ZIP versions.
package skill

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/memory-co/agentuse/internal/workspace"
	"io"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/skillbundle"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/file"
)

var ErrConflict = errors.New("version changed; reload before publishing")

type Service struct {
	OnChange func(workspaceID, id, owner string)
	DB       *gorm.DB
	Files    *file.Service
	Now      func() time.Time
}

const columns = `SELECT v.id,v.skill_id,v.version,v.name,v.description,v.package_path,v.sha256,v.size_bytes,v.created_at,v.workspace_id FROM skill_versions v`

const fileNamespace = "skills"

func (s *Service) GetVersion(ctx context.Context, user agentuse.User, id, version string) (agentuse.SkillVersion, error) {
	return s.Version(ctx, s.DB, user, id, version, false)
}

// OpenPackage reads bytes for an immutable version already authorized by this
// service or by the delivered-input credential policy in RunService.
func (s *Service) OpenPackage(ctx context.Context, version agentuse.SkillVersion) (io.ReadCloser, int64, error) {
	if s.Files == nil {
		return nil, 0, fmt.Errorf("file storage is not configured")
	}
	if key, scoped := strings.CutPrefix(version.PackagePath, "workspaces/"); scoped {
		return s.Files.Get(ctx, "workspaces", key)
	}
	return s.Files.Get(ctx, fileNamespace, version.PackagePath)
}

func scan(row interface{ Scan(...any) error }) (agentuse.SkillVersion, error) {
	var v agentuse.SkillVersion
	err := row.Scan(&v.ID, &v.SkillID, &v.Version, &v.Name, &v.Description, &v.PackagePath, &v.SHA256, &v.SizeBytes, &v.CreatedAt, &v.WorkspaceID)
	if errors.Is(err, sql.ErrNoRows) {
		err = database.ErrNotFound
	}
	v.DownloadPath = workspace.PublicPath(v.WorkspaceID, "/api/skills/"+v.SkillID+"/versions/"+v.ID+"/package")
	return v, err
}
func (s *Service) Version(ctx context.Context, q *gorm.DB, user agentuse.User, id, version string, forPublish bool) (agentuse.SkillVersion, error) {
	var owner string
	var deleted sql.NullInt64
	err := database.Row(ctx, q, `SELECT user_id,deleted_at FROM skills WHERE id=? AND workspace_id=?`, id, workspace.ID(ctx)).Scan(&owner, &deleted)
	if errors.Is(err, sql.ErrNoRows) {
		err = database.ErrNotFound
	}
	if err != nil {
		return agentuse.SkillVersion{}, err
	}
	if (!user.IsAdmin() && owner != user.ID) || (forPublish && deleted.Valid) {
		return agentuse.SkillVersion{}, database.ErrNotFound
	}
	return scan(database.Row(ctx, q, columns+` WHERE v.workspace_id=? AND v.skill_id=? AND v.id=?`, workspace.ID(ctx), id, version))
}
func (s *Service) Publish(ctx context.Context, user agentuse.User, id, base string, source io.Reader) (agentuse.Skill, error) {
	var out agentuse.Skill
	if s.Files == nil {
		return out, fmt.Errorf("file storage is not configured")
	}
	data, err := io.ReadAll(io.LimitReader(source, skillbundle.MaxArchive+1))
	if err != nil {
		return out, err
	}
	meta, err := skillbundle.Inspect(data)
	if err != nil {
		return out, err
	}
	fresh := id == ""
	if fresh {
		id = uuid.NewString()
	}
	versionID := uuid.NewString()
	key := workspace.ID(ctx) + "/skills/" + id + "/" + versionID + "/skill.zip"
	if !fresh {
		var owner, head string
		var deleted sql.NullInt64
		err = database.Row(ctx, s.DB, `SELECT user_id,current_version_id,deleted_at FROM skills WHERE id=? AND workspace_id=?`, id, workspace.ID(ctx)).Scan(&owner, &head, &deleted)
		if err != nil || deleted.Valid || (!user.IsAdmin() && owner != user.ID) {
			return out, database.ErrNotFound
		}
		if base == "" || head != base {
			return out, ErrConflict
		}
	}
	if err = s.Files.Put(ctx, "workspaces", key, bytes.NewReader(data), true); err != nil {
		return out, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = s.Files.Delete(context.Background(), "workspaces", key)
		}
	}()
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	owner := user.ID
	version := 1
	created := s.Now().Unix()
	now := created
	if !fresh {
		var head string
		var deleted sql.NullInt64
		err = database.Row(ctx, tx, `SELECT user_id,current_version_id,created_at,deleted_at FROM skills WHERE id=? AND workspace_id=?`, id, workspace.ID(ctx)).Scan(&owner, &head, &created, &deleted)
		if err != nil || deleted.Valid || (!user.IsAdmin() && owner != user.ID) {
			return out, database.ErrNotFound
		}
		if head != base {
			return out, ErrConflict
		}
		if err = database.Row(ctx, tx, `SELECT version+1 FROM skill_versions WHERE id=? AND skill_id=?`, head, id).Scan(&version); err != nil {
			return out, err
		}
	}
	digest := sha256.Sum256(data)
	v := agentuse.SkillVersion{WorkspaceID: workspace.ID(ctx), ID: versionID, SkillID: id, Version: version, Name: meta.Name, Description: meta.Description, PackagePath: "workspaces/" + key, SHA256: hex.EncodeToString(digest[:]), SizeBytes: int64(len(data)), CreatedAt: now, DownloadPath: workspace.PublicPath(workspace.ID(ctx), "/api/skills/"+id+"/versions/"+versionID+"/package")}
	if _, err = database.Exec(ctx, tx, `INSERT INTO skill_versions(workspace_id,id,skill_id,version,name,description,package_path,sha256,size_bytes,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, workspace.ID(ctx), v.ID, id, version, v.Name, v.Description, "workspaces/"+key, v.SHA256, v.SizeBytes, now); err != nil {
		return out, err
	}
	if fresh {
		_, err = database.Exec(ctx, tx, `INSERT INTO skills(workspace_id,id,user_id,current_version_id,created_at,updated_at) VALUES(?,?,?,?,?,?)`, workspace.ID(ctx), id, owner, versionID, now, now)
	} else {
		_, err = database.Exec(ctx, tx, `UPDATE skills SET current_version_id=?,updated_at=? WHERE id=?`, versionID, now, id)
	}
	if err != nil {
		return out, err
	}
	if err = tx.Commit().Error; err != nil {
		return out, err
	}
	committed = true
	if s.OnChange != nil {
		s.OnChange(workspace.ID(ctx), id, owner)
	}
	return agentuse.Skill{WorkspaceID: workspace.ID(ctx), ID: id, UserID: owner, CurrentVersionID: versionID, CurrentVersion: v, CreatedAt: created, UpdatedAt: now}, nil
}
func (s *Service) Get(ctx context.Context, user agentuse.User, id string) (agentuse.Skill, error) {
	out := agentuse.Skill{WorkspaceID: workspace.ID(ctx)}
	err := database.Row(ctx, s.DB, `SELECT id,user_id,current_version_id,created_at,updated_at,deleted_at FROM skills WHERE id=? AND deleted_at IS NULL AND workspace_id=?`, id, workspace.ID(ctx)).Scan(&out.ID, &out.UserID, &out.CurrentVersionID, &out.CreatedAt, &out.UpdatedAt, &out.DeletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = database.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if !user.IsAdmin() && out.UserID != user.ID {
		return out, database.ErrNotFound
	}
	out.CurrentVersion, err = s.Version(ctx, s.DB, user, id, out.CurrentVersionID, false)
	return out, err
}
func (s *Service) List(ctx context.Context, user agentuse.User) ([]agentuse.Skill, error) {
	query := `SELECT id FROM skills WHERE deleted_at IS NULL AND workspace_id=?`
	args := []any{workspace.ID(ctx)}
	if !user.IsAdmin() {
		query += ` AND user_id=?`
		args = append(args, user.ID)
	}
	query += ` ORDER BY updated_at DESC,id`
	rows, err := database.Rows(ctx, s.DB, query, args...)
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
	out := []agentuse.Skill{}
	for _, id := range ids {
		v, e := s.Get(ctx, user, id)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}
func (s *Service) Versions(ctx context.Context, user agentuse.User, id string) ([]agentuse.SkillVersion, error) {
	_, err := s.Get(ctx, user, id)
	if err != nil {
		return nil, err
	}
	rows, err := database.Rows(ctx, s.DB, columns+` WHERE v.workspace_id=? AND v.skill_id=? ORDER BY v.version DESC`, workspace.ID(ctx), id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []agentuse.SkillVersion{}
	for rows.Next() {
		v, e := scan(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Service) Delete(ctx context.Context, user agentuse.User, id string) error {
	v, err := s.Get(ctx, user, id)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, s.DB, `UPDATE skills SET deleted_at=? WHERE id=?`, s.Now().Unix(), id)
	if err == nil && s.OnChange != nil {
		s.OnChange(workspace.ID(ctx), id, v.UserID)
	}
	return err
}
