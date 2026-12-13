package device

import (
	"context"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

// ListHarnesses exposes reported identities only, never adapter configuration.
func (s *Service) ListHarnesses(ctx context.Context, u agentuse.User) ([]agentuse.Harness, error) {
	var names []string
	if err := usableHarnesses(ctx, s.DB, u.ID).Distinct("harness").Where("available=1").Order("harness").Pluck("harness", &names).Error; err != nil {
		return nil, err
	}
	out := make([]agentuse.Harness, 0, len(names))
	for _, name := range names {
		out = append(out, agentuse.Harness{Name: name, Kind: "reported", DisplayName: name})
	}
	return out, nil
}

// ReportedHarness is the public identity snapshot reported by a connected device.
type ReportedHarness struct {
	Usage        *agentuse.HarnessUsage  `json:"usage,omitempty"`
	Catalog      *agentuse.RuntimeModels `json:"catalog,omitempty"`
	Capabilities []string                `json:"capabilities,omitempty"`
	Revision     string                  `json:"revision,omitempty"`
	Name         string                  `json:"name"`
	Version      string                  `json:"version,omitempty"`
}

func harnessScope(shared bool) string {
	if shared {
		return agentuse.HarnessNamespace
	}
	return agentuse.HarnessPrivate
}

func namespaceUse() []agentuse.AccessGrant {
	return []agentuse.AccessGrant{{Subject: agentuse.AccessSubject{Kind: permission.Namespace}, Role: permission.Use}}
}

// Only the registering user may share their local CLIs. The scope is a
// projection of the grant, never a second persisted permission.
func (s *Service) setHarnessScope(ctx context.Context, tx *gorm.DB, u agentuse.User, deviceID, name, scope string) (bool, error) {
	grants := []agentuse.AccessGrant{}
	switch scope {
	case agentuse.HarnessNamespace:
		grants = namespaceUse()
	case agentuse.HarnessPrivate:
	default:
		return false, permission.ErrInvalid
	}
	var h models.DeviceHarness
	if err := tx.Select("id", "user_id").Where("workspace_id=? AND device_id=? AND harness=? AND user_id=?",
		workspace.ID(ctx), deviceID, name, u.ID).Take(&h).Error; err != nil {
		return false, database.RecordError(err)
	}
	r := permission.Resource{Kind: permission.DeviceHarness, ID: h.ID, Owner: h.UserID}
	previous, err := s.Permissions.Grants(ctx, tx, r.Kind, r.ID)
	if err != nil || harnessScope(permission.Allows(previous, "", "", permission.Use)) == scope {
		return false, err
	}
	return true, s.Permissions.Replace(ctx, tx, u, r, grants)
}

func (s *Service) clearHarnesses(ctx context.Context, tx *gorm.DB, deviceID string) (bool, error) {
	rows := tx.Model(&models.DeviceHarness{}).Where("workspace_id=? AND device_id=?", workspace.ID(ctx), deviceID)
	shared, err := s.Permissions.DeleteAccessIn(ctx, tx, permission.DeviceHarness, rows.Select("id"))
	if err != nil {
		return false, err
	}
	return shared, rows.Delete(&models.DeviceHarness{}).Error
}
