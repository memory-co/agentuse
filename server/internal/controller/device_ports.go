package controller

import (
	"net/http"

	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/hub"
)

func (s *Server) handleDevicePorts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.proxyActor(w, r) {
		return
	}
	ports, err := s.service.DeviceService.VisiblePorts(r.Context(), currentUser(r), r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	if s.cfg.Proxy != nil {
		for i := range ports {
			s.cfg.Proxy.DescribePort(workspace.ID(r.Context()), &ports[i])
		}
	}
	writeJSON(w, http.StatusOK, agentuse.DevicePorts{Available: s.cfg.Proxy != nil, Ports: ports})
}

func (s *Server) handleChangeDevicePort(w http.ResponseWriter, r *http.Request) {
	if !s.proxyRequest(w, r) {
		return
	}
	var req *agentuse.DevicePortRequest
	if r.Method != http.MethodDelete {
		req = new(agentuse.DevicePortRequest)
		if err := readJSON(r, req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	id := r.PathValue("id")
	port, err := s.service.DeviceService.ChangePort(r.Context(), currentUser(r), id, r.PathValue("port_id"), req)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	ws := workspace.ID(r.Context())
	if err := s.cfg.Proxy.RefreshPorts(ws, id); err != nil {
		s.log.Printf("refresh device previews %s: %v", id, err)
	}
	if transport, ok := s.cfg.ClientHandler.(*hub.Hub); ok {
		transport.NotifyPorts(id)
	}
	if req == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.cfg.Proxy.DescribePort(ws, &port)
	status := http.StatusOK
	if r.Method == http.MethodPost {
		status = http.StatusCreated
	}
	writeJSON(w, status, port)
}
