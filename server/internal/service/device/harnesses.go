package device

import (
	"context"

	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// ListHarnesses exposes reported identities only, never adapter configuration.
func (s *Service) ListHarnesses(ctx context.Context) ([]agentuse.Harness, error) {
	var names []string
	if err := s.DB.WithContext(ctx).Model(&models.DeviceHarness{}).Distinct("harness").Where("available=1 AND workspace_id=?", workspace.ID(ctx)).Order("harness").Pluck("harness", &names).Error; err != nil {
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
	Capabilities []string `json:"capabilities,omitempty"`
	Revision     string   `json:"revision,omitempty"`
	Name         string   `json:"name"`
	Version      string   `json:"version,omitempty"`
}
