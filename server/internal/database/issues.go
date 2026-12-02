package database

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/memory-co/agentuse/internal/workspace"
	"gorm.io/gorm"
)

const IssueMigration = "0007_issues"

type IssueNumber struct {
	WorkspaceID string `gorm:"-:migration;default:default"`
	IssueID     int64  `gorm:"primaryKey;autoIncrement:false"`
}

type Issue struct {
	WorkspaceID    string `gorm:"-:migration;default:default"`
	ConversationID string `gorm:"primaryKey;size:128"`
	IssueID        int64  `gorm:"not null;uniqueIndex"`
	ParentIssueID  *int64 `gorm:"index"`
	Status         string `gorm:"size:16;not null"`
	Version        int64  `gorm:"not null"`
	CreatedAt      int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt      int64  `gorm:"autoUpdateTime:false;not null"`
}

type IssueVersion struct {
	WorkspaceID   string `gorm:"-:migration;default:default"`
	IssueID       int64  `gorm:"primaryKey;autoIncrement:false"`
	Version       int64  `gorm:"primaryKey;autoIncrement:false"`
	Body          Text   `gorm:"not null"`
	AuthorUserID  string `gorm:"size:128;not null"`
	AuthorAgentID string `gorm:"size:128;not null"`
	MessageIDs    Text   `gorm:"not null"`
	CreatedAt     int64  `gorm:"autoCreateTime:false;not null"`
}

type IssueUpdate struct {
	WorkspaceID string `gorm:"-:migration;default:default"`
	UpdateID    string `gorm:"primaryKey;size:128"`
	IssueID     int64  `gorm:"not null;uniqueIndex:issue_update_order,priority:1"`
	Seq         int64  `gorm:"not null;uniqueIndex:issue_update_order,priority:2"`
	Summary     Text   `gorm:"not null"`
	PublishedBy string `gorm:"size:128;not null"`
	UpdatedBy   string `gorm:"size:128;not null"`
	PublishedAt int64  `gorm:"not null"`
	UpdatedAt   int64  `gorm:"autoUpdateTime:false;not null"`
}

type IssueUpdateMessage struct {
	WorkspaceID string `gorm:"-:migration;default:default"`
	UpdateID    string `gorm:"primaryKey;size:128"`
	MessageID   string `gorm:"primaryKey;size:128"`
	Position    int    `gorm:"not null"`
}

// ReserveIssueNumber runs under the serialized metadata transaction or migration lock.
func ReserveIssueNumber(ctx context.Context, db *gorm.DB) (int64, error) {
	return reserveIssueNumber(ctx, db, false)
}

func reserveIssueNumber(ctx context.Context, db *gorm.DB, legacy bool) (int64, error) {
	for attempt := 0; attempt < 64; attempt++ {
		choice, err := rand.Int(rand.Reader, big.NewInt(90000000))
		if err != nil {
			return 0, err
		}
		id := choice.Int64() + 10000000
		var found IssueNumber
		err = db.WithContext(ctx).Take(&found, "issue_id=?", id).Error
		if err == nil {
			continue
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, err
		}
		query := db.WithContext(ctx)
		if legacy {
			query = query.Omit("WorkspaceID")
		}
		return id, query.Create(&IssueNumber{WorkspaceID: workspace.ID(ctx), IssueID: id}).Error
	}
	return 0, fmt.Errorf("无法分配 Issue 编号")
}

func issueMigration() *gormigrate.Migration {
	return &gormigrate.Migration{ID: IssueMigration, Migrate: func(db *gorm.DB) error {
		for _, model := range []any{&IssueNumber{}, &Issue{}, &IssueVersion{}, &IssueUpdate{}, &IssueUpdateMessage{}} {
			if db.Migrator().HasTable(model) {
				continue
			}
			q := db
			if db.Dialector.Name() == "mysql" {
				q = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
			}
			if err := q.Migrator().CreateTable(model); err != nil {
				return err
			}
		}
		return db.Transaction(func(tx *gorm.DB) error {
			var roots []Conversation
			if err := tx.Where("mode='collaborative' AND parent_conversation_id IS NULL AND NOT EXISTS (SELECT 1 FROM issues WHERE conversation_id=conversations.id)").Find(&roots).Error; err != nil {
				return err
			}
			for _, root := range roots {
				id, err := reserveIssueNumber(tx.Statement.Context, tx, true)
				if err != nil {
					return err
				}
				status := "open"
				if root.Status == "resolved" {
					status = "closed"
				}
				if err := tx.Omit("WorkspaceID").Create(&Issue{IssueID: id, ConversationID: root.ID, Status: status, Version: 1, CreatedAt: root.CreatedAt, UpdatedAt: root.UpdatedAt}).Error; err != nil {
					return err
				}
				if err := tx.Omit("WorkspaceID").Create(&IssueVersion{IssueID: id, Version: 1, AuthorUserID: root.CreatedBy, MessageIDs: "[]", CreatedAt: root.CreatedAt}).Error; err != nil {
					return err
				}
				if root.Status == "resolved" {
					if err := tx.Exec("UPDATE conversations SET status='idle' WHERE id=?", root.ID).Error; err != nil {
						return err
					}
				}
			}
			return nil
		})
	}}
}
