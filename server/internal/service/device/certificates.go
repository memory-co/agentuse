package device

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func (s *Service) Enroll(ctx context.Context, policy securews.Policy, auth securews.Authentication) (agentuse.Device, []byte, error) {
	keyHash, err := securews.VerifyEnrollment(policy, auth)
	if err != nil {
		return agentuse.Device{}, nil, err
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return agentuse.Device{}, nil, err
	}
	defer tx.Rollback()
	var stored models.Device
	if err = tx.WithContext(ctx).Where("public_key_hash=?", keyHash).Take(&stored).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = database.ErrNotFound
		}
		return agentuse.Device{}, nil, err
	}
	if !auth.WorkspaceEndpoints && stored.Namespace != workspace.DefaultID {
		return agentuse.Device{}, nil, fmt.Errorf("client does not support workspace endpoints")
	}
	ctx = workspace.WithID(ctx, stored.Namespace)
	raw, err := s.Identity.Issue(auth.CSR, stored.ID, stored.CredentialGeneration, s.Now())
	if err != nil {
		return agentuse.Device{}, nil, err
	}
	cert, err := securews.VerifyDevice(s.Identity.CA, raw, s.Now())
	if err != nil {
		return agentuse.Device{}, nil, err
	}
	if err = s.recordCertificate(ctx, tx, cert); err != nil {
		return agentuse.Device{}, nil, err
	}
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
		if err = tx.WithContext(ctx).Model(&models.Device{}).Where("id=?", stored.ID).
			Updates(map[string]any{"name": name, "hostname": hostname, "status": agentuse.DeviceOffline}).Error; err != nil {
			return agentuse.Device{}, nil, err
		}
	}

	if err = tx.Commit().Error; err != nil {
		return agentuse.Device{}, nil, err
	}
	d, err := s.GetDevice(ctx, agentuse.User{Role: agentuse.RoleAdmin}, stored.ID)
	if err == nil && firstEnrollment {
		s.publishChange(d)
	}
	return d, raw, err
}

func (s *Service) recordCertificate(ctx context.Context, tx *gorm.DB, p securews.Peer) error {
	return tx.WithContext(ctx).Create(&models.DeviceCertificate{Namespace: workspace.ID(ctx), Serial: p.Serial, DeviceID: p.DeviceID, Generation: p.Generation, KeyHash: p.KeyHash, NotBefore: p.Certificate.NotBefore.Unix(), NotAfter: p.NotAfter.Unix()}).Error
}

func (s *Service) AuthenticateCertificate(ctx context.Context, p securews.Peer) (agentuse.Device, error) {
	var id string
	err := s.DB.WithContext(ctx).Table("v2_device_certificates c").Select("d.namespace").Joins("JOIN v2_devices d ON d.id=c.device_id AND d.credential_generation=c.generation").Where("c.serial=? AND c.device_id=? AND c.generation=? AND c.key_hash=? AND c.revoked_at IS NULL AND c.not_before<=? AND c.not_after>?", p.Serial, p.DeviceID, p.Generation, p.KeyHash, s.Now().Unix(), s.Now().Unix()).Row().Scan(&id)
	if err != nil {
		return agentuse.Device{}, err
	}
	return s.GetDevice(workspace.WithID(ctx, id), agentuse.User{Role: agentuse.RoleAdmin}, p.DeviceID)
}

func (s *Service) RenewCertificate(ctx context.Context, p securews.Peer, csr []byte) ([]byte, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Check the current generation and serial inside the same transaction.
	var count int64
	if err = tx.WithContext(ctx).Table("v2_device_certificates c").Joins("JOIN v2_devices d ON d.id=c.device_id AND d.credential_generation=c.generation").Where("c.serial=? AND c.device_id=? AND c.revoked_at IS NULL AND c.not_after>?", p.Serial, p.DeviceID, s.Now().Unix()).Count(&count).Error; err != nil || count != 1 {
		return nil, fmt.Errorf("device credential cannot renew")
	}
	raw, err := s.Identity.Issue(csr, p.DeviceID, p.Generation, s.Now())
	if err != nil {
		return nil, err
	}
	cert, err := securews.VerifyDevice(s.Identity.CA, raw, s.Now())
	if err != nil {
		return nil, err
	}
	if cert.KeyHash != p.KeyHash {
		return nil, fmt.Errorf("renewal must prove the existing device key")
	}
	if err = s.recordCertificate(ctx, tx, cert); err != nil {
		return nil, err
	}
	// Keep the old certificate valid until its original expiry. A lost renewal
	// reply must not strand the device before its new material is atomically saved.

	return raw, tx.Commit().Error
}

func (s *Service) revokeCertificates(ctx context.Context, tx *gorm.DB, device string) error {
	if err := tx.WithContext(ctx).Model(&models.DeviceCertificate{}).Where("device_id=? AND revoked_at IS NULL", device).Update("revoked_at", s.Now().Unix()).Error; err != nil {
		return err
	}
	return tx.WithContext(ctx).Model(&models.Device{}).Where("id=?", device).Update("credential_generation", gorm.Expr("credential_generation+1")).Error
}
