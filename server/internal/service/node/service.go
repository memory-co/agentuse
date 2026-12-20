// Package node owns compute resources, placement and runtime reconciliation.
package node

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/memory-co/agentuse/infractl"
	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/identity"
	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/nodequery"
	"github.com/memory-co/agentuse/server/internal/service/operation"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"github.com/memory-co/agentuse/server/internal/service/provider"
	"github.com/memory-co/agentuse/server/internal/service/router"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Clients interface {
	SetPendingCategory(tx *gorm.DB, namespace, nodeID, category string) error
	LinkNode(context.Context, *gorm.DB, string, string, string, bool) error
	UnlinkNode(context.Context, *gorm.DB, string) error
}

type Driver interface {
	ExecuteNode(context.Context, string, rt.Command) (rt.Report, error)
}

type Service struct {
	ReportedIngress ReportedIngress
	Providers       *provider.Service
	DB              *database.DB
	Permissions     *permission.Service
	Operations      *operation.Service
	Clients         Clients
	Now             func() time.Time
	Driver          Driver
	cancel          context.CancelFunc
	wg              sync.WaitGroup
	wake            chan struct{}
	slots           chan struct{}
}

func resource(n models.Node) permission.Resource {
	return permission.Resource{Kind: permission.Node, ID: n.ID, Owner: n.Owner}
}

func (s *Service) visible(ctx context.Context, tx *gorm.DB, u sdk.User) *gorm.DB {
	return tx.WithContext(ctx).Model(&models.Node{}).Scopes(s.Permissions.Scope(ctx, u, permission.Node, "v2_nodes", "owner", permission.Viewer))
}

func (s *Service) get(ctx context.Context, tx *gorm.DB, u sdk.User, name string) (models.Node, error) {
	var n models.Node
	err := s.visible(ctx, tx, u).Where("name=?", name).Take(&n).Error
	return n, database.RecordError(err)
}

func (s *Service) Get(ctx context.Context, u sdk.User, name string) (models.Node, error) {
	return s.get(ctx, s.DB.Connection(), u, name)
}

func (s *Service) SetCategory(ctx context.Context, u sdk.User, id, category string) error {
	return s.DB.Tx(ctx, func(tx *gorm.DB) error {
		return s.SetCategoryTx(ctx, tx, u, id, category)
	})
}

// SetCategoryTx also handles assignments made through a Client registration.
func (s *Service) SetCategoryTx(ctx context.Context, tx *gorm.DB, u sdk.User, id, category string) error {
	ns := workspace.ID(ctx)
	if err := router.ValidateCategory(tx, ns, "node", category); err != nil {
		return err
	}
	var n models.Node
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("owner").Where("namespace=? AND id=?", ns, id).Take(&n).Error; err != nil {
		return database.RecordError(err)
	}
	if !resource(n).Manage(u) {
		return permission.ErrForbidden
	}
	if err := tx.Model(&models.Node{}).Where("namespace=? AND id=?", ns, id).UpdateColumn("category", category).Error; err != nil {
		return err
	}
	return s.Clients.SetPendingCategory(tx, ns, id, category)
}

type Filter struct {
	Groups                              sdk.NodeFilterGroups
	Name, Parent, Ancestor, AncestorsOf string
	Depth, MaxDepth                     int
}

func (s *Service) List(ctx context.Context, u sdk.User, f Filter) ([]models.Node, error) {
	if f.Depth < 0 || f.MaxDepth < 0 || f.Depth > 0 && f.MaxDepth > 0 || (f.Depth > 0 || f.MaxDepth > 0) && f.Ancestor == "" || f.Parent != "" && f.Ancestor != "" {
		return nil, errors.New("choose parentRef or ancestorRef and a single positive depth filter")
	}
	if !f.Groups.Valid() {
		return nil, errors.New("invalid node filters")
	}
	q := s.visible(ctx, s.DB.Connection(), u).Scopes(router.Filter(ctx, "node", "v2_nodes"))
	if len(f.Groups) > 0 {
		var groups []clause.Expression
		for _, group := range f.Groups {
			var conditions []clause.Expression
			for _, c := range group {
				switch c.Field {
				case "user_id":
					conditions = append(conditions, clause.Eq{Column: "v2_nodes.owner", Value: c.Value})
					continue
				case "status", "access":
					// Client grants can be narrower than node visibility.
					db := s.DB.Connection().WithContext(ctx)
					clients := nodequery.Clients(db, workspace.ID(ctx)).Select("node_id").
						Scopes(s.Permissions.Scope(ctx, u, permission.Device, "clients", "user_id", permission.Viewer))
					if c.Field == "access" {
						clients = clients.Where(permission.AccessFilter(db, permission.Device, "clients", c.Value))
					} else {
						clients = clients.Where("status=?", c.Value)
					}
					conditions = append(conditions, clause.Expr{SQL: "v2_nodes.id IN (?)", Vars: []any{clients}})
					continue
				case "management":
					conditions = append(conditions, clause.Eq{Column: "controllable", Value: c.Value == "managed"})
					continue
				}
				conditions = append(conditions, clause.Eq{Column: clause.Column{Table: "v2_nodes", Name: c.Field}, Value: c.Value})
			}
			groups = append(groups, clause.And(conditions...))
		}
		q = q.Where(clause.Or(groups...))
	}
	if f.Name != "" {
		q = q.Where("v2_nodes.name=?", f.Name)
	}
	switch {
	case f.Parent != "":
		p, err := s.Get(ctx, u, f.Parent)
		if err != nil {
			return nil, err
		}
		q = q.Where("parent_node_id=?", p.ID)
	case f.Ancestor != "" || f.AncestorsOf != "":
		ref := f.Ancestor
		if f.AncestorsOf != "" {
			ref = f.AncestorsOf
		}
		p, err := s.Get(ctx, u, ref)
		if err != nil {
			return nil, err
		}
		if f.AncestorsOf != "" {
			q = q.Joins("JOIN v2_node_closure c ON c.namespace=v2_nodes.namespace AND c.ancestor_id=v2_nodes.id").Where("c.descendant_id=? AND c.depth>0", p.ID).Order("c.depth DESC")
		} else {
			q = q.Joins("JOIN v2_node_closure c ON c.namespace=v2_nodes.namespace AND c.descendant_id=v2_nodes.id").Where("c.ancestor_id=? AND c.depth>0", p.ID).Order("c.depth")
			if f.Depth > 0 {
				q = q.Where("c.depth=?", f.Depth)
			}
			if f.MaxDepth > 0 {
				q = q.Where("c.depth<=?", f.MaxDepth)
			}
		}
	}
	var nodes []models.Node
	err := q.Order("v2_nodes.name").Find(&nodes).Error
	return nodes, err
}

func data(v any) *models.JSON {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	j := models.JSON(b)
	return &j
}

func Spec(n models.Node) (sp rt.Spec) {
	if n.Spec != nil {
		_ = json.Unmarshal([]byte(*n.Spec), &sp)
	}
	sp.Type, sp.Provider = n.Type, n.Provider
	sp.Management = "observed"
	if n.Controllable {
		sp.Management = "managed"
	}
	if sp.DeletionPolicy == "" {
		sp.DeletionPolicy = "restrict"
	}
	return
}

// Placement is immutable once created. Moving a workload requires a new UID.
func insert(tx *gorm.DB, n *models.Node) error {
	if err := tx.Create(n).Error; err != nil {
		return err
	}
	paths := []models.NodeClosure{{Namespace: n.Namespace, AncestorID: n.ID, DescendantID: n.ID}}
	if n.ParentNodeID != nil {
		var parents []models.NodeClosure
		if err := tx.Where("namespace=? AND descendant_id=?", n.Namespace, *n.ParentNodeID).Find(&parents).Error; err != nil {
			return err
		}
		if len(parents) == 0 {
			return errors.New("incomplete parent path")
		}
		for _, p := range parents {
			paths = append(paths, models.NodeClosure{Namespace: n.Namespace, AncestorID: p.AncestorID, DescendantID: n.ID, Depth: p.Depth + 1})
		}
	}
	return tx.CreateInBatches(paths, 100).Error
}

func (s *Service) Save(ctx context.Context, u sdk.User, id string, sp rt.Spec, meta *database.ResourceWrite, key string) error {
	if err := sp.Validate(); err != nil {
		return err
	}
	if sp.Management == "managed" && sp.ParentRef == "" {
		if err := infractl.ValidateWorkload(sp); err != nil {
			return err
		}
	}
	if access.Credential(ctx) != "" && (id != "" || meta.Access != nil || sp.Management != "managed" || sp.ParentRef == "" || sp.DeletionPolicy != "restrict" || sp.TTLMinutes == nil || *sp.TTLMinutes == 0) {
		return permission.ErrForbidden
	}
	ns := workspace.ID(ctx)
	defer s.signal()
	return s.DB.Tx(ctx, func(tx *gorm.DB) error {
		prefix := sp.Type
		if sp.Provider == "docker" || sp.Provider == "podman" {
			prefix = sp.Provider
		}
		sn := identity.NewID(prefix + "-")
		n := models.Node{ID: sn, Name: meta.Name, Namespace: ns, Owner: u.ID, CreatedBy: "human", Status: models.NodeStatus{Generation: 1}, Phase: "Unknown", CreatedAt: s.Now().Unix()}
		if access.Credential(ctx) != "" {
			n.CreatedBy = "ai"
		}
		action := "create"
		rebind := false
		if id == "" {
			n.Category = router.Category(ctx, "node")
			if err := router.ValidateCategory(tx, ns, "node", n.Category); err != nil {
				return err
			}
		}
		if id != "" {
			var err error
			n, err = s.get(ctx, tx, u, meta.Name)
			if err != nil {
				return err
			}
			if n.ID != id || !resource(n).Manage(u) || n.Status.Report.StartedAt != "" {
				return permission.ErrForbidden
			}
			old := Spec(n)
			// A pre-provider cloud workload has a pinned external identity but no grant.
			// Only an administrator can explicitly reconnect that exact target.
			rebind = n.Controllable && n.ProviderID == nil && n.ParentNodeID == nil && sp.ProviderRef != "" && len(n.Status.CloudIdentity) == 5
			if old.Provider != sp.Provider || old.Type != sp.Type || old.ParentRef != sp.ParentRef || old.Management != sp.Management || !rebind && (old.ProviderRef != sp.ProviderRef || old.Region != sp.Region) {
				return errors.New("placement and management are immutable")
			}
			if *data(old) == *data(sp) {
				if meta.Access != nil {
					if err := s.Permissions.Replace(ctx, tx, u, resource(n), meta.Access); err != nil {
						return err
					}
				}
				return meta.Save(tx, ns, permission.Node, n.ID)
			}
			if err := s.free(ctx, tx, n); err != nil {
				return err
			}
			n.Status.Generation++
			action = "update"
		}
		if sp.ParentRef != "" {
			parent, err := s.get(ctx, tx, u, sp.ParentRef)
			if err != nil {
				return err
			}
			if !resource(parent).Manage(u) || parent.Phase == "Deleting" || parent.Status.Report.StartedAt != "" {
				return permission.ErrForbidden
			}
			n.ParentNodeID = &parent.ID
		}
		n.Controllable, n.Type, n.Provider = sp.Management == "managed", sp.Type, sp.Provider
		if err := s.syncPorts(tx, n, sp); err != nil {
			return err
		}
		sp.Management = ""
		n.Spec = data(sp)
		if sp.ProviderRef != "" {
			if id == "" && !n.Controllable {
				return errors.New("use provider import to enroll an observed cloud node")
			}
			if n.Controllable {
				if !u.IsAdmin() {
					return permission.ErrForbidden
				}
				p, err := provider.Resolve(tx, ns, sp.ProviderRef, sp.Region, true)
				if err != nil {
					return err
				}
				if p.Spec.Type != sp.Provider || id != "" && !rebind && (n.ProviderID == nil || *n.ProviderID != p.ID) {
					return database.ErrResourceConflict
				}
				n.ProviderID = &p.ID
			}
		} else if sp.Region != "" {
			return errors.New("region requires a provider reference")
		}
		if err := meta.Save(tx, ns, permission.Node, n.ID); err != nil {
			return err
		}
		if meta.Access != nil {
			if err := s.Permissions.Replace(ctx, tx, u, resource(n), meta.Access); err != nil {
				return err
			}
		}
		if err := s.schedule(ctx, tx, u, &n, action, key); err != nil {
			return err
		}
		if id == "" {
			return insert(tx, &n)
		}
		return saveLifecycle(tx, &n)
	})
}

func (s *Service) Link(ctx context.Context, u sdk.User, name, deviceID string, attach bool) error {
	return s.DB.Tx(ctx, func(tx *gorm.DB) error {
		n, err := s.get(ctx, tx, u, name)
		if err != nil {
			return err
		}
		if u.ID != n.Owner || n.Phase == "Deleting" || n.Status.Report.StartedAt != "" {
			return permission.ErrForbidden
		}
		if !attach {
			var children []models.Node
			if err := tx.Select("status").Where("namespace=? AND parent_node_id=? AND controllable=true", n.Namespace, n.ID).Find(&children).Error; err != nil {
				return err
			}
			for _, child := range children {
				if child.Status.DeviceID == deviceID {
					return errors.New("remove managed children before disconnecting their device")
				}
			}
		}
		if err := s.Clients.LinkNode(ctx, tx, u.ID, deviceID, n.ID, attach); err != nil {
			return err
		}
		action := "detach"
		if attach {
			action = "attach"
		}
		return s.record(ctx, tx, u, n, action, map[string]string{"deviceID": deviceID})
	})
}
