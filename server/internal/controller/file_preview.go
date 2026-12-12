package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/file"
)

// Resolve the original business resource on every request, including later
// chunks. A file_use ID, digest or cursor alone never grants access.
func (s *Server) filePreview(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		ctx := r.Context()
		ref := file.PreviewRef{Scope: file.Scope{WorkspaceID: workspace.ID(ctx), ID: r.PathValue("id")}}
		asset := r.PathValue("version") != ""
		if asset {
			version, err := s.assetRevision(r)
			if err != nil {
				s.writeAsset(w, 0, nil, err)
				return
			}
			ref.Scope.Kind, ref.UseID = models.AssetScopeKind, version.ID
		} else {
			if !s.attachmentConversation(w, r, false) {
				return
			}
			ref.Scope.Kind, ref.UseID = "conversation", r.PathValue("attachment_id")
		}
		if s.service.Files == nil {
			writeErr(w, http.StatusServiceUnavailable, "文件存储不可用")
			return
		}
		err := s.servePreview(w, r, ref, kind)
		switch {
		case err == nil:
		case errors.Is(err, file.ErrPreviewRequest):
			writeErr(w, 400, "预览参数或文件类型不匹配")
		case errors.Is(err, file.ErrRange):
			writeErr(w, 416, "请求范围超出文件大小")
		case errors.Is(err, file.ErrPreviewFormat), errors.Is(err, file.ErrPreviewLimit):
			writeErr(w, 422, "文件格式无效或超出预览限制")
		case asset:
			s.writeAsset(w, 0, nil, err)
		default:
			s.attachmentErr(w, err)
		}
	}
}

func previewNumber(q url.Values, name string, fallback int64) (int64, error) {
	if !q.Has(name) {
		return fallback, nil
	}
	values := q[name]
	n, err := strconv.ParseUint(values[0], 10, 63)
	if len(values) != 1 || err != nil {
		return 0, file.ErrPreviewRequest
	}
	return int64(n), nil
}

func pdfRange(headers []string) (file.PDFRequest, error) {
	if len(headers) != 1 {
		return file.PDFRequest{}, file.ErrPreviewRequest
	}
	unit, value, _ := strings.Cut(headers[0], "=")
	left, right, _ := strings.Cut(value, "-")
	start, err1 := strconv.ParseUint(left, 10, 63)
	end, err2 := strconv.ParseUint(right, 10, 63)
	if !strings.EqualFold(unit, "bytes") || err1 != nil || err2 != nil || end < start || end-start >= file.MaxPDFRange {
		return file.PDFRequest{}, file.ErrPreviewRequest
	}
	return file.PDFRequest{Offset: int64(start), Length: int64(end-start) + 1}, nil
}

func (s *Server) servePreview(w http.ResponseWriter, r *http.Request, ref file.PreviewRef, kind string) error {
	ctx, files, db := r.Context(), s.service.Files, s.service.DB
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return file.ErrPreviewRequest
	}
	var result any
	switch kind {
	case "":
		result, err = files.CanPreview(ctx, db, ref)
	case "text":
		offset, e := previewNumber(q, "offset", 0)
		if e != nil {
			return e
		}
		limit, e := previewNumber(q, "limit", file.DefaultTextLimit)
		if e != nil || limit == 0 {
			return file.ErrPreviewRequest
		}
		result, err = files.PreviewText(ctx, db, ref, file.TextRequest{Offset: offset, Limit: limit})
	case "zip":
		limit, e := previewNumber(q, "limit", file.DefaultZIPLimit)
		if e != nil || limit == 0 || limit > file.MaxZIPLimit || len(q["dir"]) > 1 || len(q["cursor"]) > 1 {
			return file.ErrPreviewRequest
		}
		result, err = files.PreviewZIP(ctx, db, ref, file.ZIPRequest{Dir: q.Get("dir"), Cursor: q.Get("cursor"), Limit: int(limit)})
	case "pdf":
		req, err := pdfRange(r.Header.Values("Range"))
		if err != nil {
			return err
		}
		part, err := files.PreviewPDF(ctx, db, ref, req)
		if err != nil {
			if errors.Is(err, file.ErrRange) {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", part.SizeBytes))
			}
			return err
		}
		defer part.Body.Close()
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", part.Offset, part.Offset+part.Length-1, part.SizeBytes))
		w.Header().Set("Content-Length", strconv.FormatInt(part.Length, 10))
		w.WriteHeader(http.StatusPartialContent)
		if _, err := s.copyResource(w, r, part.Body); err != nil && ctx.Err() == nil {
			s.log.Printf("PDF preview: %v", err)
		}
		return nil
	}
	if err != nil {
		return err
	}
	if !resourceCredential(r) {
		writeJSON(w, 200, result)
		return nil
	}
	// Recheck a Run ticket before sending bytes and during slow transfers.
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if _, err := s.copyResource(w, r, bytes.NewReader(data)); err != nil && ctx.Err() == nil {
		s.log.Printf("file preview: %v", err)
	}
	return nil
}
