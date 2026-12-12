package file

import (
	"bytes"
	"context"
	"errors"
	"io"
	"unicode/utf8"

	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

const (
	previewSample    = 8 << 10
	DefaultTextLimit = 64 << 10
	MaxTextLimit     = 256 << 10
	MaxPDFRange      = 1 << 20
)

var (
	ErrPreviewRequest = errors.New("invalid preview parameters or file type")
	ErrPreviewFormat  = errors.New("invalid file format for preview")
	ErrPreviewLimit   = errors.New("file exceeds preview limits")
)

// PreviewRef pins an immutable revision in a business scope authorized by the caller.
type PreviewRef struct {
	Scope Scope
	UseID string
}

type PreviewInfo struct {
	CanPreview bool   `json:"can_preview"`
	SizeBytes  int64  `json:"size_bytes"`
	Kind       string `json:"kind,omitempty" enum:"text,zip,pdf"`
	Reason     string `json:"reason,omitempty" enum:"unsupported_type,invalid_format,limit_exceeded"`
}

type TextRequest struct {
	Offset int64
	Limit  int64
}
type TextChunk struct {
	Offset     int64  `json:"offset"`
	Text       string `json:"text"`
	NextOffset *int64 `json:"next_offset"`
}

type PDFRequest struct {
	Offset int64
	Length int64
}
type PDFChunk struct {
	Offset, Length, SizeBytes int64
	Body                      io.ReadCloser
}

type previewSource struct {
	backend Backend
	key     string
	size    int64
}

func (s *Service) previewSource(ctx context.Context, db *gorm.DB, ref PreviewRef) (previewSource, error) {
	var blob models.File
	err := db.WithContext(ctx).Table("file_use f").Joins(database.FileUseBlobJoin).
		Where("f.workspace_id=? AND f.scope_kind=? AND f.scope_id=? AND f.id=?", ref.Scope.WorkspaceID, ref.Scope.Kind, ref.Scope.ID, ref.UseID).
		Select("storage_file.*").Take(&blob).Error
	if err != nil {
		return previewSource{}, database.RecordError(err)
	}
	key, err := s.storedKey(blob)
	return previewSource{s.backend, key, blob.SizeBytes}, err
}

func (src previewSource) open(ctx context.Context, offset, length int64) (io.ReadCloser, error) {
	stream, size, err := src.backend.GetRange(ctx, src.key, offset, length)
	stream, _, err = checkStoredSize(stream, size, src.size, err)
	return stream, err
}

func (src previewSource) read(ctx context.Context, offset, length int64) ([]byte, error) {
	if length == 0 {
		return nil, nil
	}
	stream, err := src.open(ctx, offset, length)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	data := make([]byte, length)
	_, err = io.ReadFull(stream, data)
	return data, err
}

// A sample can end in the middle of a valid UTF-8 sequence. Only defer
// incomplete final characters when there are still bytes left in the file.
func textPrefix(data []byte, more bool) ([]byte, error) {
	for i := 0; i < len(data); {
		if data[i] == 0 {
			return nil, ErrPreviewFormat
		}
		r, n := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && n == 1 {
			if more && !utf8.FullRune(data[i:]) {
				return data[:i], nil
			}
			return nil, ErrPreviewFormat
		}
		i += n
	}
	return data, nil
}

func previewKind(head []byte, size int64) string {
	switch {
	case bytes.HasPrefix(head, []byte("%PDF-")):
		return "pdf"
	case bytes.HasPrefix(head, []byte("PK\x03\x04")), bytes.HasPrefix(head, []byte("PK\x05\x06")):
		return "zip"
	}
	if _, err := textPrefix(head, int64(len(head)) < size); err == nil {
		return "text"
	}
	return ""
}

func (s *Service) CanPreview(ctx context.Context, db *gorm.DB, ref PreviewRef) (PreviewInfo, error) {
	src, err := s.previewSource(ctx, db, ref)
	if err != nil {
		return PreviewInfo{}, err
	}
	head, err := src.read(ctx, 0, min(src.size, previewSample))
	if err != nil {
		return PreviewInfo{}, err
	}
	info := PreviewInfo{SizeBytes: src.size}
	kind := previewKind(head, src.size)
	switch kind {
	case "":
		info.Reason = "unsupported_type"
		return info, nil
	case "zip":
		if _, err := src.zipDirectory(ctx); err != nil {
			switch {
			case errors.Is(err, ErrPreviewFormat):
				info.Reason = "invalid_format"
			case errors.Is(err, ErrPreviewLimit):
				info.Reason = "limit_exceeded"
			default:
				return PreviewInfo{}, err
			}
			return info, nil
		}
	}
	info.CanPreview, info.Kind = true, kind
	return info, nil
}

func (s *Service) PreviewText(ctx context.Context, db *gorm.DB, ref PreviewRef, req TextRequest) (TextChunk, error) {
	if req.Limit == 0 {
		req.Limit = DefaultTextLimit
	}
	if req.Limit < utf8.UTFMax || req.Limit > MaxTextLimit || req.Offset < 0 {
		return TextChunk{}, ErrPreviewRequest
	}
	src, err := s.previewSource(ctx, db, ref)
	if err != nil {
		return TextChunk{}, err
	}
	if req.Offset > src.size {
		return TextChunk{}, ErrPreviewRequest
	}
	// Reuse the first chunk for detection, including on a direct request without a probe.
	n := min(req.Limit, src.size-req.Offset)
	headLen := min(src.size, previewSample)
	if req.Offset == 0 {
		headLen = max(headLen, n)
	}
	head, err := src.read(ctx, 0, headLen)
	if err != nil {
		return TextChunk{}, err
	}
	if previewKind(head[:min(len(head), previewSample)], src.size) != "text" {
		return TextChunk{}, ErrPreviewRequest
	}
	var part []byte
	if req.Offset+n <= headLen {
		part = head[req.Offset : req.Offset+n]
	} else {
		part, err = src.read(ctx, req.Offset, n)
		if err != nil {
			return TextChunk{}, err
		}
	}
	if len(part) > 0 && !utf8.RuneStart(part[0]) {
		return TextChunk{}, ErrPreviewRequest
	}
	part, err = textPrefix(part, req.Offset+n < src.size)
	if err != nil {
		return TextChunk{}, err
	}
	chunk := TextChunk{Offset: req.Offset, Text: string(part)}
	if next := req.Offset + int64(len(part)); next < src.size {
		chunk.NextOffset = &next
	}
	return chunk, nil
}

// PreviewPDF returns a single HTTP byte range. The caller must close Body.
func (s *Service) PreviewPDF(ctx context.Context, db *gorm.DB, ref PreviewRef, req PDFRequest) (PDFChunk, error) {
	if !validRange(req.Offset, req.Length) || req.Length > MaxPDFRange {
		return PDFChunk{}, ErrPreviewRequest
	}
	src, err := s.previewSource(ctx, db, ref)
	if err != nil {
		return PDFChunk{}, err
	}
	head, err := src.read(ctx, 0, min(src.size, 5))
	if err != nil {
		return PDFChunk{}, err
	}
	if previewKind(head, src.size) != "pdf" {
		return PDFChunk{}, ErrPreviewRequest
	}
	if req.Offset >= src.size {
		return PDFChunk{SizeBytes: src.size}, ErrRange
	}
	length := min(req.Length, src.size-req.Offset)
	body, err := src.open(ctx, req.Offset, length)
	if err != nil {
		return PDFChunk{}, err
	}
	return PDFChunk{req.Offset, length, src.size, body}, nil
}
