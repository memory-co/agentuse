package client

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func (s *Service) Enroll(ctx context.Context, policy securews.Policy, auth securews.Authentication) (agentuse.Device, error) {
	keyHash, err := securews.VerifyEnrollment(policy, auth)
	if err != nil {
		return agentuse.Device{}, err
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return agentuse.Device{}, err
	}
	defer tx.Rollback()
	var stored models.Client
	if err = tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("public_key_hash=?", keyHash).Take(&stored).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = database.ErrNotFound
		}
		return agentuse.Device{}, err
	}
	ctx = workspace.WithID(ctx, stored.Namespace)
	firstEnrollment := stored.Status == agentuse.DevicePending
	if firstEnrollment {
		hostname := strings.TrimSpace(auth.Hostname)
		if !protocol.ValidHostname(hostname) {
			hostname = ""
		}
		name := string(stored.Name)
		if name == "" {
			name = hostname
		}
		if name == "" || len(name) > 255 {
			name = stored.ID
		}
		if err = tx.WithContext(ctx).Model(&models.Client{}).Where("id=? AND public_key_hash=?", stored.ID, keyHash).
			Updates(map[string]any{"name": name, "hostname": hostname, "status": agentuse.DeviceOffline}).Error; err != nil {
			return agentuse.Device{}, err
		}
	}

	if err = tx.Commit().Error; err != nil {
		return agentuse.Device{}, err
	}
	d, err := s.GetDevice(ctx, agentuse.User{Role: agentuse.RoleAdmin}, stored.ID)
	if err == nil && firstEnrollment {
		s.publishChange(d)
	}
	return d, err
}

// Peer comes exclusively from a verified key and its current registration.
// Retain the generation for existing voice and Run authorization checks.
type Peer struct {
	DeviceID   string
	Namespace  string
	Generation int64
	keyHash    string
}

func (s *Service) Authenticate(ctx context.Context, policy securews.Policy, auth securews.Authentication) (agentuse.Device, Peer, error) {
	hash, err := securews.VerifyProof(policy, auth)
	if err != nil {
		return agentuse.Device{}, Peer{}, err
	}
	var row models.Client
	if err = s.DB.WithContext(ctx).Where("public_key_hash=? AND status<>?", hash, agentuse.DevicePending).Take(&row).Error; err != nil {
		return agentuse.Device{}, Peer{}, database.RecordError(err)
	}
	d, err := deviceView(row)
	if err != nil {
		return agentuse.Device{}, Peer{}, err
	}
	return d, Peer{DeviceID: row.ID, Namespace: row.Namespace, Generation: row.CredentialGeneration, keyHash: hash}, nil
}

// CheckPeer rechecks a live connection without loading harnesses or permissions.
func (s *Service) CheckPeer(ctx context.Context, p Peer) error {
	var found int
	return s.DB.WithContext(ctx).Model(&models.Client{}).Select("1").
		Where("id=? AND namespace=? AND public_key_hash=? AND credential_generation=? AND status<>?", p.DeviceID, p.Namespace, p.keyHash, p.Generation, agentuse.DevicePending).Row().Scan(&found)
}
