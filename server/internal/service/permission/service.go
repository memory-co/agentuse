// Package permission owns the explicit grants on namespace resources. A resource's
// owner is implicit. Execution tickets, conversation membership and instance
// administration remain separate authorization boundaries.
package permission

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/notification"
	"github.com/memory-co/agentuse/server/internal/service/nodequery"
)

const (
	Node          = "nodes"
	Agent         = "agents"
	Device        = "devices"
	DeviceHarness = "deviceharnesses"
	Asset         = "assets"
	Page          = "pages"
	Port          = "deviceports"
	Namespace     = "NamespaceMembers"
	Person        = "User"
	Viewer        = "viewer"
	Use           = "user"
	Editor        = "editor"
	Owner         = "owner"
)

var ErrForbidden = errors.New("only the resource owner or namespace administrator can manage sharing")
var ErrInvalid = errors.New("invalid resource access")

type Service struct {
	DB           *gorm.DB
	Now          func() time.Time
	Changes      *notification.Broker
	PortsChanged func(namespace, deviceID string)
}

type Resource struct {
	Kind, ID, Owner string
	DeviceID        string
}

func (r Resource) Manage(u sdk.User) bool {
	return (u.IsAdmin() && r.Kind != Port && r.Kind != DeviceHarness) || (u.ID != "" && u.ID == r.Owner)
}

func (s *Service) managed(ctx context.Context, db *gorm.DB, u sdk.User, kind, id string) (Resource, error) {
	r := Resource{Kind: kind, ID: id}
	q := db.WithContext(ctx).Where("namespace=?", workspace.ID(ctx))
	if kind == Page {
		q = q.Where("name=?", id)
	} else {
		q = q.Where("id=?", id)
	}
	switch kind {
	case Node:
		q = q.Model(&models.Node{}).Select("owner").Where("created_by<>?", "system")
	case Agent:
		q = q.Model(&models.Agent{}).Select("user_id").Where("deleted_at IS NULL")
	case Device:
		q = nodequery.Clients(q, workspace.ID(ctx)).Select("user_id")
	case Page:
		q = q.Model(&models.Page{}).Select("owner").Where("deleted_at IS NULL")
	case Port:
		// Device ownership is never delegated by a namespace admin or an agent.
		if err := nodequery.Previews(q).Select("device_id").Take(&r.DeviceID).Error; err != nil {
			return r, database.RecordError(err)
		}
		q = nodequery.Clients(db.WithContext(ctx), workspace.ID(ctx)).Select("user_id").Where("id=?", r.DeviceID)
	case Asset:
		// Conversation attachments inherit their conversation. The built-in
		// metrics source is system-managed and may not be reassigned.
		q = q.Model(&models.Asset{}).Select("owner").Where("deleted_at IS NULL AND conversation_id='' AND (code IS NULL OR code<>?)", "agentuse")
	default:
		return r, database.ErrNotFound
	}
	if err := q.Take(&r.Owner).Error; err != nil {
		return r, database.RecordError(err)
	}
	if !r.Manage(u) {
		return r, database.ErrNotFound
	}
	return r, nil
}

func (s *Service) ListAccess(ctx context.Context, u sdk.User, kind, id string) ([]sdk.AccessGrant, error) {
	if _, err := s.managed(ctx, s.DB, u, kind, id); err != nil {
		return nil, err
	}
	return s.Grants(ctx, s.DB, kind, id)
}

func (s *Service) Grants(ctx context.Context, db *gorm.DB, kind, id string) ([]sdk.AccessGrant, error) {
	all, err := s.ListMany(ctx, db, kind, []string{id})
	return all[id], err
}

// ListMany is for internal projections only. Only owners and admins may see
// individual subjects. Avoid one permission lookup per resource in lists.
func (s *Service) ListMany(ctx context.Context, db *gorm.DB, kind string, ids []string) (map[string][]sdk.AccessGrant, error) {
	result := make(map[string][]sdk.AccessGrant, len(ids))
	for len(ids) > 0 {
		n := min(300, len(ids))
		for _, id := range ids[:n] {
			result[id] = []sdk.AccessGrant{}
		}
		var rows []models.ResourcePermission
		if err := db.WithContext(ctx).Where("namespace=? AND resource_type=? AND resource_id IN ?", workspace.ID(ctx), kind, ids[:n]).
			Order("resource_id,subject_type,subject_id").Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, r := range rows {
			subject := sdk.AccessSubject{Kind: r.SubjectType}
			if r.SubjectType == Person {
				subject.Name = r.SubjectID
			}
			result[r.ResourceID] = append(result[r.ResourceID], sdk.AccessGrant{Subject: subject, Role: r.Role})
		}
		ids = ids[n:]
	}
	return result, nil
}

// SetAccess accepts an explicit array. An omitted field or null must never revoke access.
func (s *Service) SetAccess(ctx context.Context, u sdk.User, kind, id string, grants []sdk.AccessGrant, meta *database.ResourceWrite) error {
	if grants == nil {
		return ErrInvalid
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := s.managed(ctx, tx, u, kind, id)
	if err != nil {
		return err
	}
	previous, err := s.Grants(ctx, tx, kind, id)
	if err != nil {
		return err
	}
	if !slices.Equal(previous, grants) {
		if err = s.Replace(ctx, tx, u, r, grants); err != nil {
			return err
		}
	}
	if err = meta.Save(tx, workspace.ID(ctx), kind, id); err != nil {
		return err
	}
	if err = tx.Commit().Error; err != nil {
		return err
	}
	if r.Kind == Port && s.PortsChanged != nil && !slices.Equal(previous, grants) {
		s.PortsChanged(workspace.ID(ctx), r.DeviceID)
	}
	s.Publish(ctx, r, previous, grants)
	return nil
}

// Replace runs inside the caller's transaction. Callers must load the active
// resource and owner from that namespace, never from request metadata.
func (s *Service) Replace(ctx context.Context, tx *gorm.DB, u sdk.User, r Resource, grants []sdk.AccessGrant) error {
	if !r.Manage(u) {
		return ErrForbidden
	}
	rows, err := s.validatedRows(ctx, tx, u, r, grants)
	if err != nil {
		return err
	}
	if err := s.DeleteAccess(ctx, tx, r.Kind, r.ID); err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.CreateInBatches(rows, 100).Error
}

func (s *Service) DeleteAccess(ctx context.Context, tx *gorm.DB, kind, id string) error {
	return tx.Where("namespace=? AND resource_type=? AND resource_id=?", workspace.ID(ctx), kind, id).Delete(&models.ResourcePermission{}).Error
}

// DeleteAccessIn removes grants before the caller deletes a collection of
// child resources. The result tells the caller whether any grants were removed.
func (s *Service) DeleteAccessIn(ctx context.Context, tx *gorm.DB, kind string, ids *gorm.DB) (bool, error) {
	result := tx.Where("namespace=? AND resource_type=? AND resource_id IN (?)", workspace.ID(ctx), kind, ids).Delete(&models.ResourcePermission{})
	return result.RowsAffected > 0, result.Error
}

func (s *Service) RemoveMember(tx *gorm.DB, ns, user string) error {
	return tx.Where("namespace=? AND subject_type=? AND subject_id=?", ns, Person, user).Delete(&models.ResourcePermission{}).Error
}

// Publish invalidates both old and new readers after commit. An individual
// grant must not broadcast the private resource ID to unrelated members.
func (s *Service) Publish(ctx context.Context, r Resource, lists ...[]sdk.AccessGrant) {
	change := notification.Change{WorkspaceID: workspace.ID(ctx), Resource: r.Kind, ID: r.ID}
	users := []string{r.Owner}
	for _, grants := range lists {
		for _, g := range grants {
			if g.Subject.Kind == Namespace {
				s.Changes.PublishWorkspace(change)
				return
			}
			users = append(users, g.Subject.Name)
		}
	}
	if r.Kind == Port {
		s.Changes.PublishUsers(change, users...)
		return
	}
	s.Changes.Publish(change, users...)
}

// Validate checks temporary forward grants without persisting a tunnel.
func (s *Service) Validate(ctx context.Context, owner string, grants []sdk.AccessGrant) error {
	_, err := s.validatedRows(ctx, s.DB, sdk.User{ID: owner}, Resource{Owner: owner}, grants)
	return err
}

func (s *Service) validatedRows(ctx context.Context, tx *gorm.DB, u sdk.User, r Resource, grants []sdk.AccessGrant) ([]models.ResourcePermission, error) {
	if grants == nil || len(grants) > 512 {
		return nil, ErrInvalid
	}
	ns := workspace.ID(ctx)
	rows := make([]models.ResourcePermission, 0, len(grants))
	seen := map[sdk.AccessSubject]bool{}
	var members []string
	now := s.Now().Unix()
	for _, g := range grants {
		sub := g.Subject
		if seen[sub] || g.Role != Viewer && g.Role != Use && g.Role != Editor {
			return nil, ErrInvalid
		}
		seen[sub] = true
		id := sub.Name
		switch sub.Kind {
		case Namespace:
			if id != "" {
				return nil, ErrInvalid
			}
			id = ns
		case Person:
			if id == "" || id == r.Owner || len(id) > 128 {
				return nil, ErrInvalid
			}
			members = append(members, id)
		default:
			return nil, ErrInvalid
		}
		rows = append(rows, models.ResourcePermission{
			Namespace: ns, ResourceType: r.Kind, ResourceID: r.ID,
			SubjectType: sub.Kind, SubjectID: id, Role: g.Role,
			CreatedBy: u.ID, CreatedAt: now,
		})
	}
	if len(members) > 0 {
		var count int64
		if err := tx.WithContext(ctx).Model(&models.NamespaceMember{}).Where("namespace=? AND user_id IN ?", ns, members).Count(&count).Error; err != nil {
			return nil, err
		}
		if count != int64(len(members)) {
			return nil, fmt.Errorf("%w: subject must be a namespace member", ErrInvalid)
		}
	}
	return rows, nil
}
