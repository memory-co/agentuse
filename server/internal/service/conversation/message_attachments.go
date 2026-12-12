// Message attachment snapshots and output attribution belong to conversation orchestration.
package conversation

import (
	"context"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/attachment"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func (s *Service) messageAttachments(ctx context.Context, q *gorm.DB, conversation string, ids []string) ([]sdk.Attachment, error) {
	if len(ids) > 64 {
		return nil, fmt.Errorf("一条消息最多包含 64 个附件")
	}
	files := []sdk.Attachment{}
	seen := map[string]bool{}
	for _, id := range ids {
		if !attachment.ValidID(id, "at_") {
			return nil, fmt.Errorf("附件 ID 不合法")
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		file, err := lookupAttachment(ctx, q, conversation, id)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	return files, nil
}

func mustAttachmentJSON(files []sdk.Attachment) []byte { data, _ := json.Marshal(files); return data }
func (s *Service) attachRunOutputs(ctx context.Context, tx *gorm.DB, run sdk.Run, message string) error {
	files, err := readAttachments(attachments(ctx, tx, run.ConversationID).Where("r.id=?", run.ID))
	if err != nil {
		return err
	}
	return tx.Model(&models.Message{}).Where("id=?", message).Update("attachments", string(mustAttachmentJSON(files))).Error
}
