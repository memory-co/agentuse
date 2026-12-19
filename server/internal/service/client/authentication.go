package client

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/nodequery"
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
	var pending models.NodePending
	lock := clause.Locking{Strength: "UPDATE"}
	err = tx.Clauses(lock).Where("client_public_key_hash=?", keyHash).Take(&pending).Error
	sn := protocol.CanonicalSN(auth.Enrollment.SN, auth.Enrollment.Container)
	if sn == "" {
		return agentuse.Device{}, securews.ErrCredential
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// The enrollment reply may have been lost after commit.
		var row nodequery.Client
		if err = nodequery.RegisteredClient(tx).Where("client_public_key_hash=? AND id=? AND client_status<>?", keyHash, sn, agentuse.DevicePending).Take(&row).Error; err != nil {
			return agentuse.Device{}, database.RecordError(err)
		}
		if auth.Enrollment.Namespace != "" && row.Namespace != auth.Enrollment.Namespace {
			return agentuse.Device{}, securews.ErrCredential
		}
		return deviceView(row)
	}
	if err != nil {
		return agentuse.Device{}, err
	}
	now := s.Now().Unix()
	if pending.ExpiresAt <= now || auth.Enrollment.Namespace != "" && auth.Enrollment.Namespace != pending.Namespace {
		return agentuse.Device{}, securews.ErrCredential
	}
	ctx = workspace.WithID(ctx, pending.Namespace)
	if err := s.Nodes.RegisterClient(tx, pending, sn, auth.Hostname, auth.Enrollment.Container, now); err != nil {
		return agentuse.Device{}, err
	}
	res := tx.Delete(&pending)
	if res.Error != nil {
		return agentuse.Device{}, res.Error
	}
	if res.RowsAffected != 1 {
		return agentuse.Device{}, database.ErrResourceConflict
	}
	if err = tx.Commit().Error; err != nil {
		return agentuse.Device{}, err
	}
	d, err := s.GetDevice(ctx, agentuse.User{Role: agentuse.RoleAdmin}, pending.ClientID)
	if err == nil {
		s.PublishChange(d)
	}
	return d, err
}

// Peer comes exclusively from a verified key and its current registration.
type Peer struct {
	DeviceID      string
	Namespace     string
	PublicKeyHash string `json:"-"`
}

func (s *Service) Authenticate(ctx context.Context, policy securews.Policy, auth securews.Authentication) (agentuse.Device, Peer, error) {
	hash, err := securews.VerifyProof(policy, auth)
	if err != nil {
		return agentuse.Device{}, Peer{}, err
	}
	var row nodequery.Client
	if err = nodequery.RegisteredClient(s.DB.WithContext(ctx)).Where("client_public_key_hash=? AND client_status<>?", hash, agentuse.DevicePending).Take(&row).Error; err != nil {
		return agentuse.Device{}, Peer{}, database.RecordError(err)
	}
	d, err := deviceView(row)
	if err != nil {
		return agentuse.Device{}, Peer{}, err
	}
	return d, Peer{DeviceID: row.ID, Namespace: row.Namespace, PublicKeyHash: hash}, nil
}

// CheckPeer rechecks a live connection without loading harnesses or permissions.
func (s *Service) CheckPeer(ctx context.Context, p Peer) error {
	var found int
	return nodequery.Registered(s.DB.WithContext(ctx)).Select("1").
		Where("client_id=? AND namespace=? AND client_public_key_hash=? AND client_status<>?", p.DeviceID, p.Namespace, p.PublicKeyHash, agentuse.DevicePending).Row().Scan(&found)
}
