package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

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
)

type ReportedIngress interface {
	RemoveReportedPorts(context.Context, *gorm.DB, models.Node) error
	ReportedPortsChanged(models.Node)
}

func (s *Service) reportHost(ctx context.Context, db *gorm.DB, u sdk.User, conversation string) (models.Node, error) {
	var host models.Node
	p, err := s.Operations.Runs.AccessForRequestIn(ctx, db, access.Credential(ctx))
	if err != nil || p.Preparing || p.RunID == "" || p.Claims.AgentID == "" || p.Claims.ConversationID != conversation || p.UserID != u.ID || p.DeviceUserID != u.ID || workspace.OrDefault(p.Claims.WorkspaceID) != workspace.ID(ctx) {
		return host, access.ErrAccess
	}
	err = nodequery.Registered(db).Where("namespace=? AND client_id=? AND owner=? AND schedulable=? AND phase<>?", workspace.ID(ctx), p.DeviceID, u.ID, true, "Deleting").Take(&host).Error
	return host, database.RecordError(err)
}

func (s *Service) inspect(ctx context.Context, client, id string, sp rt.Spec, port int) (rt.Report, error) {
	if s.Driver == nil || client == "" {
		return rt.Report{}, ErrOffline
	}
	call, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	return s.Driver.ExecuteNode(call, client, rt.Command{Action: "inspect", NodeID: id, Spec: sp, InspectPort: port})
}

// A run may identify a local workload, never its host, owner or runtime status.
// Do not hold the write transaction across the round trip to the host.
func (s *Service) ReportRunNode(ctx context.Context, u sdk.User, conversation string, req sdk.ReportRunNodeRequest) (sdk.ReportedNode, error) {
	var out sdk.ReportedNode
	host, err := s.reportHost(ctx, s.DB.Connection().WithContext(ctx), u, conversation)
	if err != nil {
		return out, err
	}
	if err = rt.ValidateReportName(req.Name); err != nil {
		return out, err
	}
	sp := rt.Spec{Type: req.Type, PID: req.PID, ContainerID: req.ContainerID, ParentRef: host.Name, Provider: req.Provider}
	if sp.Provider == "" {
		sp.Provider = "local"
		if sp.Type == rt.TypeContainer {
			sp.Provider = "docker"
		}
	}
	if !sp.ValidObservation() {
		return out, errors.New("expected a process PID or Docker/Podman container ID")
	}
	report, err := s.inspect(ctx, *host.ClientID, host.ID, sp, 0)
	if err != nil {
		return out, err
	}
	if report.Phase != "Running" || report.StartedAt == "" {
		return out, errors.New("workload is not running")
	}
	id := fmt.Sprintf("%s-pid-%d", host.ID, sp.PID)
	defaultName := fmt.Sprintf("process-%d-%s", sp.PID, identity.HashSecret(host.ID)[:8])
	if sp.Type == rt.TypeContainer {
		if len(report.ExternalID) != 64 || !strings.HasPrefix(report.ExternalID, sp.ContainerID) {
			return out, errors.New("invalid container identity")
		}
		sp.ContainerID = report.ExternalID
		if !sp.ValidObservation() {
			return out, errors.New("invalid container identity")
		}
		id = sp.Provider + "-" + sp.ContainerID
		defaultName = "container-" + sp.ContainerID[:12]
	} else {
		sp.Command, sp.Cwd = report.Command, report.Cwd
	}
	if len(id) > 128 {
		return out, errors.New("parent serial too long for process node ID")
	}
	now := s.Now().Unix()
	n := models.Node{Namespace: host.Namespace, ID: id, Name: req.Name, ParentNodeID: &host.ID, Type: sp.Type, Provider: sp.Provider, Owner: u.ID, CreatedBy: "ai", Phase: "Running", Spec: data(sp), CreatedAt: now, UpdatedAt: now,
		Status: models.NodeStatus{Generation: 1, ObservedGeneration: 1, DeviceID: *host.ClientID, Report: rt.Report{StartedAt: report.StartedAt, ExternalID: report.ExternalID}}}
	if n.Name == "" {
		n.Name = defaultName
	}
	err = s.DB.Tx(ctx, func(tx *gorm.DB) error {
		current, err := s.reportHost(ctx, tx, u, conversation)
		if err != nil {
			return err
		}
		if current.ID != host.ID || *current.ClientID != *host.ClientID {
			return database.ErrResourceConflict
		}
		n.Category = current.Category
		var existing models.Node
		err = tx.Where("namespace=? AND id=?", n.Namespace, n.ID).Take(&existing).Error
		if err == nil {
			if existing.ParentNodeID == nil || *existing.ParentNodeID != host.ID || existing.Owner != u.ID || existing.Status.Report.StartedAt == "" || existing.Status.DeviceID != n.Status.DeviceID || existing.Phase != "Running" {
				return database.ErrResourceConflict
			}
			if existing.Status.Report.StartedAt == report.StartedAt {
				if err := s.CheckReportActor(ctx, tx, existing); err != nil {
					return err
				}
				out = sdk.ReportedNode{NodeID: id, Name: existing.Name, ParentNodeID: host.ID}
				return nil
			}
			// Let reconciliation retire a previous incarnation before a new report.
			// A delayed report must never replace a newer registration.
			return errors.New("previous workload is being retired, retry after cleanup")
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		payload := map[string]string{"parentNodeID": host.ID, "name": n.Name, "startedAt": report.StartedAt}
		op, err := s.begin(ctx, tx, u, n, "report", "", payload)
		if err != nil {
			return err
		}
		n.Status.OperationID = op.ID
		if err = s.Operations.Start(ctx, tx, op.ID); err != nil {
			return err
		}
		if err = database.InsertNode(tx, &n); err != nil {
			return err
		}
		meta := database.ResourceWrite{Name: n.Name, Labels: "{}", Annotations: "{}"}
		if err = meta.Save(tx, n.Namespace, permission.Node, id); err != nil {
			return err
		}
		out = sdk.ReportedNode{NodeID: id, Name: n.Name, ParentNodeID: host.ID}
		return s.Operations.Finish(ctx, tx, op.ID, nil, "")
	})
	return out, err
}

func (s *Service) CheckReportActor(ctx context.Context, tx *gorm.DB, n models.Node) error {
	p, err := s.Operations.Runs.AccessForRequestIn(ctx, tx, access.Credential(ctx))
	if err != nil || p.Preparing || p.DeviceID != n.Status.DeviceID || p.UserID != n.Owner || p.DeviceUserID != n.Owner || p.Claims.ConversationID == "" || p.RunID == "" {
		return access.ErrAccess
	}
	var op models.Operation
	if err := tx.Where("namespace=? AND id=? AND resource_type='node' AND resource_id=? AND action='report' AND actor_type='agent' AND actor_id=?", n.Namespace, n.Status.OperationID, n.ID, p.Claims.AgentID).Take(&op).Error; err != nil {
		return access.ErrAccess
	}
	conversation := op.ExecutorConversationID
	if conversation == "" {
		conversation = op.CoordinatorConversationID
	}
	if conversation != p.Claims.ConversationID {
		return access.ErrAccess
	}
	return nil
}

// A stopped workload is distinct from an unreachable Client. Only confirmed
// exits or a different start time authorize removing its routes.
func (s *Service) CheckWorkload(ctx context.Context, n models.Node, port int) error {
	if n.Status.Report.StartedAt == "" || n.Phase != "Running" || n.ParentNodeID == nil {
		return database.ErrNotFound
	}
	report, err := s.inspect(ctx, n.Status.DeviceID, n.ID, Spec(n), port)
	if err != nil {
		return err
	}
	if report.Phase == "Stopped" || report.StartedAt != "" && report.StartedAt != n.Status.Report.StartedAt {
		return errExited
	}
	if report.Phase != "Running" || report.StartedAt == "" || report.ExternalID != n.Status.Report.ExternalID {
		return errors.New("workload unavailable")
	}
	return nil
}

var errExited = errors.New("workload has exited")

func (s *Service) ReapReported(ctx context.Context) error {
	var nodes []models.Node
	if err := s.DB.Connection().WithContext(ctx).Where("parent_node_id IS NOT NULL AND created_by=? AND controllable=? AND phase=?", "ai", false, "Running").Find(&nodes).Error; err != nil {
		return err
	}
	var failures error
	for _, n := range nodes {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if n.Status.Report.StartedAt == "" {
			continue
		}
		scoped := workspace.WithID(ctx, n.Namespace)
		if !errors.Is(s.CheckWorkload(scoped, n, 0), errExited) {
			continue
		}
		err := s.DB.Tx(scoped, func(tx *gorm.DB) error {
			var current models.Node
			if err := tx.Where("namespace=? AND id=?", n.Namespace, n.ID).Take(&current).Error; err != nil {
				return err
			}
			if current.Status.OperationID != n.Status.OperationID || current.Phase != "Running" {
				return nil
			}
			if err := s.ReportedIngress.RemoveReportedPorts(scoped, tx, current); err != nil {
				return err
			}
			if err := s.free(scoped, tx, current); err != nil {
				return err
			}
			payload, _ := json.Marshal(map[string]string{"name": n.Name, "startedAt": n.Status.Report.StartedAt})
			if err := s.Operations.RecordSystem(scoped, tx, "node-runtime", operation.Input{ResourceType: "node", ResourceID: n.ID, Action: "exit", Request: payload}); err != nil {
				return err
			}
			return s.remove(scoped, tx, current)
		})
		if err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		s.ReportedIngress.ReportedPortsChanged(n)
	}
	return failures
}
