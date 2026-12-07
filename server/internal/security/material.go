// Package security manages the cryptographic identity of a Server installation.
package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"time"

	"github.com/memory-co/agentuse/internal/securews"
)

const KeySize = 32
const recordVersion = 1

type Material struct {
	Identity     *securews.Identity `json:"identity"`
	ExecutionKey []byte             `json:"execution_key"`
	BrowserKey   []byte             `json:"browser_key"`
}

// Record is the versioned representation stored by settingService.
type Record struct {
	Version   int    `json:"version"`
	ServerID  string `json:"server_id"`
	Encrypted bool   `json:"encrypted"`
	Payload   []byte `json:"payload"`
}

func RandomKey() []byte {
	key := make([]byte, KeySize)
	rand.Read(key)
	return key
}

func NewMaterial(now time.Time) (Material, error) {
	return (Material{}).Complete(now)
}

func (material Material) Complete(now time.Time) (Material, error) {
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

func (material Material) ValidateAndRenew(now time.Time) (bool, error) {
	if material.Identity == nil || len(material.ExecutionKey) != KeySize || len(material.BrowserKey) != KeySize {
		return false, errors.New("invalid server security material")
	}
	return material.Identity.ValidateAndRenewServer(now)
}

func (material Material) Seal(key []byte) (Record, error) {
	if material.Identity == nil {
		return Record{}, errors.New("missing server identity")
	}
	record := Record{Version: recordVersion, ServerID: securews.ServerID(material.Identity.CA)}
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

func (record Record) Open(key []byte) (Material, error) {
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
	if len(key) != KeySize {
		return nil, errors.New("server security encryption key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// The version label is part of the authentication data of existing records.
func securityAAD(serverID string) []byte { return []byte("agentuse-server-security/v1\x00" + serverID) }
