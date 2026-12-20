// Package ingress owns access to node ports. A preview is an agentuse-proxy
// ingress, with a stable public ID distinct from the current TCP target.
package ingress

import (
	"context"
	"time"

	"gorm.io/gorm"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/operation"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

type Service struct {
	DB    *gorm.DB
	Now   func() time.Time
	Nodes interface {
		CheckWorkload(context.Context, models.Node, int) error
		CheckReportActor(context.Context, *gorm.DB, models.Node) error
		TargetForPreview(tx *gorm.DB, ns, nodeID, name string, port int) (string, error)
		ReleasePreviewTarget(tx *gorm.DB, ns, nodeID, id string) error
	}
	Operations    *operation.Service
	Permissions   *permission.Service
	PublishChange func(sdk.Device)
	PortsChanged  func(namespace, clientID string)
}

func (s *Service) save(tx *gorm.DB, row *models.PortPreview, owner, run string) error {
	previous := row.TargetID
	target, err := s.Nodes.TargetForPreview(tx, row.Namespace, row.NodeID, row.Name, row.Port)
	if err != nil {
		return err
	}
	row.TargetID = target
	route := row.Route(owner, run)
	if previous == "" {
		return tx.Create(&route).Error
	}
	updates := map[string]any{
		"display_name": route.DisplayName, "port_id": target,
		"ttl_minutes": row.TTLMinutes, "expires_at": route.ExpiresAt, "desired_state": route.DesiredState, "phase": route.Phase,
		"updated_at": row.UpdatedAt, "conversation_id": route.ConversationID, "parent_conversation_id": route.ParentConversationID,
		"agent_id": route.AgentID, "parent_agent_id": route.ParentAgentID, "generation": gorm.Expr("generation+1"),
	}
	if err := tx.Model(&models.Ingress{}).Where("namespace=? AND id=?", row.Namespace, row.ID).Updates(updates).Error; err != nil {
		return err
	}
	if previous != target {
		return s.Nodes.ReleasePreviewTarget(tx, row.Namespace, row.NodeID, previous)
	}
	return nil
}

func (s *Service) remove(tx *gorm.DB, row models.PortPreview) error {
	if err := tx.Delete(&models.Ingress{}, "namespace=? AND id=?", row.Namespace, row.ID).Error; err != nil {
		return err
	}
	return s.Nodes.ReleasePreviewTarget(tx, row.Namespace, row.NodeID, row.TargetID)
}
