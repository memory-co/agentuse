package decision

import (
	"context"
	"encoding/json"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
	"strings"
)

func (s *Service) Questions(ctx context.Context, q *gorm.DB, conversation, runID string, pending bool) ([]agentuse.Question, error) {
	query := q.WithContext(ctx).Model(&models.Decision{}).Where("namespace=?", workspace.ID(ctx))
	if pending {
		query = query.Where(open).Where("root_id=? OR conversation_id=?", conversation, conversation)
	} else {
		query = query.Where("conversation_id=?", conversation)
	}
	if runID != "" {
		query = query.Where("run_id=?", runID)
	}
	latest := latestError(ctx, q)
	var rows []decisionRow
	if err := query.Select("v2_decisions.*,(?) AS delivery_error", latest).Order("created_at,request_id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]agentuse.Question, len(rows))
	for i, row := range rows {
		question, err := row.question()
		if err != nil {
			return nil, err
		}
		out[i] = question
	}
	return out, nil
}

type decisionRow struct {
	models.Decision
	DeliveryError string
}

func (row decisionRow) question() (agentuse.Question, error) {
	r := agentuse.Question{Deferred: row.Deferred, ResumeMessageID: row.ResumeMessageID, ResumeRunID: row.ResumeRunID, AgentID: row.AgentID, AnsweredAt: row.AnsweredAt, RequestID: row.RequestID, ConversationID: row.ConversationID, RunID: row.RunID, Payload: json.RawMessage(row.Payload), State: row.State, CreatedAt: row.CreatedAt, DeliveryError: row.DeliveryError}
	if row.State == "replied" && row.Answer == nil {
		// Old adapters only persisted the answer inside the request snapshot.
		var snapshot struct{ Answer json.RawMessage }
		if err := json.Unmarshal(r.Payload, &snapshot); err != nil {
			return agentuse.Question{}, err
		}
		r.Answer = snapshot.Answer
	}
	if row.Answer != nil {
		r.Answer = json.RawMessage(*row.Answer)
	}
	if row.AnsweredBy != nil {
		r.AnsweredBy = *row.AnsweredBy
	}
	return r, nil
}

// Personal uses the role in each workspace, independent of the active workspace.
func (s *Service) Personal(ctx context.Context, db *gorm.DB, user, view string, page int, filters agentuse.DecisionFilterGroups) (agentuse.PersonalDecisions, error) {
	result := agentuse.PersonalDecisions{Items: []agentuse.PersonalDecision{}}
	query := db.WithContext(ctx).Model(&models.Decision{}).
		Joins("JOIN v2_namespace_members wm ON wm.namespace=v2_decisions.namespace AND wm.user_id=?", user).
		Joins("JOIN v2_conversations c ON c.namespace=v2_decisions.namespace AND c.id=v2_decisions.conversation_id").
		Joins("JOIN v2_namespaces w ON w.id=v2_decisions.namespace")
	order := "v2_decisions.created_at DESC, v2_decisions.request_id"
	const pending = "v2_decisions.state IN ('pending','submitting') AND (wm.role='admin' OR c.user_id=?)"
	const replied = "v2_decisions.state='replied' AND v2_decisions.answered_by=?"
	switch view {
	case "all":
		query = query.Where("(("+pending+") OR ("+replied+"))", user, user)
		order = "COALESCE(v2_decisions.answered_at,v2_decisions.created_at) DESC, v2_decisions.request_id"
	case "replied":
		query = query.Where(replied, user)
		order = "v2_decisions.answered_at DESC, v2_decisions.request_id"
	default:
		query = query.Where(pending, user)
	}
	// Apply the filter groups within the authorized set, before counting and paging.
	var groups []string
	var args []any
	for _, group := range filters {
		var conditions []string
		for _, c := range group {
			if c.Field == "workspace_id" {
				conditions = append(conditions, "v2_decisions.namespace=?")
				args = append(args, c.Value)
			} else if c.Value == "pending" {
				conditions = append(conditions, "v2_decisions.state IN ('pending','submitting')")
			} else {
				conditions = append(conditions, "v2_decisions.state='replied'")
			}
		}
		groups = append(groups, "("+strings.Join(conditions, " AND ")+")")
	}
	if len(groups) > 0 {
		query = query.Where("("+strings.Join(groups, " OR ")+")", args...)
	}
	if err := query.Count(&result.Total).Error; err != nil || view == "count" || result.Total == 0 {
		return result, err
	}
	var rows []struct {
		DecisionRow   decisionRow `gorm:"embedded"`
		WorkspaceName string
		Title         string
	}
	const size = 20
	if err := query.Select("v2_decisions.*,w.name AS workspace_name,c.title AS title,(?) AS delivery_error", latestError(ctx, db)).Order(order).Limit(size).Offset((page - 1) * size).Find(&rows).Error; err != nil {
		return result, err
	}
	for _, row := range rows {
		q, err := row.DecisionRow.question()
		if err != nil {
			return result, err
		}
		result.Items = append(result.Items, agentuse.PersonalDecision{WorkspaceID: row.DecisionRow.Namespace, WorkspaceName: row.WorkspaceName, Title: row.Title, Question: q})
	}
	return result, nil
}

func latestError(ctx context.Context, q *gorm.DB) *gorm.DB {
	return q.WithContext(ctx).Table("v2_run_controls c").Select("c.error").
		Where("c.run_id=v2_decisions.run_id AND c.request_id=v2_decisions.request_id AND c.kind='answer' AND c.state='failed' AND v2_decisions.state='pending'").Order("c.created_at DESC,c.seq DESC").Limit(1)
}
