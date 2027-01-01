package node

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/identity"
	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/operation"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"gorm.io/gorm"
)

func (s *Service) begin(ctx context.Context, tx *gorm.DB, u sdk.User, n models.Node, action, key string, payload any) (models.Operation, error) {
	if key == "" {
		key = identity.NewToken("node-")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return models.Operation{}, err
	}
	in := operation.Input{ResourceType: "node", ResourceID: n.ID, Action: action, IdempotencyKey: key, Request: raw}
	if action == "expire" {
		return s.Operations.BeginSystem(ctx, tx, "ttl-controller", in)
	}
	return s.Operations.Begin(ctx, tx, u, in)
}

func (s *Service) record(ctx context.Context, tx *gorm.DB, u sdk.User, n models.Node, action string, payload any) error {
	op, err := s.begin(ctx, tx, u, n, action, "", payload)
	if err != nil {
		return err
	}
	if err := s.Operations.Start(ctx, tx, op.ID); err != nil {
		return err
	}
	return s.Operations.Finish(ctx, tx, op.ID, nil, "")
}

func (s *Service) free(ctx context.Context, tx *gorm.DB, n models.Node) error {
	if n.Status.Pending != "" {
		return database.ErrResourceConflict
	}
	var count int64
	if err := tx.Model(&models.Ingress{}).Where("namespace=? AND node_id=?", n.Namespace, n.ID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return errors.New("remove attached ingress routes first")
	}
	return nil
}

func (s *Service) schedule(ctx context.Context, tx *gorm.DB, u sdk.User, n *models.Node, action, key string) error {
	sp := Spec(*n)
	op, err := s.begin(ctx, tx, u, *n, action, key, map[string]any{"name": n.Name, "generation": n.Status.Generation, "desiredState": sp.DesiredState, "ttlMinutes": sp.TTLMinutes, "specHash": identity.HashSecret(string(*data(Spec(*n))))})
	if err != nil {
		return err
	}
	if op.Status != "pending" {
		return operation.ErrConflict
	}
	return s.enqueue(ctx, tx, n, op)
}

func (s *Service) enqueue(ctx context.Context, tx *gorm.DB, n *models.Node, op models.Operation) error {
	if err := s.Operations.Start(ctx, tx, op.ID); err != nil {
		return err
	}
	sp := Spec(*n)
	n.UpdatedAt = s.Now().Unix()
	if !n.Controllable && op.Action != "delete" {
		n.Status.ObservedGeneration = n.Status.Generation
		return s.Operations.Finish(ctx, tx, op.ID, nil, "")
	}
	st := &n.Status
	st.OperationID = op.ID
	st.RetryAt = 0
	var pinned string
	if op.ActorType == "agent" {
		principal, err := s.Operations.Runs.AccessForRequestIn(ctx, tx, access.Credential(ctx))
		var origin models.Operation
		if op.Action == "create" {
			origin = op
		} else if err := tx.Where("namespace=? AND resource_type=? AND resource_id=? AND action=? AND actor_type=?", n.Namespace, "node", n.ID, "create", "agent").Order("created_at DESC").Take(&origin).Error; err != nil {
			return permission.ErrForbidden
		}
		if err != nil || principal.DeviceID == "" || principal.DeviceUserID != n.Owner || n.ParentNodeID == nil || origin.RunID == "" || principal.Claims.ConversationID == "" || (origin.ExecutorConversationID != principal.Claims.ConversationID && origin.CoordinatorConversationID != principal.Claims.ConversationID) {
			return permission.ErrForbidden
		}
		pinned = principal.DeviceID
		if st.DeviceID != "" && st.DeviceID != pinned {
			return permission.ErrForbidden
		}
	}
	if n.Controllable && n.Status.Process == nil && n.ParentNodeID != nil && st.DeviceID == "" {
		var host models.Node
		q := tx.Model(&models.Node{}).Select("client_id, capabilities").
			Where("v2_nodes.namespace=? AND v2_nodes.id=? AND v2_nodes.owner=? AND v2_nodes.schedulable=?", n.Namespace, *n.ParentNodeID, n.Owner, true)
		if pinned != "" {
			q = q.Where("v2_nodes.client_id=?", pinned)
		}
		err := q.Take(&host).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("host requires a linked device with this runtime explicitly enabled")
		}
		if err != nil {
			return err
		}
		var caps []string
		if err := json.Unmarshal([]byte(host.Capabilities), &caps); err != nil {
			return err
		}
		if host.ClientID == nil || !slices.Contains(caps, "node-"+n.Provider) {
			return errors.New("host requires a linked device with this runtime explicitly enabled")
		}
		st.DeviceID = *host.ClientID
	}
	if n.Controllable && n.ParentNodeID == nil && op.Action != "expire" {
		p, err := s.profile(tx, *n)
		if err != nil {
			return err
		}
		external := []string{p.Spec.Type, p.Spec.Account, sp.Region, n.Type, n.ID}
		if n.Status.CloudIdentity != nil && !slices.Equal(n.Status.CloudIdentity, external) {
			return errors.New("cloud account or region changed")
		}
		n.Status.CloudIdentity = external
	}
	n.Phase = "Pending"
	st.Pending = "stop"
	switch {
	case op.Action == "delete":
		n.Phase = "Deleting"
		st.Pending = "delete"
	case sp.DesiredState == "Running":
		if op.ActorType == "agent" && (sp.TTLMinutes == nil || *sp.TTLMinutes <= 0) {
			return permission.ErrForbidden
		}
		st.Pending = "start"
		if op.Action == "renew" {
			st.Pending = "renew"
		} else {
			st.RuntimeRevision++
		}
		if sp.TTLMinutes != nil && *sp.TTLMinutes > 0 {
			deadline := n.UpdatedAt + 60*int64(*sp.TTLMinutes)
			n.ExpiresAt = &deadline
		} else {
			n.ExpiresAt = nil
		}
	}
	if st.Pending == "stop" || st.Pending == "delete" {
		n.ExpiresAt = nil
	}
	n.Status.Conditions = nil
	return nil
}

func (s *Service) Action(ctx context.Context, u sdk.User, name, uid, action, key string, minutes *int) (string, error) {
	var id string
	err := s.DB.Tx(ctx, func(tx *gorm.DB) error {
		n, err := s.get(ctx, tx, u, name)
		if err != nil {
			return err
		}
		if uid != "" && uid != n.ID {
			return database.ErrResourceConflict
		}
		if n.CreatedBy == "system" && (n.Status.Process == nil || !u.IsAdmin() || access.Credential(ctx) != "" || (action != "start" && action != "restart" && action != "stop")) {
			return permission.ErrForbidden
		}
		if !resource(n).Manage(u) || n.Controllable && n.ProviderID != nil && !u.IsAdmin() {
			return permission.ErrForbidden
		}
		if !n.Controllable && action != "delete" {
			return errors.New("observed node lifecycle is read-only")
		}
		if access.Credential(ctx) != "" && action == "delete" {
			return permission.ErrForbidden
		}
		if minutes != nil && (action != "renew" || *minutes < 0 || *minutes > 525600) {
			return errors.New("invalid ttlMinutes")
		}
		op, err := s.begin(ctx, tx, u, n, action, key, map[string]any{"name": name, "ttlMinutes": minutes})
		if err != nil {
			return err
		}
		id = op.ID
		if op.Status != "pending" {
			return nil
		}
		if st := &n.Status; (action == "stop" || action == "delete") && (st.Pending == "start" || st.Pending == "renew") && st.RetryAt <= s.Now().Unix()+15 {
			if err := s.Operations.Finish(ctx, tx, st.OperationID, nil, "superseded by "+action); err != nil {
				return err
			}
			st.Pending = ""
		}
		if err := s.free(ctx, tx, n); err != nil {
			return err
		}
		sp := Spec(n)
		switch action {
		case "start", "restart":
			if action == "start" && n.Phase == "Running" {
				return database.ErrResourceConflict
			}
			sp.DesiredState = "Running"
		case "stop":
			sp.DesiredState = "Stopped"
		case "renew":
			if sp.DesiredState != "Running" || n.Phase != "Running" || n.ExpiresAt != nil && *n.ExpiresAt <= s.Now().Unix() {
				return database.ErrResourceConflict
			}
			if minutes != nil {
				sp.TTLMinutes = minutes
			}
		case "delete":
			if err := s.Clients.UnlinkNode(ctx, tx, n.ID); err != nil {
				return err
			}
			var children []models.Node
			if err := tx.Joins("JOIN v2_node_closure c ON c.namespace=v2_nodes.namespace AND c.descendant_id=v2_nodes.id").Where("v2_nodes.namespace=? AND c.ancestor_id=? AND c.depth>0", n.Namespace, n.ID).Order("c.depth DESC").Find(&children).Error; err != nil {
				return err
			}
			for i := range children {
				child := &children[i]
				if Spec(*child).DeletionPolicy != "cascade" || !resource(*child).Manage(u) {
					return database.ErrResourceConflict
				}
				if err := s.Clients.UnlinkNode(ctx, tx, child.ID); err != nil {
					return err
				}
				if err := s.free(ctx, tx, *child); err != nil {
					return err
				}
				if err := s.schedule(ctx, tx, u, child, "delete", ""); err != nil {
					return err
				}
				if err := saveLifecycle(tx, child); err != nil {
					return err
				}
			}
		default:
			return errors.New("unsupported node action")
		}
		sp.Management = ""
		n.Spec = data(sp)
		n.Status.Generation++
		if err := s.enqueue(ctx, tx, &n, op); err != nil {
			return err
		}
		return saveLifecycle(tx, &n)
	})
	if err == nil {
		s.signal()
	}
	return id, err
}

func (s *Service) remove(ctx context.Context, tx *gorm.DB, n models.Node) error {
	if err := s.Clients.UnlinkNode(ctx, tx, n.ID); err != nil {
		return err
	}
	if err := s.Permissions.DeleteAccess(ctx, tx, permission.Node, n.ID); err != nil {
		return err
	}
	if err := database.ForgetResource(tx, n.Namespace, permission.Node, n.ID); err != nil {
		return err
	}
	if err := tx.Where("namespace=? AND descendant_id=?", n.Namespace, n.ID).Delete(&models.NodeClosure{}).Error; err != nil {
		return err
	}
	if err := tx.Where("namespace=? AND node_id=?", n.Namespace, n.ID).Delete(&models.NodePort{}).Error; err != nil {
		return err
	}
	return tx.Delete(&n).Error
}

func (s *Service) command(ctx context.Context, n models.Node, action, member string, previous bool) (rt.Report, error) {
	st := n.Status
	cmd := rt.Command{NodeID: n.ID, Action: action, Revision: st.RuntimeRevision, Spec: Spec(n), Container: member, Previous: previous}
	if n.ExpiresAt != nil {
		cmd.ExpiresAt = *n.ExpiresAt
	}
	if !n.Controllable && action == "delete" {
		return rt.Report{Phase: "Stopped"}, nil
	}
	if n.ProviderID != nil {
		return s.cloud(ctx, n, cmd)
	}
	if s.Driver == nil || st.DeviceID == "" {
		return rt.Report{}, ErrOffline
	}
	return s.Driver.ExecuteNode(ctx, st.DeviceID, cmd)
}

var ErrOffline = errors.New("node runtime unavailable")

func (s *Service) Logs(ctx context.Context, u sdk.User, n models.Node, member string, previous bool) (string, error) {
	if !resource(n).Manage(u) || !n.Controllable {
		return "", permission.ErrForbidden
	}
	if n.Status.Process != nil {
		if !u.IsAdmin() || access.Credential(ctx) != "" || member != "" || previous {
			return "", permission.ErrForbidden
		}
		return s.processes.logs(n.ID), nil
	}
	members := Spec(n).Members()
	if len(members) == 1 && member == "" {
		member = members[0].Name
	}
	for _, c := range members {
		if c.Name == member {
			res, err := s.command(ctx, n, "logs", member, previous)
			return res.Logs, err
		}
	}
	return "", errors.New("specify a valid container")
}

// Run after transport setup. Workers claim a revision under the metadata
// lock, release it before any I/O and compare the operation before committing.
func (s *Service) Run() {
	if s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.wake = make(chan struct{}, 1)
	s.slots = make(chan struct{}, 6)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				_ = s.ReapReported(ctx)
			}
		}
	}()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		tick := time.NewTicker(3 * time.Second)
		defer tick.Stop()
		defer s.processes.close()
		s.reconcile(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				s.reconcile(ctx)
			case <-s.wake:
				s.reconcile(ctx)
			}
		}
	}()
}

func (s *Service) Close() {
	if s.cancel != nil {
		s.cancel()
		s.wg.Wait()
	}
}

func (s *Service) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) reconcile(ctx context.Context) {
	s.syncProcesses(ctx)
	var list []models.Node
	if err := s.DB.Connection().WithContext(ctx).Where("created_by<>?", "system").Where("phase = ? OR (phase = ? AND NOT EXISTS (SELECT 1 FROM v2_nodes AS child WHERE child.namespace=v2_nodes.namespace AND child.parent_node_id=v2_nodes.id)) OR expires_at<=?", "Pending", "Deleting", s.Now().Unix()).Order("updated_at, id").Find(&list).Error; err != nil {
		return
	}
	for _, n := range list {
		if ctx.Err() != nil {
			return
		}
		if n.Status.RetryAt > s.Now().Unix() && (n.ExpiresAt == nil || *n.ExpiresAt > s.Now().Unix()) {
			continue
		}
		select {
		case s.slots <- struct{}{}:
		default:
			return
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer func() { <-s.slots }()
			_ = s.process(workspace.WithID(ctx, n.Namespace), n.ID)
		}()
	}
}

func (s *Service) process(ctx context.Context, id string) error {
	var n models.Node
	var st *models.NodeStatus
	now := s.Now().Unix()
	err := s.DB.Tx(ctx, func(tx *gorm.DB) error {
		if err := tx.Where("namespace=? AND id=?", workspace.ID(ctx), id).Take(&n).Error; err != nil {
			return err
		}
		v := &n.Status
		if n.ExpiresAt != nil && *n.ExpiresAt <= now {
			if v.Pending != "" {
				if v.RetryAt > now && v.RetryAt-now > 15 {
					return nil
				}
				if err := s.Operations.Finish(ctx, tx, v.OperationID, nil, "lease expired before confirmation"); err != nil {
					return err
				}
				v.Pending = ""
			}
			if err := s.free(ctx, tx, n); err != nil {
				return err
			}
			sp := Spec(n)
			sp.DesiredState = "Stopped"
			sp.Management = ""
			n.Spec = data(sp)
			n.Status.Generation++
			if err := s.schedule(ctx, tx, sdk.User{}, &n, "expire", ""); err != nil {
				return err
			}
		}
		if v.Pending == "" || v.RetryAt > now {
			return nil
		}
		if v.Pending == "delete" {
			var children int64
			if err := tx.Model(&models.Node{}).Where("namespace=? AND parent_node_id=?", n.Namespace, n.ID).Count(&children).Error; err != nil || children > 0 {
				return err
			}
		}
		v.RetryAt = now + 330
		st = v
		return saveLifecycle(tx, &n)
	})
	if err != nil || st == nil {
		return err
	}
	call, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	report, runErr := s.command(call, n, st.Pending, "", false)
	if (st.Pending == "delete" || st.Pending == "stop") && report.Phase != "Stopped" && runErr == nil {
		runErr = errors.New("cleanup not confirmed")
	}
	return s.DB.Tx(ctx, func(tx *gorm.DB) error {
		var current models.Node
		if err := tx.Where("namespace=? AND id=?", n.Namespace, id).Take(&current).Error; err != nil {
			return err
		}
		if current.Status.OperationID != st.OperationID || current.Status.RetryAt != st.RetryAt {
			return database.ErrResourceConflict
		}
		if runErr != nil && (st.Pending == "delete" || st.Pending == "stop" || errors.Is(runErr, ErrOffline) || errors.Is(runErr, context.DeadlineExceeded)) {
			st.RetryAt = s.Now().Unix() + 15
			n.Status.Conditions = []string{"awaiting runtime confirmation"}
			return saveLifecycle(tx, &n)
		}
		reason := ""
		if runErr != nil {
			n.Phase = "Failed"
			reason = runErr.Error()
			n.Status.Conditions = []string{reason}
		} else {
			n.Phase = report.Phase
			n.Status.ObservedGeneration = n.Status.Generation
			n.Status.Conditions = nil

			st.Report = report
		}
		if report.Phase == "Failed" && reason == "" {
			reason = "workload failed"
		}
		if err := s.Operations.Finish(ctx, tx, st.OperationID, []byte(*data(map[string]string{"phase": n.Phase})), reason); err != nil {
			return err
		}
		if st.Pending == "delete" {
			return s.remove(ctx, tx, n)
		}
		st.Pending = ""
		st.RetryAt = 0
		return saveLifecycle(tx, &n)
	})
}

// Runtime reconciliation must not write back stale Client credentials or
// heartbeat data, or recreate a deleted node through Save's upsert path.
func saveLifecycle(tx *gorm.DB, n *models.Node) error {
	return tx.Model(n).Select("Spec", "ProviderID", "Status", "Phase", "ExpiresAt", "UpdatedAt").Updates(n).Error
}
