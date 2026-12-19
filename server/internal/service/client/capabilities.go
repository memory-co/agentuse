// Device capabilities are snapshots of the connected Client and its harnesses.
package client

import (
	"context"
	"encoding/json"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

// Load both collections in bounded batches, including devices with no reports.
func (s *Service) loadCapabilities(ctx context.Context, byID map[string]*agentuse.Device) error {
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	for len(ids) > 0 {
		batch := ids[:min(len(ids), 500)]
		ids = ids[len(batch):]
		var caps []models.DeviceCapability
		if err := s.DB.WithContext(ctx).Where("device_id IN ?", batch).Order("capability").Find(&caps).Error; err != nil {
			return err
		}
		for _, r := range caps {
			d := byID[r.DeviceID]
			d.Capabilities = append(d.Capabilities, r.Capability)
		}
		var rows []struct {
			models.DeviceHarness
			Shared bool
		}
		if err := s.DB.WithContext(ctx).Table("v2_device_harnesses h").
			Select("h.device_id,h.user_id,h.harness,h.version,h.harness_revision,h.capabilities,h.usage,h.usage_updated_at,h.available,h.updated_at,(?) AS shared", permission.Allowed(s.DB, permission.DeviceHarness, "h", "", "", permission.Use)).
			Where("h.device_id IN ?", batch).Order("h.harness").Scan(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			h := agentuse.DeviceHarness{
				DeviceID: r.DeviceID, UserID: r.UserID, Harness: r.Harness,
				HarnessRevision: string(r.HarnessRevision), Available: r.Available != 0,
				Scope: harnessScope(r.Shared), UpdatedAt: r.UpdatedAt,
			}
			if r.Version != nil {
				h.Version = *r.Version
			}
			if err := json.Unmarshal([]byte(r.Capabilities), &h.Capabilities); err != nil {
				return err
			}
			if r.Usage != nil {
				if err := json.Unmarshal([]byte(*r.Usage), &h.Usage); err != nil {
					return err
				}
				h.UsageUpdatedAt = r.UsageUpdatedAt
			}
			d := byID[r.DeviceID]
			d.Harnesses = append(d.Harnesses, h)
		}
	}
	return nil
}
