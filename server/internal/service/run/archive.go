package run

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

const archiveColumns = "id,workspace_id,conversation_id,agent_id,agent_version_id,device_id,session_id,event_archive_id"
const pendingArchive = "event_archive_id IS NULL AND status IN ('completed','failed','cancelled')"

// ArchiveWorker coalesces result notifications. Startup and periodic sweeps
// recover runs whose server stopped before publishing the archive.
func (s *Service) ArchiveWorker(ctx context.Context, logger *log.Logger) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for ctx.Err() == nil {
		if err := s.ArchivePending(ctx); err != nil && ctx.Err() == nil {
			logger.Printf("archive run events: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-s.ArchiveWake:
		case <-tick.C:
		}
	}
}

// ArchivePending uses keyset pagination so a failed object does not block other runs.
func (s *Service) ArchivePending(ctx context.Context) error {
	if s.Files == nil {
		return errors.New("run event storage unavailable")
	}
	var first error
	var after string
	for {
		var runs []models.Run
		err := s.DB.WithContext(ctx).Select(archiveColumns).Where(pendingArchive).
			Where("id>? AND EXISTS (SELECT 1 FROM run_events e WHERE e.conversation_id=runs.conversation_id AND e.run_id=runs.id)", after).
			Order("id").Limit(32).Find(&runs).Error
		if err != nil {
			return err
		}
		if len(runs) == 0 {
			return first
		}
		for _, r := range runs {
			after = r.ID
			if err := s.archiveRun(workspace.WithID(ctx, r.WorkspaceID), r); err != nil && first == nil {
				first = fmt.Errorf("run %s: %w", r.ID, err)
			}
			if err := ctx.Err(); err != nil {
				return err
			}
		}
	}
}

func (s *Service) archiveRun(ctx context.Context, r models.Run) error {
	tmp, err := os.CreateTemp("", "agentuse-run-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	hash := sha256.New()
	stats, err := s.writeArchive(ctx, r, io.MultiWriter(tmp, hash))
	if err != nil || stats.count == 0 {
		return err
	}
	size, err := tmp.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if _, err = tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	use := models.FileUse{ID: uuid.NewString(), Path: "events.zip", Filename: "events.zip", ContentType: "application/zip", CreatedAt: s.Now().Unix(), CreatedBy: "system"}
	publish, err := s.Files.PrepareVerifiedUse(ctx, archiveScope(r), use, tmp, hex.EncodeToString(hash.Sum(nil)), size)
	if err != nil {
		return err
	}
	// Only the winner links the immutable file. Deletion, a competing worker,
	// or any change to the staged set must never publish a partial snapshot.
	return s.Database.Tx(ctx, func(tx *gorm.DB) error {
		result := tx.Model(&models.Run{}).Where("workspace_id=? AND conversation_id=? AND id=?", r.WorkspaceID, r.ConversationID, r.ID).
			Where(pendingArchive).Updates(map[string]any{"event_archive_id": use.ID, "event_min_seq": stats.minSeq, "event_max_seq": stats.maxSeq})
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		if err := publish(tx); err != nil {
			return err
		}
		deleted := tx.Where("workspace_id=? AND conversation_id=? AND run_id=?", r.WorkspaceID, r.ConversationID, r.ID).Delete(&models.RunEvent{})
		if deleted.Error != nil {
			return deleted.Error
		}
		if deleted.RowsAffected != stats.count {
			return errors.New("run event set changed during archival")
		}
		return nil
	})
}

// Reconnects can replay an event even after its row has been retired. Sequence
// numbers are scoped to a device/session, not just to one run.
func (s *Service) archivedReceipt(ctx context.Context, tx *gorm.DB, device string, envelope protocol.ClientEvent) (bool, error) {
	var runs []models.Run
	if err := tx.Select(archiveColumns).Where("device_id=? AND session_id=? AND event_max_seq>=? AND event_min_seq<=? AND event_archive_id IS NOT NULL", device, envelope.SessionID, envelope.Seq, envelope.Seq).Find(&runs).Error; err != nil {
		return false, err
	}
	for _, r := range runs {
		var found archivedEvent
		if err := s.scanArchive(ctx, tx, r, archiveQuery{seq: envelope.Seq, limit: 1}, func(e archivedEvent) { found = e }); err != nil {
			return false, err
		}
		if found.ID == 0 {
			continue
		}
		if r.WorkspaceID != workspace.ID(ctx) || r.ConversationID != envelope.ConversationID || r.AgentID != envelope.AgentID || r.AgentVersionID != envelope.AgentVersionID || found.MessageID != envelope.MessageID || found.Payload != string(envelope.Event) {
			return false, errors.New("event sequence conflict")
		}
		return true, nil
	}
	return false, nil
}
