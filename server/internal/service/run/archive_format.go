package run

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/file"
)

// The ZIP central directory is the seek index. Each block is independently
// compressed. Long payloads live in separate entries so a page only needs
// their previews, even if the original event is several MiB.
const (
	archiveScopeKind = "run_events"
	archiveFormat    = "agentuse.run-events.v1"
	blockRows        = 128
)

type eventBlock struct {
	FirstID, LastID, MinSeq, MaxSeq int64
	Process                         bool
}

type archivedEvent struct {
	ID, EventSeq, CreatedAt int64
	MessageID, Kind         string
	// A string preserves the exact bytes of the original JSON, including whitespace.
	Payload string
	Large   bool `json:",omitempty"`
}

func processKind(kind string) bool { return protocol.IsProcessEvent(kind) || kind == "message" }
func payloadName(id int64) string  { return "payload/" + strconv.FormatInt(id, 10) + ".json" }
func archiveScope(r models.Run) file.Scope {
	return file.Scope{WorkspaceID: r.WorkspaceID, Kind: archiveScopeKind, ID: r.ID}
}

type archiveStats struct{ count, minSeq, maxSeq int64 }

func (s *Service) writeArchive(ctx context.Context, r models.Run, dst io.Writer) (archiveStats, error) {
	var stats archiveStats
	rows, err := s.DB.WithContext(ctx).Model(&models.RunEvent{}).
		Select("id,event_seq,created_at,message_id,kind,payload").
		Where("workspace_id=? AND conversation_id=? AND run_id=? AND device_id=? AND session_id=? AND agent_id=? AND agent_version_id=?", r.WorkspaceID, r.ConversationID, r.ID, r.DeviceID, r.SessionID, r.AgentID, r.AgentVersionID).
		Order("id").Rows()
	if err != nil {
		return stats, err
	}
	defer rows.Close()
	z := zip.NewWriter(dst)
	if err = z.SetComment(archiveFormat); err != nil {
		return stats, err
	}
	batch := make([]archivedEvent, 0, blockRows)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		first := batch[0]
		b := eventBlock{FirstID: first.ID, LastID: batch[len(batch)-1].ID, MinSeq: first.EventSeq, MaxSeq: first.EventSeq}
		for _, e := range batch {
			b.MinSeq = min(b.MinSeq, e.EventSeq)
			b.MaxSeq = max(b.MaxSeq, e.EventSeq)
			b.Process = b.Process || processKind(e.Kind)
		}
		meta, err := json.Marshal(b)
		if err != nil {
			return err
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("blocks/%d.json", first.ID), Method: zip.Deflate, Comment: string(meta)})
		if err != nil {
			return err
		}
		err = json.NewEncoder(w).Encode(batch)
		batch = batch[:0]
		return err
	}
	for rows.Next() {
		var e archivedEvent
		if err = rows.Scan(&e.ID, &e.EventSeq, &e.CreatedAt, &e.MessageID, &e.Kind, &e.Payload); err != nil {
			return stats, err
		}
		if stats.count == 0 {
			stats.minSeq = e.EventSeq
		}
		stats.minSeq = min(stats.minSeq, e.EventSeq)
		stats.maxSeq = max(stats.maxSeq, e.EventSeq)
		stats.count++
		// Keep the same extra character as SUBSTR in the live database projection.
		if utf8.RuneCountInString(e.Payload) > eventPreviewChars {
			w, err := z.Create(payloadName(e.ID))
			if err != nil {
				return stats, err
			}
			if _, err = io.WriteString(w, e.Payload); err != nil {
				return stats, err
			}
			end := 0
			for range eventPreviewChars + 1 {
				_, n := utf8.DecodeRuneInString(e.Payload[end:])
				end += n
			}
			e.Payload = strings.Clone(e.Payload[:end])
			e.Large = true
		}
		batch = append(batch, e)
		if len(batch) == blockRows {
			if err = flush(); err != nil {
				return stats, err
			}
		}
	}
	if err = rows.Err(); err != nil {
		return stats, err
	}
	if err = flush(); err != nil {
		return stats, err
	}
	return stats, z.Close()
}

type archiveQuery struct {
	after, id, seq       int64
	limit                int
	processOnly, preview bool
}

func (q archiveQuery) matches(b eventBlock) bool {
	return b.LastID > q.after && (!q.processOnly || b.Process) &&
		(q.id == 0 || b.FirstID <= q.id && q.id <= b.LastID) &&
		(q.seq == 0 || b.MinSeq <= q.seq && q.seq <= b.MaxSeq)
}

func readEntry(f *zip.File) ([]byte, error) {
	reader, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader) // read to EOF for ZIP CRC verification
}

func (s *Service) scanArchive(ctx context.Context, db *gorm.DB, r models.Run, q archiveQuery, visit func(archivedEvent)) error {
	if s.Files == nil {
		return errors.New("run event storage unavailable")
	}
	reader, size, err := s.Files.ReaderAt(ctx, db, file.PreviewRef{Scope: archiveScope(r), UseID: *r.EventArchiveID})
	if err != nil {
		return fmt.Errorf("open run event archive: %w", err)
	}
	z, err := zip.NewReader(reader, size)
	if err != nil {
		return err
	}
	if z.Comment != archiveFormat || len(z.File) == 0 {
		return zip.ErrFormat
	}
	large := map[string]*zip.File{}
	count := 0
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "payload/") {
			large[f.Name] = f
			continue
		}
		var b eventBlock
		if err = json.Unmarshal([]byte(f.Comment), &b); err != nil {
			return err
		}
		if !q.matches(b) {
			continue
		}
		data, err := readEntry(f)
		if err != nil {
			return err
		}
		var batch []archivedEvent
		if err = json.Unmarshal(data, &batch); err != nil {
			return err
		}
		for _, e := range batch {
			if e.ID <= q.after || q.processOnly && !processKind(e.Kind) || q.id != 0 && q.id != e.ID || q.seq != 0 && q.seq != e.EventSeq {
				continue
			}
			if e.Large && !q.preview {
				entry := large[payloadName(e.ID)]
				if entry == nil {
					return zip.ErrFormat
				}
				raw, err := readEntry(entry)
				if err != nil {
					return err
				}
				e.Payload = string(raw)
			}
			visit(e)
			count++
			if q.limit > 0 && count >= q.limit {
				return nil
			}
		}
	}
	return nil
}

// WalkArchivedEvents restores the database columns of events moved to file
// storage. The caller supplies the run as it appeared in its own snapshot.
func (s *Service) WalkArchivedEvents(ctx context.Context, r models.Run, visit func(models.RunEvent) error) error {
	var writeErr error
	err := s.scanArchive(ctx, s.DB, r, archiveQuery{}, func(e archivedEvent) {
		if writeErr == nil {
			writeErr = visit(models.RunEvent{WorkspaceID: r.WorkspaceID, ID: e.ID, ConversationID: r.ConversationID, SessionID: r.SessionID, RunID: r.ID, AgentID: r.AgentID, AgentVersionID: r.AgentVersionID, DeviceID: r.DeviceID, EventSeq: e.EventSeq, MessageID: e.MessageID, Kind: e.Kind, Payload: models.Text(e.Payload), CreatedAt: e.CreatedAt})
		}
	})
	return errors.Join(err, writeErr)
}
