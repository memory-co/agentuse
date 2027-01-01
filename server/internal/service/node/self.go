package node

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

// EnsureSelf establishes the system host before process recovery. A serial
// collision with a user-owned node must never grant access to the server.
func (s *Service) EnsureSelf(ctx context.Context, self securews.Enrollment, owner string, keyHash string, now int64) (models.Node, error) {
	var n models.Node
	if self.SN == "" {
		return n, errors.New("missing Server serial")
	}
	kind := rt.TypeMachine
	if self.Container {
		kind = rt.TypeContainer
	}
	host, _ := os.Hostname()
	ns := workspace.DefaultID
	err := s.DB.Tx(ctx, func(tx *gorm.DB) error {
		err := tx.Where("namespace=? AND id=?", ns, self.SN).Take(&n).Error
		create := errors.Is(err, gorm.ErrRecordNotFound)
		if create {
			n = models.Node{ID: self.SN, Namespace: ns, Name: "agentuse-server", Owner: owner, Type: kind, Provider: "local", CreatedBy: "system", CreatedAt: now, Status: models.NodeStatus{Generation: 1, ObservedGeneration: 1}}
			var count int64
			if err := tx.Model(&models.Node{}).Where("namespace=? AND name=?", ns, n.Name).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				n.Name = n.ID
			}
		} else if err != nil {
			return err
		} else if n.CreatedBy != "system" || n.Provider != "local" || n.Type != kind || n.ParentNodeID != nil {
			return database.ErrResourceConflict
		}
		n.Phase, n.Hostname, n.UpdatedAt = "Running", host, now
		n.Schedulable = keyHash != ""
		n.ClientID, n.ClientPublicKeyHash, n.ClientStatus = nil, nil, ""
		if keyHash != "" {
			id := fmt.Sprintf("self-%x", sha256.Sum256([]byte(self.SN)))[:29]
			n.ClientID, n.ClientPublicKeyHash, n.ClientStatus = &id, &keyHash, "offline"
		}
		if create {
			return database.InsertNode(tx, &n)
		}
		return tx.Model(&n).Select("Phase", "Hostname", "UpdatedAt", "Schedulable", "ClientID", "ClientPublicKeyHash", "ClientStatus").Updates(&n).Error
	})
	return n, err
}
