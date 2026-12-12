package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

const DefaultEventPageSize = 20
const MaxEventPageSize = 50
const eventPreviewChars = 4096

func (s *Service) authorizeEventRead(ctx context.Context, u agentuse.User, conversation, runID string) error {
	if _, err := s.ConversationService.GetConversation(ctx, u, conversation); err != nil {
		return err
	}
	var row models.Run
	err := s.DB.WithContext(ctx).Select("id").Take(&row, "workspace_id=? AND conversation_id=? AND id=?", workspace.ID(ctx), conversation, runID).Error
	return database.RecordError(err)
}

// A live page and its deletion are each atomic. Only consult the archive after
// a miss so a concurrent cutover can never produce a gap.
func (s *Service) archivedRows(ctx context.Context, conversation, runID string, q archiveQuery) ([]models.RunEvent, error) {
	var r models.Run
	if err := s.DB.WithContext(ctx).Select(archiveColumns).Where("workspace_id=? AND conversation_id=? AND id=?", workspace.ID(ctx), conversation, runID).Take(&r).Error; err != nil {
		return nil, database.RecordError(err)
	}
	if r.EventArchiveID == nil {
		return nil, nil
	}
	var rows []models.RunEvent
	err := s.scanArchive(ctx, s.DB, r, q, func(e archivedEvent) {
		rows = append(rows, models.RunEvent{ID: e.ID, Kind: e.Kind, CreatedAt: e.CreatedAt, Payload: models.Text(e.Payload)})
	})
	return rows, err
}

func (s *Service) PageEvents(ctx context.Context, u agentuse.User, conversation, runID string, after int64, limit int, processOnly bool) (agentuse.RunEventPage, error) {
	page := agentuse.RunEventPage{Events: []agentuse.RunEventPreview{}}
	if after < 0 || limit < 1 || limit > MaxEventPageSize {
		return page, fmt.Errorf("invalid run event page")
	}
	if err := s.authorizeEventRead(ctx, u, conversation, runID); err != nil {
		return page, err
	}
	// Bound each projection before reading it from the database. One extra
	// row detects the end of the page without counting or reading the tail.
	query := s.DB.WithContext(ctx).Model(&models.RunEvent{}).Select("id,kind,created_at,SUBSTR(payload,1,?) AS payload", eventPreviewChars+1).
		Where("conversation_id=? AND run_id=? AND id>?", conversation, runID, after)
	if processOnly {
		query = query.Where("kind IN ?", []string{protocol.EventPrettyTrace, protocol.EventThinkingProcess, "message"})
	}
	var rows []models.RunEvent
	if err := query.Order("id").Limit(limit + 1).Find(&rows).Error; err != nil {
		return page, err
	}
	if len(rows) == 0 {
		var err error
		rows, err = s.archivedRows(ctx, conversation, runID, archiveQuery{after: after, limit: limit + 1, processOnly: processOnly, preview: true})
		if err != nil {
			return page, err
		}
	}
	for _, row := range rows {
		if len(page.Events) == limit {
			cursor := page.Events[limit-1].ID
			page.NextCursor = &cursor
			break
		}
		raw := string(row.Payload)
		event := agentuse.RunEventPreview{ID: strconv.FormatInt(row.ID, 10), Kind: row.Kind, CreatedAt: row.CreatedAt}
		if utf8.RuneCountInString(raw) > eventPreviewChars {
			_, size := utf8.DecodeLastRuneInString(raw)
			event.PayloadPreview = raw[:len(raw)-size]
		} else {
			event.Payload = json.RawMessage(raw)
		}
		page.Events = append(page.Events, event)
	}
	return page, nil
}

func (s *Service) EventPayload(ctx context.Context, u agentuse.User, conversation, runID string, id int64) (string, error) {
	if err := s.authorizeEventRead(ctx, u, conversation, runID); err != nil {
		return "", err
	}
	var row models.RunEvent
	err := s.DB.WithContext(ctx).Select("payload").Take(&row, "conversation_id=? AND run_id=? AND id=?", conversation, runID, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) && id > 0 {
		rows, e := s.archivedRows(ctx, conversation, runID, archiveQuery{id: id, limit: 1})
		if e != nil {
			return "", e
		}
		if len(rows) != 0 {
			return string(rows[0].Payload), nil
		}
	}
	return string(row.Payload), database.RecordError(err)
}
