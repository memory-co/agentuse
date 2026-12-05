package database

import (
	"github.com/memory-co/agentuse/server/internal/database/models"
	"testing"
)

func TestV4IncludesEmptyUpgradeHistory(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int64
	if err = db.db.Model(&models.ServerUpgrade{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
