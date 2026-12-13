package controller

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/memory-co/agentuse/internal/adapterarchive"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/hub"
	harnessservice "github.com/memory-co/agentuse/server/internal/service/harness"
)

func (s *Server) handleHarnessCatalog(w http.ResponseWriter, r *http.Request) {
	items, err := s.service.HarnessService.Catalog(r.Context())
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handlePublishHarness(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, adapterarchive.MaxArchive+(64<<10))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid harness ZIP upload")
		return
	}
	defer r.MultipartForm.RemoveAll()
	reader, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "multipart file is required")
		return
	}
	defer reader.Close()
	version, err := s.service.HarnessService.Publish(r.Context(), currentUser(r).ID, reader)
	if errors.Is(err, harnessservice.ErrConflict) || errors.Is(err, harnessservice.ErrNameUnavailable) {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, version)
}

func (s *Server) handleSelectHarness(w http.ResponseWriter, r *http.Request) {
	var input agentuse.SelectHarnessVersionRequest
	if err := readJSON(r, &input); err != nil {
		s.serviceErr(w, err)
		return
	}
	if err := s.service.HarnessService.Select(r.Context(), r.PathValue("id"), input.VersionID); err != nil {
		s.serviceErr(w, err)
		return
	}
	if transport, ok := s.cfg.ClientHandler.(*hub.Hub); ok {
		transport.NotifyHarnessSelection(workspace.ID(r.Context()))
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHarnessArchive(w http.ResponseWriter, r *http.Request) {
	release, body, err := s.service.HarnessService.Open(r.Context(), r.PathValue("version_id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	defer body.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Length", strconv.FormatInt(release.SizeBytes, 10))
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Content-Disposition", `attachment; filename="harness-`+release.Version+`.zip"`)
	_, _ = s.copyResource(w, r, body)
}
