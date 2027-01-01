package node

import (
	"context"
	"errors"
	"io"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/access"
	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/operation"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

// ErrProcessConfiguration signals a bad stored configuration. Retrying it
// cannot succeed until the configuration or the server key changes.
var ErrProcessConfiguration = errors.New("invalid process configuration")

// ProcessProgram communicates over private child pipes. Only programs
// registered by Server can be run. No executable or arguments come from a spec.
type ProcessProgram func(context.Context, models.Node, io.Reader, io.Writer, func(string)) error

func ProcessIn(ctx context.Context, tx *gorm.DB, id, kind, resourceID string) (models.Node, error) {
	var n models.Node
	if err := tx.Where("namespace=? AND id=? AND created_by=? AND type=?", workspace.ID(ctx), id, "system", rt.TypeProcess).Take(&n).Error; err != nil {
		return n, database.RecordError(err)
	}
	ref := n.Status.Process
	if ref == nil || ref.Kind != kind || ref.ID != resourceID || n.Phase == "Deleting" {
		return n, database.ErrResourceConflict
	}
	return n, nil
}

// SaveProcessIn and DeleteProcessIn keep the owning resource and its node
// atomic. A new configuration fences old callbacks even while stopping.
func (s *Service) SaveProcessIn(ctx context.Context, tx *gorm.DB, u sdk.User, n models.Node, ref models.ProcessRef, enabled bool) (models.Node, error) {
	if !u.IsAdmin() || access.Credential(ctx) != "" || s.Programs[ref.Kind] == nil {
		return n, permission.ErrForbidden
	}
	action := "update"
	if n.ID == "" {
		var err error
		n, err = database.CreateProcessNode(tx, workspace.ID(ctx), u.ID, ref, enabled, s.Now().Unix())
		if err != nil {
			return n, err
		}
		action = "create"
	} else {
		if n.Status.Process == nil || *n.Status.Process != ref || n.Namespace != workspace.ID(ctx) {
			return n, database.ErrResourceConflict
		}
		sp := Spec(n)
		sp.Management = ""
		sp.DesiredState = "Stopped"
		if enabled {
			sp.DesiredState = "Running"
		}
		n.Spec = data(sp)
		n.Status.Generation++
	}
	err := s.queueProcess(ctx, tx, u, &n, action)
	return n, err
}

func (s *Service) DeleteProcessIn(ctx context.Context, tx *gorm.DB, u sdk.User, n models.Node) error {
	if !u.IsAdmin() || access.Credential(ctx) != "" || n.Status.Process == nil || n.Namespace != workspace.ID(ctx) {
		return permission.ErrForbidden
	}
	n.Status.Generation++
	return s.queueProcess(ctx, tx, u, &n, "delete")
}

func (s *Service) queueProcess(ctx context.Context, tx *gorm.DB, u sdk.User, n *models.Node, action string) error {
	if n.Status.Pending != "" {
		if err := s.Operations.Finish(ctx, tx, n.Status.OperationID, nil, "superseded by "+action); err != nil {
			return err
		}
	}
	if err := s.schedule(ctx, tx, u, n, action, ""); err != nil {
		return err
	}
	return saveLifecycle(tx, n)
}

// RefreshProcesses is called after the owner's transaction commits.
func (s *Service) RefreshProcesses() { s.signal() }

// Local processes are supervised continuously, including after a Server
// restart. The ordinary remote command queue only handles discrete actions.
func (s *Service) syncProcesses(ctx context.Context) {
	var rows []models.Node
	if err := s.DB.Connection().WithContext(ctx).Select("namespace", "id", "status", "phase", "spec").
		Where("created_by=? AND type=? AND phase<>?", "system", rt.TypeProcess, "Stopped").Find(&rows).Error; err != nil {
		return
	}
	for _, n := range rows {
		if ctx.Err() != nil {
			return
		}
		ref := n.Status.Process
		if ref == nil {
			continue
		}
		want := n.Phase != "Deleting" && Spec(n).DesiredState == "Running"
		scoped := workspace.WithID(ctx, n.Namespace)
		phase, restarted := s.processes.ensure(scoped, n, want, s.ProcessExecutable, s.Programs[ref.Kind], s.signal)
		if n.Status.Pending == "" && n.Phase == phase && !restarted && n.Status.ObservedGeneration == n.Status.Generation {
			continue
		}
		err := s.DB.Tx(scoped, func(tx *gorm.DB) error {
			var cur models.Node
			if err := tx.Where("namespace=? AND id=?", n.Namespace, n.ID).Take(&cur).Error; err != nil {
				return err
			}
			if cur.Status.Generation != n.Status.Generation || cur.Status.OperationID != n.Status.OperationID {
				return database.ErrResourceConflict
			}
			st := &cur.Status
			cur.Phase = phase
			cur.UpdatedAt = s.Now().Unix()
			st.ObservedGeneration = st.Generation
			st.Conditions = nil
			reason := ""
			if phase == "Failed" {
				reason = "process exited, retry scheduled"
				if s.ProcessState(n) == "invalid" {
					reason = "invalid process configuration"
				}
				st.Conditions = []string{reason}
			}
			result := []byte(*data(map[string]string{"phase": phase}))
			if st.Pending != "" {
				if err := s.Operations.Finish(scoped, tx, st.OperationID, result, reason); err != nil {
					return err
				}
				if st.Pending == "delete" {
					if phase != "Stopped" {
						return errors.New("process has not stopped")
					}
					return s.remove(scoped, tx, cur)
				}
				st.Pending = ""
			} else if restarted {
				st.RuntimeRevision++
				if err := s.Operations.RecordSystem(scoped, tx, "process-supervisor", operation.Input{ResourceType: "node", ResourceID: n.ID, Action: "recover", Request: result}); err != nil {
					return err
				}
			}
			return saveLifecycle(tx, &cur)
		})
		if err == nil && n.Phase == "Deleting" {
			s.processes.forget(n.ID)
		}
	}
}
