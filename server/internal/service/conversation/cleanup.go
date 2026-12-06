package conversation

import (
	"context"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/service/file"
)

// Device identity can be removed while published attachments remain available.
func (s *Service) DetachDeviceAttachments(ctx context.Context, tx *gorm.DB, device string) error {
	return file.DetachDevice(ctx, tx, device)
}
