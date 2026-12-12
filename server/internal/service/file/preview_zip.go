package file

import (
	"context"
	"encoding/binary"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

const (
	DefaultZIPLimit = 100
	MaxZIPLimit     = 200
	maxZIPEntries   = 10000
	maxZIPDirectory = 8 << 20
	zipEndSize      = 22
	zipHeaderSize   = 46
)

type ZIPRequest struct {
	Dir, Cursor string
	Limit       int
}
type ZIPPage struct {
	Entries    []ZIPEntry `json:"entries" nullable:"false"`
	NextCursor *string    `json:"next_cursor"`
}
type ZIPEntry struct {
	Name            string  `json:"name"`
	Kind            string  `json:"kind" enum:"directory,file"`
	SizeBytes       *uint32 `json:"size_bytes,omitempty"`
	CompressedBytes *uint32 `json:"compressed_bytes,omitempty"`
}

type zipDirectory struct {
	offset, size int64
	count        int
}

// The ZIP end record is exactly 22 bytes plus a uint16-sized archive comment.
// Try the common no-comment case first. Never scan the file body for entries.
func (src previewSource) zipDirectory(ctx context.Context) (zipDirectory, error) {
	le := binary.LittleEndian
	if src.size < zipEndSize {
		return zipDirectory{}, ErrPreviewFormat
	}
	for _, n := range []int64{zipEndSize, min(src.size, zipEndSize+65535)} {
		tail, err := src.read(ctx, src.size-n, n)
		if err != nil {
			return zipDirectory{}, err
		}
		for i := len(tail) - zipEndSize; i >= 0; i-- {
			b := tail[i:]
			if string(b[:4]) != "PK\x05\x06" || int(le.Uint16(b[20:])) != len(b)-zipEndSize {
				continue
			}
			count := int(le.Uint16(b[10:]))
			size, start := int64(le.Uint32(b[12:])), int64(le.Uint32(b[16:]))
			if count > maxZIPEntries || size > maxZIPDirectory || start == 0xffffffff {
				return zipDirectory{}, ErrPreviewLimit
			}
			// Reject split archives, invalid bounds and impossible declared counts.
			if le.Uint32(b[4:]) != 0 || int(le.Uint16(b[8:])) != count ||
				start+size != src.size-int64(len(b)) || size < int64(count)*zipHeaderSize || (count == 0 && size != 0) {
				return zipDirectory{}, ErrPreviewFormat
			}
			return zipDirectory{start, size, count}, nil
		}
	}
	return zipDirectory{}, ErrPreviewFormat
}

func validZIPPath(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\\x00") && !(len(name) >= 2 && name[1] == ':')
}

// Read only central file headers (APPNOTE 4.3.12). No entry is opened, even
// for files carrying symlink attributes. Bound both declared and actual counts.
func (d zipDirectory) children(data []byte, dir string) ([]ZIPEntry, error) {
	le := binary.LittleEndian
	all := make(map[string]bool, d.count)
	children := make(map[string]ZIPEntry)
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
	}
	for len(data) > 0 {
		if len(all) >= maxZIPEntries {
			return nil, ErrPreviewLimit
		}
		if len(all) >= d.count || len(data) < zipHeaderSize || string(data[:4]) != "PK\x01\x02" {
			return nil, ErrPreviewFormat
		}
		nameEnd := zipHeaderSize + int(le.Uint16(data[28:]))
		end := nameEnd + int(le.Uint16(data[30:])) + int(le.Uint16(data[32:]))
		if end > len(data) || le.Uint16(data[34:]) != 0 {
			return nil, ErrPreviewFormat
		}
		compressed, size, offset := le.Uint32(data[20:]), le.Uint32(data[24:]), le.Uint32(data[42:])
		// ZIP64 size/offset markers require extended records; never show them as sizes.
		if size == 0xffffffff || compressed == 0xffffffff || offset == 0xffffffff {
			return nil, ErrPreviewLimit
		}
		if int64(offset)+30+int64(compressed) > d.offset {
			return nil, ErrPreviewFormat
		}
		name, folder := strings.CutSuffix(string(data[zipHeaderSize:nameEnd]), "/")
		data = data[end:]
		if _, duplicate := all[name]; duplicate || !validZIPPath(name) {
			return nil, ErrPreviewFormat
		}
		all[name] = folder
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		child, _, nested := strings.Cut(name[len(prefix):], "/")
		if nested || folder {
			children[child] = ZIPEntry{Name: child, Kind: "directory"}
		} else {
			children[child] = ZIPEntry{Name: child, Kind: "file", SizeBytes: &size, CompressedBytes: &compressed}
		}
	}
	if len(all) != d.count {
		return nil, ErrPreviewFormat
	}
	// A file cannot double as an implicit parent directory. Check all paths
	// without constructing an unbounded tree of implied directories.
	names := make([]string, 0, len(all))
	for name := range all {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !all[name] {
			p := name + "/"
			if i := sort.SearchStrings(names, p); i < len(names) && strings.HasPrefix(names[i], p) {
				return nil, ErrPreviewFormat
			}
		}
	}
	if dir != "" && !all[dir] && len(children) == 0 {
		return nil, ErrPreviewRequest
	}
	entries := make([]ZIPEntry, 0, len(children))
	for _, child := range children {
		entries = append(entries, child)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Kind != entries[j].Kind {
			return entries[i].Kind == "directory"
		}
		return entries[i].Name < entries[j].Name
	})
	return entries, nil
}

func zipCursor(useID, dir string, position int) string {
	index := strconv.Itoa(position)
	return index + "." + pathDigest(useID+"\x00"+dir+"\x00"+index)
}

func (s *Service) PreviewZIP(ctx context.Context, db *gorm.DB, ref PreviewRef, req ZIPRequest) (ZIPPage, error) {
	if req.Limit == 0 {
		req.Limit = DefaultZIPLimit
	}
	if req.Limit < 1 || req.Limit > MaxZIPLimit || (req.Dir != "" && !validZIPPath(req.Dir)) {
		return ZIPPage{}, ErrPreviewRequest
	}
	start := 0
	if req.Cursor != "" {
		index, _, _ := strings.Cut(req.Cursor, ".")
		position, err := strconv.Atoi(index)
		if err != nil || position <= 0 || req.Cursor != zipCursor(ref.UseID, req.Dir, position) {
			return ZIPPage{}, ErrPreviewRequest
		}
		start = position
	}
	src, err := s.previewSource(ctx, db, ref)
	if err != nil {
		return ZIPPage{}, err
	}
	head, err := src.read(ctx, 0, min(src.size, 4))
	if err != nil {
		return ZIPPage{}, err
	}
	if previewKind(head, src.size) != "zip" {
		return ZIPPage{}, ErrPreviewRequest
	}
	directory, err := src.zipDirectory(ctx)
	if err != nil {
		return ZIPPage{}, err
	}
	data, err := src.read(ctx, directory.offset, directory.size)
	if err != nil {
		return ZIPPage{}, err
	}
	items, err := directory.children(data, req.Dir)
	if err != nil {
		return ZIPPage{}, err
	}
	if start > 0 && start >= len(items) {
		return ZIPPage{}, ErrPreviewRequest
	}
	end := min(start+req.Limit, len(items))
	page := ZIPPage{Entries: items[start:end]}
	if end < len(items) {
		cursor := zipCursor(ref.UseID, req.Dir, end)
		page.NextCursor = &cursor
	}
	return page, nil
}
