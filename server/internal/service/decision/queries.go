package decision

import (
	"context"
	"encoding/json"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

func (s *Service) Questions(ctx context.Context, q *gorm.DB, conversation, runID string, pending bool) ([]agentuse.Question, error) {
	query := q.WithContext(ctx).Model(&models.Decision{}).Where("workspace_id=?", workspace.ID(ctx))
	if pending {
		query = query.Where(open).Where("root_id=? OR conversation_id=?", conversation, conversation)
	} else {
		query = query.Where("conversation_id=?", conversation)
	}
	if runID != "" {
		query = query.Where("run_id=?", runID)
	}
	latest := q.WithContext(ctx).Table("run_controls c").Select("c.error").
		Where("c.run_id=decisions.run_id AND c.request_id=decisions.request_id AND c.kind='answer' AND c.state='failed' AND decisions.state='pending'").Order("c.created_at DESC,c.seq DESC").Limit(1)
	var rows []struct {
		models.Decision
		DeliveryError string
	}
	if err := query.Select("decisions.*,(?) AS delivery_error", latest).Order("created_at,request_id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]agentuse.Question, len(rows))
	for i, row := range rows {
		r := agentuse.Question{Deferred: row.Deferred, ResumeMessageID: row.ResumeMessageID, ResumeRunID: row.ResumeRunID, AgentID: row.AgentID, AnsweredAt: row.AnsweredAt, RequestID: row.RequestID, ConversationID: row.ConversationID, RunID: row.RunID, Payload: json.RawMessage(row.Payload), State: row.State, CreatedAt: row.CreatedAt, DeliveryError: row.DeliveryError}
		if row.State == "replied" && row.Answer == nil {
			// Old adapters only persisted the answer inside the request snapshot.
			var snapshot struct{ Answer json.RawMessage }
			if err := json.Unmarshal(r.Payload, &snapshot); err != nil {
				return nil, err
			}
			r.Answer = snapshot.Answer
		}
		if row.Answer != nil {
			r.Answer = json.RawMessage(*row.Answer)
		}
		if row.AnsweredBy != nil {
			r.AnsweredBy = *row.AnsweredBy
		}
		out[i] = r
	}
	return out, nil
}
