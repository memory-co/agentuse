package database

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

// ReserveIssueNumber runs under the serialized metadata transaction or migration lock.
func ReserveIssueNumber(ctx context.Context, db *gorm.DB) (int64, error) {
	for attempt := 0; attempt < 64; attempt++ {
		choice, err := rand.Int(rand.Reader, big.NewInt(90000000))
		if err != nil {
			return 0, err
		}
		id := choice.Int64() + 10000000
		var found models.IssueNumber
		err = db.WithContext(ctx).Take(&found, "issue_id=?", id).Error
		if err == nil {
			continue
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, err
		}
		return id, db.WithContext(ctx).Create(&models.IssueNumber{WorkspaceID: workspace.ID(ctx), IssueID: id}).Error
	}
	return 0, fmt.Errorf("无法分配 Issue 编号")
}
