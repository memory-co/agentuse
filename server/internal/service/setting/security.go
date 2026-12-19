package setting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/security"
	"gorm.io/gorm"
)

// Service owns the Server's database-backed settings.
type Service struct {
	DB *database.DB
}

type SecurityOptions struct {
	Key            []byte
	ImportDir      string
	RecoverMissing bool
}

// LoadSecurity reads the instance identity and persists any certificate renewal
// in the same serialized transaction as initial generation or import.
func (s Service) LoadSecurity(ctx context.Context, now time.Time, options SecurityOptions) (security.Material, error) {
	if len(options.Key) != 0 && len(options.Key) != security.KeySize {
		return security.Material{}, errors.New("server security encryption key must be 32 bytes")
	}
	var material security.Material
	err := s.DB.Tx(ctx, func(tx *gorm.DB) error {
		var setting models.Setting
		err := tx.Take(&setting, "setting_key=?", models.ServerSecuritySettingKey).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			material, err = initialSecurity(tx, now, options)
			if err != nil {
				return err
			}
			value, err := sealSecurity(material, options.Key)
			if err != nil {
				return err
			}
			return tx.Create(&models.Setting{Key: models.ServerSecuritySettingKey, Value: value}).Error
		case err != nil:
			return err
		}
		var record security.Record
		if err = json.Unmarshal(setting.Value, &record); err != nil {
			return errors.New("invalid stored server.security setting")
		}
		material, err = record.Open(options.Key)
		if err != nil {
			return err
		}
		renewed, err := material.ValidateAndRenew(now)
		if err != nil || !renewed {
			return err
		}
		value, err := sealSecurity(material, options.Key)
		if err != nil {
			return err
		}
		return tx.Model(&setting).UpdateColumn("value", value).Error
	})
	if err != nil {
		return security.Material{}, fmt.Errorf("server security: %w", err)
	}
	return material, nil
}

func initialSecurity(tx *gorm.DB, now time.Time, options SecurityOptions) (security.Material, error) {
	var existing bool
	if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM v2_users)
 OR EXISTS (SELECT 1 FROM v2_nodes WHERE client_id IS NOT NULL AND client_public_key_hash IS NOT NULL)
 OR EXISTS (SELECT 1 FROM v2_node_pendings)`).Row().Scan(&existing); err != nil {
		return security.Material{}, err
	}
	var material security.Material
	if existing && options.ImportDir != "" {
		legacy, err := loadLegacySecurity(options.ImportDir)
		if err != nil {
			return material, err
		}
		material = legacy
	}
	if existing && !options.RecoverMissing && (material.Identity == nil || material.ExecutionKey == nil || material.BrowserKey == nil) {
		return security.Material{}, errors.New("existing database has no server.security setting and legacy security material is incomplete; restore the original files or explicitly run with --recover-server-security")
	}
	material, err := material.Complete(now)
	if err != nil {
		return material, err
	}
	_, err = material.ValidateAndRenew(now)
	return material, err
}

func sealSecurity(material security.Material, key []byte) ([]byte, error) {
	record, err := material.Seal(key)
	if err != nil {
		return nil, err
	}
	return json.Marshal(record)
}
