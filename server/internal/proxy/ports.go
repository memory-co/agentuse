package proxy

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/memory-co/agentuse/internal/proxywire"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

// Managed previews exist only while a managed data connection is registered.
// The tunnel alone cannot create a preview or change its access grants.
func (s *Server) applyPortsLocked(key deviceKey, owner string, ports []agentuse.DevicePort, access map[string][]agentuse.AccessGrant) error {
	next := make(map[string]agentuse.DevicePort, len(ports))
	for _, port := range ports {
		next[port.ID] = port
	}
	for id, p := range s.previews {
		if p.key.deviceKey != key {
			continue
		}
		port, ok := next[id]
		if !ok || port.Workload != p.workload || port.ExpiresAt != p.expiresAt || owner != p.owner || proxywire.PortName(port.Port) != p.key.name {
			// Cancel streams, cookies and unredeemed tickets before reusing the ID.
			s.removeLocked(id, p)
		} else {
			if !slices.Equal(access[id], p.access) {
				s.replaceAccessLocked(p, access[id], "")
			}
			p.info.Name = port.Name
			delete(next, id)
		}
	}
	if len(s.previews)+len(next) > maxPreviews {
		return ErrCapacity
	}
	for id, port := range next {
		var ctx context.Context
		var cancel context.CancelFunc
		if port.ExpiresAt > 0 {
			ctx, cancel = context.WithDeadline(s.ctx, time.Unix(port.ExpiresAt, 0))
		} else {
			ctx, cancel = context.WithCancel(s.ctx)
		}
		info := Preview{ID: id, DeviceID: key.id, Name: port.Name, URL: s.portURL(id)}
		s.previews[id] = &previewEntry{workload: port.Workload, access: access[id], key: forwardKey{key, proxywire.PortName(port.Port)}, owner: owner, info: info, expiresAt: port.ExpiresAt, ctx: ctx, cancel: cancel}
	}
	return nil
}

func (s *Server) RefreshPorts(workspaceID, deviceID string) error {
	key := deviceKey{workspaceID, deviceID, true}
	s.registryMu.Lock()
	defer s.registryMu.Unlock()
	s.mu.Lock()
	d := s.tunnels[key]
	s.mu.Unlock()
	if d == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, proxywire.DialTimeout)
	defer cancel()
	ports, access, err := s.service.IngressService.ProxyPorts(workspace.WithID(ctx, workspaceID), deviceID)
	s.mu.Lock()
	if s.tunnels[key] != d {
		s.mu.Unlock()
		return nil
	}
	if err == nil {
		err = s.applyPortsLocked(key, d.owner, ports, access)
	}
	if err != nil {
		// Revoke stale access. Reconnection will load a fresh snapshot.
		s.clearPreviewsLocked(key)
	}
	s.mu.Unlock()
	if err != nil {
		d.session.Close()
	}
	return err
}

func (s *Server) portURL(id string) string {
	if s.domain == "" {
		return s.origin + s.previewPath(id)
	}
	return fmt.Sprintf("https://%s.%s/", id, s.domain)
}

func (s *Server) DescribePort(workspaceID string, p *agentuse.DevicePort) {
	if !p.Enabled {
		return
	}
	if p.AccessRole != permission.Viewer {
		p.URL = s.portURL(p.ID)
	}
	key := deviceKey{workspaceID, p.DeviceID, true}
	s.mu.Lock()
	defer s.mu.Unlock()
	tunnel := s.tunnels[key]
	preview := s.previews[p.ID]
	p.Online = tunnel != nil && preview != nil && preview.ctx.Err() == nil && preview.key.deviceKey == key &&
		preview.key.name == proxywire.PortName(p.Port) && tunnel.targets[preview.key.name] != nil
}
