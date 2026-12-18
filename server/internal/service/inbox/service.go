// Package inbox maintains per-user resource entries and their pending notifications.
// All writes use the caller's serialized database.Begin transaction so business
// changes, notifications and counts commit together.
package inbox

import (
	"context"
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

type Service struct {
	DB  *gorm.DB
	Now func() time.Time
}

const DecisionEvent = "decision"

type Ref struct {
	Type string
	ID   string
}

type Delivery struct {
	UserIDs   []string
	Resource  Ref
	Source    Ref
	EventType string
	Seq       int64
}

func resourceRows(db *gorm.DB, ws string, resource Ref) *gorm.DB {
	return db.Where("namespace=? AND resource_type=? AND resource_id=?", ws, resource.Type, resource.ID)
}

// List reads only summary rows. The caller can hydrate the resource metadata in bulk.
func (s *Service) List(ctx context.Context, user, kind string, limit int) ([]models.Inbox, error) {
	var rows []models.Inbox
	err := s.DB.WithContext(ctx).Where("namespace=? AND user_id=? AND resource_type=?", workspace.ID(ctx), user, kind).
		Order("last_activity_at DESC, resource_id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (s *Service) ListNotifications(ctx context.Context, user string, resource Ref) ([]models.InboxNotification, error) {
	var rows []models.InboxNotification
	err := resourceRows(s.DB.WithContext(ctx), workspace.ID(ctx), resource).Where("user_id=?", user).
		Order("updated_at DESC, source_id DESC").Find(&rows).Error
	return rows, err
}

// Touch records membership or the user's own activity without creating unread work.
func (s *Service) Touch(ctx context.Context, tx *gorm.DB, user string, resource Ref) error {
	return touch(tx, workspace.ID(ctx), resource, []string{user}, s.Now().UnixMilli())
}

func touch(tx *gorm.DB, ws string, resource Ref, users []string, now int64) error {
	if resource.Type == "" || resource.ID == "" || slices.Contains(users, "") {
		return errors.New("inbox entry requires a resource and recipient")
	}
	entries := make([]models.Inbox, len(users))
	for i, user := range users {
		entries[i] = models.Inbox{Namespace: ws, UserID: user, ResourceType: resource.Type, ResourceID: resource.ID,
			LastActivityAt: now, CreatedAt: now, UpdatedAt: now}
	}
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "namespace"}, {Name: "user_id"}, {Name: "resource_type"}, {Name: "resource_id"}},
		DoUpdates: clause.Assignments(map[string]any{
			"last_activity_at": gorm.Expr("CASE WHEN v2_inbox.last_activity_at < ? THEN ? ELSE v2_inbox.last_activity_at END", now, now),
			"updated_at":       now,
		}),
	}).CreateInBatches(&entries, 500).Error
}

// Deliver coalesces new events from a source. The producer calls this once
// when committing a new event, never when replaying an already committed one.
func (s *Service) Deliver(ctx context.Context, tx *gorm.DB, d Delivery) error {
	if len(d.UserIDs) == 0 {
		return nil
	}
	if d.Seq <= 0 || d.EventType == "" || d.Source.ID == "" || d.Source.Type == "" {
		return errors.New("inbox delivery requires a source, event type and positive sequence")
	}
	users := slices.Clone(d.UserIDs)
	slices.Sort(users)
	users = slices.Compact(users)
	ws, now := workspace.ID(ctx), s.Now().UnixMilli()
	if err := touch(tx, ws, d.Resource, users, now); err != nil {
		return err
	}
	rows := make([]models.InboxNotification, len(users))
	for i, user := range users {
		rows[i] = models.InboxNotification{
			Namespace: ws, UserID: user, ResourceType: d.Resource.Type, ResourceID: d.Resource.ID,
			SourceType: d.Source.Type, SourceID: d.Source.ID, EventType: d.EventType, LatestSeq: d.Seq,
			CreatedAt: now, UpdatedAt: now,
		}
	}
	err := tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "namespace"}, {Name: "user_id"}, {Name: "resource_type"}, {Name: "resource_id"},
			{Name: "source_type"}, {Name: "source_id"}, {Name: "event_type"}},
		DoUpdates: clause.Assignments(map[string]any{
			"latest_seq": gorm.Expr("CASE WHEN v2_inbox_notification.latest_seq < ? THEN ? ELSE v2_inbox_notification.latest_seq END", d.Seq, d.Seq),
			"updated_at": now,
		}),
	}).CreateInBatches(&rows, 500).Error
	if err != nil {
		return err
	}
	return recount(tx, resourceRows(tx, ws, d.Resource).Where("user_id IN ?", users), now)
}

// MarkRead only consumes the source version seen in this tab. A later delivery
// has a higher sequence and must stay unread even if the old request arrives last.
func (s *Service) MarkRead(ctx context.Context, tx *gorm.DB, user string, resource, source Ref, event string, seq int64) (bool, error) {
	if event == DecisionEvent {
		return false, nil
	}
	ws := workspace.ID(ctx)
	result := resourceRows(tx, ws, resource).Where("user_id=?", user).
		Where("source_type=? AND source_id=? AND event_type=? AND latest_seq<=?", source.Type, source.ID, event, seq).
		Delete(&models.InboxNotification{})
	if result.Error != nil || result.RowsAffected == 0 {
		return false, result.Error
	}
	return true, recount(tx, resourceRows(tx, ws, resource).Where("user_id=?", user), s.Now().UnixMilli())
}

// Reading never changes the entry's position in the activity list.
func recount(tx, entries *gorm.DB, now int64) error {
	count := tx.Model(&models.InboxNotification{}).Select("COUNT(*)").
		Where("namespace=v2_inbox.namespace AND user_id=v2_inbox.user_id AND resource_type=v2_inbox.resource_type AND resource_id=v2_inbox.resource_id")
	decisions := count.Session(&gorm.Session{}).Where("event_type=?", DecisionEvent)
	return entries.Model(&models.Inbox{}).Updates(map[string]any{"unread_count": gorm.Expr("(?)", count), "decision_count": gorm.Expr("(?)", decisions), "updated_at": now}).Error
}

// RemoveSource clears pending notifications for a closed decision or deleted child across members.
func (s *Service) RemoveSource(ctx context.Context, tx *gorm.DB, resource, source Ref) error {
	ws := workspace.ID(ctx)
	deleted := resourceRows(tx, ws, resource).Where("source_type=? AND source_id=?", source.Type, source.ID).
		Delete(&models.InboxNotification{})
	if deleted.Error != nil || deleted.RowsAffected == 0 {
		return deleted.Error
	}
	return recount(tx, resourceRows(tx, ws, resource), s.Now().UnixMilli())
}

func (s *Service) RemoveMember(ctx context.Context, tx *gorm.DB, user string, resource Ref) error {
	return remove(resourceRows(tx, workspace.ID(ctx), resource).Where("user_id=?", user))
}

func (s *Service) RemoveResource(ctx context.Context, tx *gorm.DB, resource Ref) error {
	return remove(resourceRows(tx, workspace.ID(ctx), resource))
}

func remove(rows *gorm.DB) error {
	if err := rows.Session(&gorm.Session{}).Delete(&models.InboxNotification{}).Error; err != nil {
		return err
	}
	return rows.Delete(&models.Inbox{}).Error
}
