package database

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"

	"github.com/memory-co/agentuse/internal/workspace"
	"gorm.io/gorm"
)

type IssueNumber struct {
	WorkspaceID string `gorm:"size:128;not null;default:default;index"`
	IssueID     int64  `gorm:"primaryKey;autoIncrement:false"`
}

type Issue struct {
	WorkspaceID    string `gorm:"size:128;not null;index:issues_workspace"`
	IssueID        int64  `gorm:"primaryKey;autoIncrement:false"`
	ConversationID string `gorm:"size:128;uniqueIndex:issues_conversation_unique"`
	Title          Text   `gorm:"not null"`
	Owner          string `gorm:"size:128;not null"`
	ParentIssueID  *int64 `gorm:"index:issues_parent_v4"`
	Status         string `gorm:"size:16;not null"`
	Version        int64  `gorm:"not null"`
	CreatedAt      int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt      int64  `gorm:"autoUpdateTime:false;not null"`
}

type IssueVersion struct {
	WorkspaceID   string `gorm:"size:128;not null;default:default;index"`
	IssueID       int64  `gorm:"primaryKey;autoIncrement:false"`
	Version       int64  `gorm:"primaryKey;autoIncrement:false"`
	Body          Text   `gorm:"not null"`
	AuthorUserID  string `gorm:"size:128;not null"`
	AuthorAgentID string `gorm:"size:128;not null"`
	MessageIDs    Text   `gorm:"not null"`
	CreatedAt     int64  `gorm:"autoCreateTime:false;not null"`
}

type IssueUpdate struct {
	WorkspaceID string `gorm:"size:128;not null;default:default;index"`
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
	WorkspaceID string `gorm:"size:128;not null;default:default;index"`
	UpdateID    string `gorm:"primaryKey;size:128"`
	MessageID   string `gorm:"primaryKey;size:128"`
	Position    int    `gorm:"not null"`
}

// ReserveIssueNumber runs under the serialized metadata transaction or migration lock.
func ReserveIssueNumber(ctx context.Context, db *gorm.DB) (int64, error) {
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
		return id, db.WithContext(ctx).Create(&IssueNumber{WorkspaceID: workspace.ID(ctx), IssueID: id}).Error
	}
	return 0, fmt.Errorf("无法分配 Issue 编号")
}
