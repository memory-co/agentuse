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
