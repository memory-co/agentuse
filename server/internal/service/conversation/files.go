// Conversation file operations apply business policy before calling fileService.
package conversation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/memory-co/agentuse/internal/attachment"
	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/file"
	"gorm.io/gorm"
)

func conversationFileScope(ctx context.Context, conversation string) file.Scope {
	return file.Scope{WorkspaceID: workspace.ID(ctx), Kind: "conversation", ID: conversation}
}

func (s *Service) OpenConversationFile(ctx context.Context, a AttachmentAccess, conversation, path string, version int64) (io.ReadCloser, int64, error) {
	if _, err := attachment.RelativePath(path); err != nil {
		return nil, 0, err
	}
	if _, err := s.attachmentConversation(ctx, s.DB, a, conversation, false); err != nil {
		return nil, 0, err
	}
	if s.Files == nil {
		return nil, 0, fmt.Errorf("file storage unavailable")
	}
	use, err := conversationFileScope(ctx, conversation).Resolve(ctx, s.DB, path, version)
	if err != nil {
		return nil, 0, err
	}
	return s.Files.OpenUse(ctx, s.DB, use.WorkspaceID, *use.FileSHA256)
}

func (s *Service) PutConversationFile(ctx context.Context, a AttachmentAccess, conversation, name string, source io.Reader, expected *int64) (int64, error) {
	if _, err := attachment.RelativePath(name); err != nil {
		return 0, err
	}
	if a.DeviceID != "" && (name == "user_input" || strings.HasPrefix(name, "user_input/")) {
		return 0, fmt.Errorf("user_input/ is reserved for user uploads")
	}
	if _, err := s.attachmentConversation(ctx, s.DB, a, conversation, true); err != nil {
		return 0, err
	}
	staged, digest, size, err := file.Stage(source, s.conversationAttachmentLimits.MaxBytes)
	if errors.Is(err, file.ErrTooLarge) {
		return 0, ErrAttachmentQuota
	}
	if err != nil {
		return 0, err
	}
	defer os.Remove(staged.Name())
	defer staged.Close()
	metadata := attachment.Attachment{
		ID: s.NewAttachmentID(), ConversationID: conversation, RelativePath: name, Filename: path.Base(name),
		ContentType: "application/octet-stream", SHA256: digest, SizeBytes: size,
		CreatedBy: a.User.ID, CreatedAt: s.Now().Unix(), Source: "user", DeviceID: a.DeviceID, CreatedByRunID: a.RunID,
	}
	if a.DeviceID != "" {
		metadata.Source = "device"
	}
	if err := s.commitAttachment(ctx, a, &metadata, staged, false, expected); err != nil {
		return 0, err
	}
	return metadata.Version, nil
}

func (s *Service) fileDeletion(a AttachmentAccess, path string) *models.FileUse {
	return &models.FileUse{ID: s.NewAttachmentID(), Path: models.Text(path), CreatedBy: a.User.ID, CreatedAt: s.Now().Unix(), Source: "user"}
}

func (s *Service) DeleteConversationFile(ctx context.Context, a AttachmentAccess, conversation, path string, expected *int64) (int64, error) {
	if a.DeviceID != "" {
		return 0, ErrAttachmentUnauthorized
	}
	if _, err := attachment.RelativePath(path); err != nil {
		return 0, err
	}
	marker := s.fileDeletion(a, path)
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.attachmentConversation(ctx, tx, a, conversation, false); err != nil {
			return err
		}
		return conversationFileScope(ctx, conversation).DeletePath(ctx, tx, marker, expected)
	})
	if err == nil {
		s.publishAttachmentsChanged(ctx, conversation)
	}
	return marker.Version, err
}
