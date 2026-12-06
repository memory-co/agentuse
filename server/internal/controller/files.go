package controller

import (
	"errors"
	"net/http"
	"strconv"

	conversationservice "github.com/memory-co/agentuse/server/internal/service/conversation"
	fileservice "github.com/memory-co/agentuse/server/internal/service/file"
)

func (s *Server) handleConversationFile(w http.ResponseWriter, r *http.Request) {
	if !s.attachmentConversation(w, r, r.Method == http.MethodPut) {
		return
	}
	if s.service.Files == nil {
		writeErr(w, 503, "file storage unavailable")
		return
	}
	a, ctx := attachmentAccess(r), r.Context()
	conversation, path := r.PathValue("id"), r.PathValue("path")
	if r.Method == http.MethodGet {
		var version int64
		if raw := r.URL.Query().Get("version"); raw != "" {
			var err error
			version, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || version < 1 {
				writeErr(w, 400, "version 必须是正整数")
				return
			}
		}
		stream, size, err := s.service.ConversationService.OpenConversationFile(ctx, a, conversation, path, version)
		if err != nil {
			s.conversationFileError(w, err)
			return
		}
		defer stream.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		_, _ = s.copyResource(w, r, stream)
		return
	}

	var expected *int64
	if raw := r.URL.Query().Get("expected_version"); raw != "" {
		version, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || version < 0 {
			writeErr(w, 400, "expected_version 必须是非负整数")
			return
		}
		expected = &version
	}
	var version int64
	var err error
	if r.Method == http.MethodPut {
		r.Body = http.MaxBytesReader(w, r.Body, s.cfg.AttachmentMaxBytes)
		version, err = s.service.ConversationService.PutConversationFile(ctx, a, conversation, path, r.Body, expected)
	} else {
		version, err = s.service.ConversationService.DeleteConversationFile(ctx, a, conversation, path, expected)
	}
	if err != nil {
		s.conversationFileError(w, err)
		return
	}
	w.Header().Set("X-File-Version", strconv.FormatInt(version, 10))
	w.WriteHeader(204)
}

func (s *Server) conversationFileError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge), errors.Is(err, conversationservice.ErrAttachmentQuota),
		errors.Is(err, conversationservice.ErrAttachmentUnauthorized), errors.Is(err, conversationservice.ErrAttachmentRun):
		if tooLarge != nil {
			err = conversationservice.ErrAttachmentQuota
		}
		s.attachmentErr(w, err)
	case errors.Is(err, fileservice.ErrVersionConflict), errors.Is(err, fileservice.ErrPathConflict):
		writeErr(w, http.StatusConflict, err.Error())
	default:
		s.serviceErr(w, err)
	}
}
