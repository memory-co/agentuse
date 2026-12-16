package controller

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/export"
)

func exportError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, export.ErrConflict):
		writeErr(w, 409, "当前任务状态不允许此操作，请刷新导出列表")
	case errors.Is(err, database.ErrNotFound):
		writeErr(w, 404, "导出记录不存在")
	default:
		writeErr(w, 500, "无法处理导出请求")
	}
}

func (s *Server) handleListExports(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.service.ExportService.List(r.Context())
	if err != nil {
		exportError(w, err)
		return
	}
	writeJSON(w, 200, jobs)
}

func (s *Server) handleCreateExport(w http.ResponseWriter, r *http.Request) {
	var req agentuse.CreateServerExportRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	j, err := s.service.ExportService.Start(r.Context(), currentUser(r).ID, req.IncludeAttachments)
	if err != nil {
		exportError(w, err)
		return
	}
	w.Header().Set("Location", "/api/exports/"+j.ID)
	writeJSON(w, 202, j)
}

func (s *Server) handleGetExport(w http.ResponseWriter, r *http.Request) {
	j, err := s.service.ExportService.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		exportError(w, err)
		return
	}
	writeJSON(w, 200, j)
}

func (s *Server) handleDeleteExport(w http.ResponseWriter, r *http.Request) {
	if err := s.service.ExportService.Delete(r.Context(), r.PathValue("id")); err != nil {
		exportError(w, err)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) handleDownloadExport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	stream, size, err := s.service.ExportService.Download(r.Context(), id)
	if err != nil {
		exportError(w, err)
		return
	}
	defer stream.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="agentuse-export-`+id+`.zip"`)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	_, _ = io.Copy(w, stream)
}
