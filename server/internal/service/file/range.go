package file

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"gorm.io/gorm"
)

var ErrRange = errors.New("invalid file range")

func validRange(offset, length int64) bool {
	return offset >= 0 && length > 0 && offset <= math.MaxInt64-length
}

type sectionStream struct {
	io.Reader
	io.Closer
}

func (l Local) GetRange(ctx context.Context, key string, offset, length int64) (io.ReadCloser, int64, error) {
	if !validRange(offset, length) {
		return nil, 0, ErrRange
	}
	f, size, err := l.openRegular(ctx, key)
	if err != nil {
		return nil, 0, err
	}
	if offset+length > size {
		f.Close()
		return nil, 0, ErrRange
	}
	return sectionStream{io.NewSectionReader(f, offset, length), f}, size, nil
}

// A provider ignoring Range must never turn a preview into a full download.
func remoteRange(body io.ReadCloser, status int, contentRange string, contentLength, offset, length int64) (io.ReadCloser, int64, error) {
	span, total, _ := strings.Cut(contentRange, "/")
	size, err := strconv.ParseInt(total, 10, 64)
	if status != http.StatusPartialContent || err != nil || size < offset+length || contentLength != length ||
		span != fmt.Sprintf("bytes %d-%d", offset, offset+length-1) {
		body.Close()
		return nil, 0, errors.New("storage returned an unexpected byte range")
	}
	return sectionStream{io.LimitReader(body, length), body}, size, nil
}

// ReaderAt pins a scoped use and translates random access into bounded range
// requests. A small read-ahead window avoids a request per ZIP header or token.
func (s *Service) ReaderAt(ctx context.Context, db *gorm.DB, ref PreviewRef) (io.ReaderAt, int64, error) {
	src, err := s.previewSource(ctx, db, ref)
	if err != nil {
		return nil, 0, err
	}
	return &rangeReader{ctx: ctx, src: src}, src.size, nil
}

type rangeReader struct {
	ctx   context.Context
	src   previewSource
	mu    sync.Mutex
	start int64
	buf   []byte
}

func (r *rangeReader) ReadAt(p []byte, offset int64) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if offset < 0 {
		return 0, ErrRange
	}
	n := 0
	for len(p) > 0 {
		if offset >= r.src.size {
			return n, io.EOF
		}
		if offset < r.start || offset-r.start >= int64(len(r.buf)) {
			const window = 64 << 10
			start := min(offset, max(0, r.src.size-window))
			data, err := r.src.read(r.ctx, start, min(window, r.src.size-start))
			if err != nil {
				return n, err
			}
			r.start, r.buf = start, data
		}
		k := copy(p, r.buf[offset-r.start:])
		n += k
		offset += int64(k)
		p = p[k:]
	}
	return n, nil
}
