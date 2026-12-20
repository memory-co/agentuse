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
	ports, err := s.service.IngressService.VisiblePorts(r.Context(), currentUser(r), r.PathValue("id"))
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
		if err := readMessageJSON(r, req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	id := r.PathValue("id")
	port, err := s.service.IngressService.ChangePort(r.Context(), currentUser(r), id, r.PathValue("port_id"), req)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	ws := workspace.ID(r.Context())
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

func (s *Server) refreshDevicePorts(ws, id string) {
	if s.cfg.Proxy == nil {
		return
	}
	if err := s.cfg.Proxy.RefreshPorts(ws, id); err != nil {
		s.log.Printf("refresh device previews %s: %v", id, err)
	}
	if transport, ok := s.cfg.ClientHandler.(*hub.Hub); ok {
		transport.NotifyPorts(id)
	}
}

func (s *Server) handleDevicePortHistory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.proxyActor(w, r) {
		return
	}
	events, err := s.service.IngressService.PortHistory(r.Context(), currentUser(r), r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, events)
}

func (s *Server) handleRunPorts(w http.ResponseWriter, r *http.Request) {
	if currentSource(r) == nil {
		writeErr(w, http.StatusForbidden, "active execution required")
		return
	}
	if !s.proxyRequest(w, r) {
		return
	}
	ctx, u, id := r.Context(), currentUser(r), r.PathValue("id")
	ds := s.service.IngressService
	if r.Method == http.MethodGet {
		ports, err := ds.ListRunPorts(ctx, u, id)
		if err != nil {
			s.serviceErr(w, err)
			return
		}
		for i := range ports {
			s.cfg.Proxy.DescribePort(workspace.ID(ctx), &ports[i])
		}
		writeJSON(w, http.StatusOK, ports)
		return
	}
	var p agentuse.DevicePort
	var err error
	if portID := r.PathValue("port_id"); portID != "" {
		p, err = ds.CloseRunPort(ctx, u, id, portID)
	} else {
		var req agentuse.OpenRunPortRequest
		if err := readJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		p, err = ds.OpenRunPort(ctx, u, id, req)
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	s.cfg.Proxy.DescribePort(workspace.ID(ctx), &p)
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleReportRunNode(w http.ResponseWriter, r *http.Request) {
	if currentSource(r) == nil {
		writeErr(w, 403, "active execution required")
		return
	}
	var req agentuse.ReportRunNodeRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	result, err := s.service.NodeService.ReportRunNode(r.Context(), currentUser(r), r.PathValue("id"), req)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 200, result)
}
