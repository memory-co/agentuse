package database

import (
	"encoding/json"
	"errors"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/identity"
	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// CreateProcessNode is used both by the migration and by nodeService in the
// owner's metadata transaction. There is one local host per namespace.
func CreateProcessNode(tx *gorm.DB, ns, owner string, ref models.ProcessRef, enabled bool, now int64) (models.Node, error) {
	var host models.Node
	err := tx.Where("namespace=? AND created_by=? AND type IN ? AND parent_node_id IS NULL", ns, "system", []string{rt.TypeMachine, rt.TypeContainer}).Take(&host).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		host = models.Node{Namespace: ns, ID: identity.NewID("server-"), Name: "agentuse-server", Owner: owner, CreatedBy: "system", Type: rt.TypeMachine, Provider: "local", Phase: "Running", CreatedAt: now, UpdatedAt: now, Status: models.NodeStatus{Generation: 1, ObservedGeneration: 1}}
		var count int64
		if err := tx.Model(&models.Node{}).Where("namespace=? AND name=?", ns, host.Name).Count(&count).Error; err != nil {
			return models.Node{}, err
		}
		if count > 0 {
			host.Name = host.ID
		}
		err = InsertNode(tx, &host)
	}
	if err != nil {
		return models.Node{}, err
	}
	sp := rt.Spec{Type: rt.TypeProcess, Provider: "local", ParentRef: host.Name, DesiredState: "Stopped", RestartPolicy: "Always"}
	phase := "Stopped"
	if enabled {
		sp.DesiredState = "Running"
		phase = "Pending"
	}
	raw, err := json.Marshal(sp)
	if err != nil {
		return models.Node{}, err
	}
	spec := models.JSON(raw)
	id := identity.NewID("process-")
	name := ref.Kind + "-" + ref.Name
	name = name[:min(len(name), 54)] + "-" + id[len(id)-8:]
	n := models.Node{Namespace: ns, ID: id, Name: name, Owner: owner, CreatedBy: "system", ParentNodeID: &host.ID, Type: rt.TypeProcess, Provider: "local", Controllable: true, Spec: &spec, Phase: phase, CreatedAt: now, UpdatedAt: now, Status: models.NodeStatus{Generation: 1, Process: &ref}}
	if !enabled {
		n.Status.ObservedGeneration = n.Status.Generation
	}
	err = InsertNode(tx, &n)
	return n, err
}

// Placement is immutable once created. Moving a workload requires a new UID.
func InsertNode(tx *gorm.DB, n *models.Node) error {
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
