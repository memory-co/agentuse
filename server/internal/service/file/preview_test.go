package file

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Fail if a preview falls back to the whole-object download path.
type previewBackend struct {
	Backend
	reads [][2]int64
}

func (b *previewBackend) Get(context.Context, string) (io.ReadCloser, int64, error) {
	return nil, 0, errors.New("unexpected full file read")
}
func (b *previewBackend) GetRange(ctx context.Context, key string, offset, length int64) (io.ReadCloser, int64, error) {
	b.reads = append(b.reads, [2]int64{offset, length})
	return b.Backend.GetRange(ctx, key, offset, length)
}

func TestPreviewStorageReads(t *testing.T) {
	ctx := context.Background()
	store, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.Connection()
	b := &previewBackend{Backend: Local{Root: t.TempDir()}}
	s := New(b)
	scope := Scope{WorkspaceID: "default", Kind: "test", ID: "scope"}
	write := func(name string, data []byte) PreviewRef {
		t.Helper()
		use := models.FileUse{ID: name, Path: models.Text(name), Filename: name}
		if err := s.PutUse(ctx, db, scope, &use, bytes.NewReader(data), fmt.Sprintf("%x", sha256.Sum256(data)), int64(len(data)), nil); err != nil {
			t.Fatal(err)
		}
		return PreviewRef{Scope: scope, UseID: name}
	}
	check := func(max int64) {
		t.Helper()
		var total int64
		for _, read := range b.reads {
			total += read[1]
		}
		if total == 0 || total > max {
			t.Fatalf("read %d bytes, budget %d: %v", total, max, b.reads)
		}
		b.reads = nil
	}
	text := write("text", bytes.Repeat([]byte("a"), 2<<20))
	if _, err := s.CanPreview(ctx, db, text); err != nil {
		t.Fatal(err)
	}
	check(previewSample)
	if chunk, err := s.PreviewText(ctx, db, text, TextRequest{Offset: 1 << 20, Limit: 5}); err != nil || chunk.Text != "aaaaa" {
		t.Fatal(chunk, err)
	}
	check(previewSample + 5)
	pdf := write("pdf", []byte("%PDF-1.7\n"+strings.Repeat("x", 2<<20)+"%%EOF"))
	part, err := s.PreviewPDF(ctx, db, pdf, PDFRequest{Offset: (2 << 20) + 9, Length: 5})
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(part.Body)
	part.Body.Close()
	if err != nil || string(data) != "%%EOF" {
		t.Fatal(string(data), err)
	}
	check(10)

	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.CreateHeader(&zip.FileHeader{Name: "large", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(make([]byte, 2<<20)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	archive := write("zip", buf.Bytes())
	if _, err := s.CanPreview(ctx, db, archive); err != nil {
		t.Fatal(err)
	}
	check(previewSample + zipEndSize)
	if _, err := s.PreviewZIP(ctx, db, archive, ZIPRequest{}); err != nil {
		t.Fatal(err)
	}
	check(4 + zipHeaderSize + int64(len("large")) + zipEndSize)
	other := archive
	other.Scope.WorkspaceID = "different"
	if _, err := s.CanPreview(ctx, db, other); !errors.Is(err, database.ErrNotFound) || len(b.reads) > 0 {
		t.Fatal("cross namespace read", err)
	}
}
