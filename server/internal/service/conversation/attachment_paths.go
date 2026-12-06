// Conversation attachment naming preserves message references across uploads and raw file writes.
package conversation

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/memory-co/agentuse/internal/attachment"
	"github.com/memory-co/agentuse/server/internal/service/file"
	"gorm.io/gorm"
)

// Assign a unique path without replacing bytes already referenced by a message.
func assignAttachmentPath(ctx context.Context, tx *gorm.DB, scope file.Scope, file *attachment.Attachment, suffix bool) error {
	requested, err := attachment.RelativePath(file.RelativePath)
	if err != nil {
		return err
	}
	candidate := requested
	extension := path.Ext(requested)
	stem := strings.TrimSuffix(path.Base(requested), extension)
	occupiedPaths, err := scope.LivePaths(ctx, tx)
	if err != nil {
		return err
	}
	for version := 2; version < 10000; version++ {
		if _, err = attachment.RelativePath(candidate); err != nil {
			return ErrAttachmentPathConflict
		}
		existing := ""
		for _, occupied := range occupiedPaths {
			if (suffix && candidate == occupied) || strings.HasPrefix(occupied, candidate+"/") || strings.HasPrefix(candidate, occupied+"/") {
				existing = occupied
				break
			}
		}
		if existing == "" {
			file.RelativePath = candidate
			return nil
		}
		if !suffix || strings.HasPrefix(candidate, existing+"/") {
			return ErrAttachmentPathConflict
		}
		candidate = path.Join(path.Dir(requested), fmt.Sprintf("%s (%d)%s", stem, version, extension))
	}
	return ErrAttachmentPathConflict
}
