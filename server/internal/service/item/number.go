package item

import (
	"crypto/rand"
	"errors"
	"math/big"

	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

// The metadata writer lock serializes allocation with insertion. Tombstones
// remain in items and reserve their primary keys without a second table.
func allocateNumber(tx *gorm.DB) (int64, error) {
	for range 64 {
		choice, err := rand.Int(rand.Reader, big.NewInt(90000000))
		if err != nil {
			return 0, err
		}
		id := choice.Int64() + 10000000
		var row models.Item
		err = tx.Select("item_id").Take(&row, "item_id=?", id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return id, nil
		}
		if err != nil {
			return 0, err
		}
	}
	return 0, errors.New("无法分配条目编号")
}
