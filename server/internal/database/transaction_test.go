package database

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestTxRollback(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	stop := errors.New("abort business operation")
	err = st.Tx(ctx, func(tx *gorm.DB) error {
		if e := tx.Create(&models.User{ID: "rollback", Name: "rollback", Email: "rollback@example.test", Role: "user", TokenHash: "hash", CreatedAt: 1}).Error; e != nil {
			return e
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	var count int64
	if err = st.Connection().WithContext(ctx).Model(&models.User{}).Where("id=?", "rollback").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rollback: count=%d err=%v", count, err)
	}
}
