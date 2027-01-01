package node

import (
	"context"
	"encoding/json"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/nodequery"
)

// Project current Device observations without duplicating credentials or
// requiring a second write for every heartbeat.
func (s *Service) Statuses(ctx context.Context, u sdk.User, nodes []models.Node) (map[string]map[string]any, error) {
	out := map[string]map[string]any{}
	var ids []string
	for _, n := range nodes {
		v := map[string]any{"phase": n.Phase, "generation": n.Status.Generation, "observedGeneration": n.Status.ObservedGeneration, "runtimeRevision": n.Status.RuntimeRevision, "ports": []models.NodePort{}, "expiresAt": n.ExpiresAt, "containers": []any{}, "connections": []any{}, "components": []any{}, "harnesses": []any{}, "capabilities": map[string]bool{}}
		if n.CreatedBy == "system" {
			v["system"] = true
			if n.Status.Process != nil {
				v["process"] = s.processes.info(n, true)
			}
		}
		if resource(n).Manage(u) {
			ids = append(ids, n.ID)
			var caps []string
			if n.Capabilities != "" {
				if err := json.Unmarshal([]byte(n.Capabilities), &caps); err != nil {
					return nil, err
				}
			}
			for _, c := range caps {
				if c == "node-docker" || c == "node-podman" {
					v["capabilities"].(map[string]bool)[c[5:]] = true
				}
			}
			v["operationID"] = n.Status.OperationID
			v["owner"] = n.Owner
			v["sn"] = n.ID
			if n.Status.CloudIdentity != nil {
				v["externalIdentity"] = n.Status.CloudIdentity
			}
			if n.Controllable {
				v["bindings"] = n.Status.Report.Ports
				v["externalID"] = n.Status.Report.ExternalID
			}
		}
		v["controllable"], v["schedulable"] = n.Controllable, n.Schedulable
		if n.Status.Report.Members != nil {
			v["containers"] = n.Status.Report.Members
		}
		if n.Status.Conditions != nil {
			v["conditions"] = n.Status.Conditions
		}
		out[n.ID] = v
	}
	db := s.DB.Connection().WithContext(ctx)
	ns := workspace.ID(ctx)
	for len(nodes) > 0 {
		take := min(300, len(nodes))
		batch := make([]string, take)
		for i, n := range nodes[:take] {
			batch[i] = n.ID
		}
		nodes = nodes[take:]
		var ports []models.NodePort
		if err := db.Where("namespace=? AND node_id IN ? AND declared=?", ns, batch, true).Order("node_id, port, protocol").Find(&ports).Error; err != nil {
			return nil, err
		}
		for _, p := range ports {
			v := out[p.NodeID]
			p.Ready = v["phase"] == "Running"
			v["ports"] = append(v["ports"].([]models.NodePort), p)
		}
	}
	for len(ids) > 0 {
		take := min(300, len(ids))
		var devices []nodequery.Client
		if err := nodequery.Clients(db, ns).Select("id,node_id,status,target_locked,client_version,hostname,sn,local_ip,public_ipv4,public_ipv6,last_seen_at,metrics").Where("node_id IN ?", ids[:take]).Order("last_seen_at ASC,id").Find(&devices).Error; err != nil {
			return nil, err
		}
		ids = ids[take:]
		refs := map[string]string{}
		var dids []string
		for _, d := range devices {
			v := out[*d.NodeID]
			dids = append(dids, d.ID)
			refs[d.ID] = *d.NodeID
			v["connections"] = append(v["connections"].([]any), map[string]any{"deviceID": d.ID, "pending": d.Status == sdk.DevicePending, "targetLocked": d.TargetLocked, "connected": d.Status == sdk.DeviceOnline, "lastSeenAt": d.LastSeenAt})
			if d.Status == sdk.DevicePending {
				continue
			}
			v["components"] = append(v["components"].([]any), map[string]any{"kind": "client", "deviceID": d.ID, "version": d.ClientVersion, "running": d.Status == sdk.DeviceOnline, "source": "heartbeat"})
			if d.Status == sdk.DeviceOnline && v["phase"] == "Unknown" {
				v["phase"] = "Running"
			}
			if d.SN != "" {
				v["sn"] = d.SN
			}
			v["hostname"], v["publicIPv4"], v["publicIPv6"] = d.Hostname, d.PublicIPv4, d.PublicIPv6
			if json.Valid([]byte(d.LocalIP)) {
				v["localIP"] = json.RawMessage(d.LocalIP)
			}
			if d.Metrics != nil && json.Valid([]byte(*d.Metrics)) {
				v["metrics"] = json.RawMessage(*d.Metrics)
			}
		}
		if len(dids) == 0 {
			continue
		}
		var hs []models.DeviceHarness
		if err := db.Select("device_id,harness,available").Where("namespace=? AND device_id IN ?", ns, dids).Order("device_id,harness").Find(&hs).Error; err != nil {
			return nil, err
		}
		for _, h := range hs {
			v := out[refs[h.DeviceID]]
			v["harnesses"] = append(v["harnesses"].([]any), map[string]any{"deviceID": h.DeviceID, "name": h.Harness, "available": h.Available != 0})
		}
	}
	return out, nil
}

func (s *Service) Connected(ctx context.Context, n models.Node, id string) error {
	var count int64
	err := nodequery.Clients(s.DB.Connection().WithContext(ctx), workspace.ID(ctx)).Where("id=? AND node_id=?", id, n.ID).Count(&count).Error
	if err != nil {
		return err
	}
	if count == 0 {
		return database.ErrNotFound
	}
	return nil
}
