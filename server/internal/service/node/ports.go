package node

import (
	"errors"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/identity"
	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// The node owns declared ports. Leave unchanged rows and their IDs intact.
// Save rejects spec changes while ingress routes are attached.
func (s *Service) syncPorts(tx *gorm.DB, n models.Node, sp rt.Spec) error {
	var prior []models.NodePort
	if err := tx.Where("namespace=? AND node_id=? AND declared=?", n.Namespace, n.ID, true).Find(&prior).Error; err != nil {
		return err
	}
	type declaration struct {
		member string
		port   rt.Port
	}
	existing := make(map[declaration]string, len(prior))
	for _, p := range prior {
		existing[declaration{p.ContainerName, rt.Port{Name: p.Name, Protocol: p.Protocol, Port: p.ContainerPort}}] = p.ID
	}
	var added []models.NodePort
	add := func(member string, list []rt.Port) {
		for _, p := range list {
			key := declaration{member, p}
			if _, ok := existing[key]; ok {
				delete(existing, key)
				continue
			}
			added = append(added, models.NodePort{
				ID: identity.NewID("port_"), Namespace: n.Namespace, NodeID: n.ID, Declared: true,
				Name: p.Name, Protocol: p.Protocol, ContainerPort: p.Port, ContainerName: member,
			})
		}
	}
	add("", sp.Ports)
	for _, c := range sp.Members() {
		add(c.Name, c.Ports)
	}
	if len(existing) > 0 {
		ids := make([]string, 0, len(existing))
		for _, id := range existing {
			ids = append(ids, id)
		}
		if err := tx.Delete(&models.NodePort{}, "namespace=? AND node_id=? AND id IN ?", n.Namespace, n.ID, ids).Error; err != nil {
			return err
		}
	}
	if len(added) > 0 {
		return tx.Create(&added).Error
	}
	return nil
}

// TargetForPreview reuses the physical TCP endpoint, including one declared by the node.
func (s *Service) TargetForPreview(tx *gorm.DB, ns, nodeID, name string, port int) (string, error) {
	var p models.NodePort
	err := tx.Where("namespace=? AND node_id=? AND protocol=? AND port=?", ns, nodeID, "TCP", port).Take(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		p = models.NodePort{ID: identity.NewID("port_"), Namespace: ns, NodeID: nodeID, Name: name, Protocol: "TCP", ContainerPort: port}
		err = tx.Create(&p).Error
	} else if err == nil && !p.Declared && p.Name != name {
		err = tx.Model(&p).Update("name", name).Error
	}
	return p.ID, err
}

func (s *Service) ReleasePreviewTarget(tx *gorm.DB, ns, nodeID, id string) error {
	refs := tx.Model(&models.Ingress{}).Select("1").Where("namespace=? AND node_id=? AND port_id=?", ns, nodeID, id)
	return tx.Where("namespace=? AND node_id=? AND id=? AND declared=? AND NOT EXISTS (?)", ns, nodeID, id, false, refs).Delete(&models.NodePort{}).Error
}
