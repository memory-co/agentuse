package database

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Import previously verified links, never infer ownership from an observed SN.
// Keep the source tables until every row and dependent reference is copied.
func mergeRegistrations(tx *gorm.DB) error {
	var clients []legacyClient
	var nodes []legacyNode
	if err := tx.Find(&clients).Error; err != nil {
		return err
	}
	if err := tx.Find(&nodes).Error; err != nil {
		return err
	}
	type ref struct{ ns, id string }
	byID := make(map[ref]*models.Node)
	original := map[string]ref{}
	names := map[ref]bool{}
	for _, old := range nodes {
		st := old.Status
		st.Generation, st.ObservedGeneration = old.Generation, old.ObservedGeneration
		if old.ExternalIdentity != nil {
			if err := json.Unmarshal([]byte(*old.ExternalIdentity), &st.CloudIdentity); err != nil {
				return err
			}
		}
		if old.Conditions != nil {
			if err := json.Unmarshal([]byte(*old.Conditions), &st.Conditions); err != nil {
				return err
			}
		}
		spec := map[string]json.RawMessage{}
		if old.Spec != nil {
			if err := json.Unmarshal([]byte(*old.Spec), &spec); err != nil {
				return err
			}
		}
		delete(spec, "management")
		spec["deletionPolicy"], _ = json.Marshal(old.DeletionPolicy)
		if old.DesiredState != "" {
			spec["desiredState"], _ = json.Marshal(old.DesiredState)
		}
		if old.TTLMinutes != nil {
			spec["ttlMinutes"], _ = json.Marshal(old.TTLMinutes)
		}
		b, _ := json.Marshal(spec)
		raw := models.JSON(b)
		sn := protocol.CanonicalSN(old.SN, old.Type == rt.TypeContainer)
		if old.Type == rt.TypeMachine && len(st.CloudIdentity) == 5 {
			v := st.CloudIdentity
			sn = protocol.CloudSN(v[0], v[1], v[2], v[4])
		}
		if sn == "" || old.Management == "managed" {
			sn = old.ID
		} // preserve existing runtime labels
		n := &models.Node{ID: sn, Namespace: old.Namespace, Name: old.Name, Owner: old.Owner, ParentNodeID: old.ParentNodeID, Type: old.Type, Provider: old.Provider, CloudProfileRef: old.CloudProfileRef, Controllable: old.Management == "managed", CreatedBy: "human", Phase: old.Phase, Status: st, Spec: &raw, Hostname: old.Hostname, PublicIPv4: old.PublicIPv4, PublicIPv6: old.PublicIPv6, Metrics: old.Metrics, ExpiresAt: old.ExpiresAt, CreatedAt: old.CreatedAt, UpdatedAt: old.UpdatedAt}
		if old.CreatedByRunID != nil {
			n.CreatedBy = "ai"
		}
		if old.LocalIP != nil {
			n.LocalIP = *old.LocalIP
		}
		if old.Ports != nil {
			var ports []models.NodePort
			if err := json.Unmarshal([]byte(*old.Ports), &ports); err != nil {
				return err
			}
			for _, p := range ports {
				p.Namespace, p.NodeID, p.Declared = old.Namespace, n.ID, true
				if err := tx.Create(&p).Error; err != nil {
					return err
				}
			}
		}
		original[old.ID] = ref{old.Namespace, old.ID}
		byID[original[old.ID]] = n
		names[ref{old.Namespace, old.Name}] = true
	}
	var pending []models.NodePending
	for _, c := range clients {
		if c.PublicKeyHash == nil {
			return fmt.Errorf("registration %s has no key, reset or delete before migration", c.ID)
		}
		var n *models.Node
		if c.NodeID != nil {
			n = byID[ref{c.Namespace, *c.NodeID}]
			if n == nil || n.Owner != c.UserID || n.ClientID != nil {
				return fmt.Errorf("resolve conflicting enrollment for %s before migration", c.ID)
			}
		}
		if c.Status == "pending" {
			p := models.NodePending{ClientID: c.ID, ClientPublicKeyHash: *c.PublicKeyHash, Namespace: c.Namespace, Owner: c.UserID, Category: c.Category, Name: string(c.Name), CreatedAt: c.CreatedAt, ExpiresAt: c.CreatedAt + 86400}
			if n != nil {
				p.TargetNodeID = &n.ID
			}
			pending = append(pending, p)
			continue
		}
		if n == nil {
			kind := rt.TypeMachine
			if strings.HasPrefix(c.SN, "container:") {
				kind = rt.TypeContainer
			}
			sn := protocol.CanonicalSN(c.SN, kind == rt.TypeContainer)
			if sn == "" {
				sn = protocol.CanonicalSN(c.ID, kind == rt.TypeContainer)
			}
			name := string(c.Name)
			if name == "" || names[ref{c.Namespace, name}] {
				name = sn
			}
			n = &models.Node{ID: sn, Namespace: c.Namespace, Name: name, Owner: c.UserID, Type: kind, Provider: "local", CreatedBy: "human", CreatedAt: c.CreatedAt, UpdatedAt: time.Now().Unix(), Status: models.NodeStatus{Generation: 1, ObservedGeneration: 1}}
			if byID[ref{c.Namespace, sn}] != nil {
				return fmt.Errorf("conflicting serial %s in namespace %s", sn, c.Namespace)
			}
			byID[ref{c.Namespace, sn}] = n
			names[ref{c.Namespace, name}] = true
		}
		n.ClientID, n.ClientPublicKeyHash = &c.ID, c.PublicKeyHash
		n.ClientStatus, n.ClientLastSeenAt, n.ClientVersion, n.Schedulable = "offline", c.LastSeenAt, c.ClientVersion, true
		n.Hostname, n.LocalIP, n.PublicIPv4, n.PublicIPv6, n.Metrics, n.Category = c.Hostname, c.LocalIP, c.PublicIPv4, c.PublicIPv6, c.Metrics, c.Category
	}
	for k, n := range byID {
		if n.ParentNodeID != nil {
			parent := byID[ref{k.ns, *n.ParentNodeID}]
			if parent == nil {
				return fmt.Errorf("unknown parent for %s", k.id)
			}
			n.ParentNodeID = &parent.ID
		}
		if err := tx.Create(n).Error; err != nil {
			return fmt.Errorf("import node %s: %w", k.id, err)
		}
		if k.id != n.ID {
			for _, q := range []string{"UPDATE v2_resource_metadata SET resource_id=? WHERE namespace=? AND resource='nodes' AND resource_id=?", "UPDATE v2_resource_permissions SET resource_id=? WHERE namespace=? AND resource_type='nodes' AND resource_id=?", "UPDATE v2_operations SET resource_id=? WHERE namespace=? AND resource_type='node' AND resource_id=?", "UPDATE v2_ingresses SET node_id=? WHERE namespace=? AND node_id=?"} {
				if err := tx.Exec(q, n.ID, k.ns, k.id).Error; err != nil {
					return err
				}
			}
		}
		if err := tx.Create(&models.NodeClosure{Namespace: k.ns, AncestorID: n.ID, DescendantID: n.ID}).Error; err != nil {
			return err
		}
	}
	var paths []legacyNodeClosure
	if err := tx.Where("depth>0").Find(&paths).Error; err != nil {
		return err
	}
	for _, p := range paths {
		k := original[p.DescendantID]
		n := byID[k]
		if n == nil {
			return fmt.Errorf("unknown descendant %s", p.DescendantID)
		}
		parent := byID[ref{k.ns, p.AncestorID}]
		if parent == nil {
			return fmt.Errorf("invalid ancestry for %s", n.ID)
		}
		if err := tx.Create(&models.NodeClosure{Namespace: k.ns, AncestorID: parent.ID, DescendantID: n.ID, Depth: p.Depth}).Error; err != nil {
			return err
		}
	}
	if len(pending) > 0 {
		if err := tx.CreateInBatches(pending, 100).Error; err != nil {
			return err
		}
	}
	return importPortData(tx)
}

// Keep provider fields intact, even when this server doesn't recognize them.
func mergeNodeStatus(runtime string, revision int64) (string, error) {
	var fields map[string]json.RawMessage
	if runtime != "" {
		if err := json.Unmarshal([]byte(runtime), &fields); err != nil {
			return "", err
		}
	}
	if fields == nil {
		fields = make(map[string]json.RawMessage)
	}
	fields["runtimeRevision"] = json.RawMessage(strconv.FormatInt(revision, 10))
	b, err := json.Marshal(fields)
	return string(b), err
}
