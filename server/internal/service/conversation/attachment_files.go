// Conversation attachment publication coordinates metadata and byte storage through file.Service.
package conversation

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/memory-co/agentuse/internal/attachment"
)

type conversationAttachmentLimits struct{ MaxBytes, ConversationMaxBytes int64 }

func (s *Service) ConfigureConversationAttachments(max, total int64, logger *log.Logger) {
	s.conversationAttachmentLimits = conversationAttachmentLimits{max, total}
	if logger != nil {
		s.Log = logger
	}
}

func (s *Service) OpenAttachmentFile(ctx context.Context, conversation, id string) (io.ReadCloser, error) {
	metadata, err := s.GetAttachment(ctx, conversation, id)
	if err != nil {
		return nil, err
	}
	if s.Files == nil {
		return nil, fmt.Errorf("file storage unavailable")
	}
	stream, _, err := s.Files.OpenUse(ctx, s.DB, metadata.WorkspaceID, metadata.SHA256)
	return stream, err
}

func (s *Service) PublishAttachment(ctx context.Context, a AttachmentAccess, v *attachment.Attachment, temp string) error {
	if v.SizeBytes < 0 || v.SizeBytes > s.conversationAttachmentLimits.MaxBytes {
		return ErrAttachmentQuota
	}
	source, err := os.Open(temp)
	if err != nil {
		return err
	}
	defer source.Close()
	return s.commitAttachment(ctx, a, v, source, true, nil)
}
