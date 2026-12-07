// Package security persists the cryptographic identity of a Server installation.
package security

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

const KeySize = 32
const recordVersion = 1

type Material struct {
	Identity     *securews.Identity `json:"identity"`
	ExecutionKey []byte             `json:"execution_key"`
	BrowserKey   []byte             `json:"browser_key"`
}

type Options struct {
	Key            []byte
	LoadLegacy     func() (Material, error)
	RecoverMissing bool
}

func RandomKey() []byte {
	key := make([]byte, KeySize)
	rand.Read(key)
	return key
}

func NewMaterial(now time.Time) (Material, error) {
	return completeMaterial(Material{}, now)
}

func completeMaterial(material Material, now time.Time) (Material, error) {
	if material.Identity == nil {
		identity, err := securews.NewIdentity(now)
		if err != nil {
			return Material{}, err
		}
		material.Identity = identity
	}
	if material.ExecutionKey == nil {
		material.ExecutionKey = RandomKey()
	}
	if material.BrowserKey == nil {
		material.BrowserKey = RandomKey()
	}
	return material, nil
}

// Load serializes the first import and any transport certificate renewal with
// the rest of the database. Existing encrypted state is always authoritative.
func Load(ctx context.Context, db *database.DB, now time.Time, options Options) (Material, error) {
	if len(options.Key) != 0 && len(options.Key) != KeySize {
		return Material{}, errors.New("server security encryption key must be 32 bytes")
	}
	var material Material
	err := db.Tx(ctx, func(tx *gorm.DB) error {
		var record models.ServerSecurity
		err := tx.Take(&record, "id = ?", 1).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			material, err = initialize(tx, now, options)
			return err
		case err != nil:
			return err
		}
		material, err = unpack(record, options.Key)
		if err != nil {
			return err
		}
		renewed, err := validate(material, now)
		if err != nil || !renewed {
			return err
		}
		updated, err := pack(material, options.Key)
		if err != nil {
			return err
		}
		return tx.Model(&record).UpdateColumn("payload", updated.Payload).Error
	})
	if err != nil {
		return Material{}, fmt.Errorf("server security: %w", err)
	}
	return material, nil
}

func initialize(tx *gorm.DB, now time.Time, options Options) (Material, error) {
	var existing bool
	if err := tx.Raw("SELECT EXISTS (SELECT 1 FROM users) OR EXISTS (SELECT 1 FROM devices)").Row().Scan(&existing); err != nil {
		return Material{}, err
	}
	var material Material
	if existing && options.LoadLegacy != nil {
		legacy, err := options.LoadLegacy()
		if err != nil {
			return Material{}, err
		}
		material = legacy
	}
	if existing && !options.RecoverMissing && (material.Identity == nil || material.ExecutionKey == nil || material.BrowserKey == nil) {
		return Material{}, errors.New("existing database has no server_security record and legacy security material is incomplete; restore the original files or explicitly run with --recover-server-security")
	}
	material, err := completeMaterial(material, now)
	if err != nil {
		return Material{}, err
	}
	if _, err = validate(material, now); err != nil {
		return Material{}, err
	}
	record, err := pack(material, options.Key)
	if err != nil {
		return Material{}, err
	}
	return material, tx.Create(&record).Error
}

func validate(material Material, now time.Time) (bool, error) {
	if material.Identity == nil || len(material.ExecutionKey) != KeySize || len(material.BrowserKey) != KeySize {
		return false, errors.New("invalid server security material")
	}
	return material.Identity.ValidateAndRenewServer(now)
}

func pack(material Material, key []byte) (models.ServerSecurity, error) {
	record := models.ServerSecurity{ID: 1, Version: recordVersion, ServerID: securews.ServerID(material.Identity.CA)}
	raw, err := json.Marshal(material)
	if err != nil {
		return record, err
	}
	if len(key) == 0 {
		record.Payload = raw
		return record, nil
	}
	aead, err := newAEAD(key)
	if err != nil {
		return record, err
	}
	record.Encrypted = true
	record.Payload = aead.Seal(nil, nil, raw, securityAAD(record.ServerID))
	return record, nil
}

func unpack(record models.ServerSecurity, key []byte) (Material, error) {
	if record.Version != recordVersion {
		return Material{}, errors.New("unsupported server security record version")
	}
	if !record.Encrypted && len(key) != 0 {
		return Material{}, errors.New("expected an encrypted server security record for the configured AGENTUSE_SECURITY_KEY")
	}
	raw := record.Payload
	if record.Encrypted {
		if len(key) == 0 {
			return Material{}, errors.New("AGENTUSE_SECURITY_KEY is required to open the encrypted server security record")
		}
		aead, err := newAEAD(key)
		if err != nil {
			return Material{}, err
		}
		raw, err = aead.Open(nil, nil, record.Payload, securityAAD(record.ServerID))
		if err != nil {
			return Material{}, errors.New("cannot decrypt server security; verify the configured encryption key and database backup")
		}
	}
	var material Material
	if err := json.Unmarshal(raw, &material); err != nil || material.Identity == nil || securews.ServerID(material.Identity.CA) != record.ServerID {
		return Material{}, errors.New("invalid stored server identity")
	}
	return material, nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func securityAAD(serverID string) []byte { return []byte("agentuse-server-security/v1\x00" + serverID) }
