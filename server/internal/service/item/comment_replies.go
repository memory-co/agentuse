package item

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
)

type CommentRoute struct {
	OriginID string
	AgentID  string
}

type commentExecution struct {
	CommentRoute      `gorm:"embedded"`
	Status            string
	MessageID         string
	Body              string
	Error             string
	CreatedAt         int64
	Delegated         bool
	AwaitingReview    bool
	ReviewUnavailable bool
}

type commentProgress struct {
	reply             sdk.ItemCommentReply
	waiting           bool
	running           bool
	reviewUnavailable bool
}

func (s *Service) loadCommentReplies(ctx context.Context, tx *gorm.DB, conversation sdk.Conversation, items []sdk.IssueUpdate, origins []string, positions map[string]int) error {
	targets := database.MessageTargets(s.DB, "m", "t")
	var routes []struct {
		CommentRoute             `gorm:"embedded"`
		AgentName, DeliveryError string
	}
	if err := tx.WithContext(ctx).Table(targets.From).
		Select("m.id AS origin_id,? AS agent_id,COALESCE(v.name,'') AS agent_name,COALESCE(?,'null') AS delivery_error", gorm.Expr(targets.Key), gorm.Expr(targets.Error)).
		Joins("LEFT JOIN v2_agent_versions v ON v.namespace=m.namespace AND v.id=?", gorm.Expr(targets.Version)).
		Where("m.namespace=? AND m.conversation_id=? AND m.id IN ?", conversation.WorkspaceID, conversation.ID, origins).
		Order(targets.Key).Scan(&routes).Error; err != nil {
		return err
	}

	progress := make(map[CommentRoute]*commentProgress, len(routes))
	for _, route := range routes {
		reply := sdk.ItemCommentReply{AgentID: route.AgentID, AgentName: route.AgentName, Status: "pending"}
		var failure *sdk.MessageError
		if err := json.Unmarshal([]byte(route.DeliveryError), &failure); err != nil {
			return err
		}
		if failure != nil && !failure.Uncertain {
			reply.Status, reply.Error = "failed", failure.Error
		}
		progress[route.CommentRoute] = &commentProgress{reply: reply}
	}

	// Only explicit continuations and review messages inherit the original comment.
	reportTargets := database.MessageTargets(s.DB, "report", "target")
	pending := tx.Table(reportTargets.From).Select("1").
		Where("report.id=d.report_message_id").
		Where("r.agent_id=?", gorm.Expr(reportTargets.Key)).
		Where(reportTargets.Pending)
	pendingResume := tx.Table(reportTargets.From).Select("1").
		Where("report.id=d.resume_message_id").
		Where("r.agent_id=?", gorm.Expr(reportTargets.Key)).
		Where(reportTargets.Pending)
	var executions []commentExecution
	if err := tx.WithContext(ctx).Raw(`
		WITH RECURSIVE links AS (
			SELECT parent_run_id,report_message_id,namespace,parent_conversation_id FROM v2_conversation_run_delegations WHERE parent_conversation_id=?
			UNION ALL
			SELECT run_id,resume_message_id,namespace,conversation_id FROM v2_decisions WHERE conversation_id=? AND resume_message_id IS NOT NULL
		), chain(origin_id, run_id, agent_id) AS (
			SELECT i.message_id, r.id, r.agent_id FROM v2_run_inputs i JOIN v2_runs r ON r.id=i.run_id
			WHERE r.namespace=? AND r.conversation_id=? AND i.message_id IN ?
			UNION
			SELECT previous.origin_id, review.id, review.agent_id
			FROM chain previous
			JOIN links d ON d.parent_run_id=previous.run_id
			JOIN v2_run_inputs i ON i.message_id=d.report_message_id
			JOIN v2_runs review ON review.id=i.run_id AND review.agent_id=previous.agent_id
			AND review.namespace=d.namespace AND review.conversation_id=d.parent_conversation_id
		), unreviewed AS (
			SELECT r.id AS run_id, CASE
				WHEN d.report_message_id IS NULL AND EXISTS (
					SELECT 1 FROM v2_conversations child WHERE child.id=d.child_conversation_id
				) THEN 'pending'
				WHEN EXISTS (?) THEN 'pending'
				ELSE 'unavailable'
			END AS state
			FROM (SELECT DISTINCT run_id FROM chain) executions
			JOIN v2_runs r ON r.id=executions.run_id
			JOIN v2_conversation_run_delegations d ON d.parent_run_id=r.id
			WHERE NOT EXISTS (
				SELECT 1 FROM v2_run_inputs i JOIN v2_runs review ON review.id=i.run_id
				WHERE i.message_id=d.report_message_id AND review.agent_id=r.agent_id
			)
		)
		SELECT chain.origin_id,chain.agent_id,CASE
			WHEN EXISTS (SELECT 1 FROM v2_decisions d WHERE d.run_id=r.id AND d.deferred AND d.state='pending') THEN 'waiting'
			WHEN EXISTS (SELECT 1 FROM v2_decisions d WHERE d.run_id=r.id AND d.resume_message_id IS NOT NULL AND d.resume_run_id IS NULL AND EXISTS (?)) THEN 'running'
			WHEN EXISTS (SELECT 1 FROM v2_decisions d WHERE d.run_id=r.id AND d.resume_message_id IS NOT NULL AND d.resume_run_id IS NULL) THEN 'failed'
			WHEN EXISTS (SELECT 1 FROM v2_decisions d WHERE d.run_id=r.id AND d.deferred AND d.state='cancelled') THEN 'cancelled'
			ELSE r.status END AS status,
			COALESCE(answer.id,'') AS message_id, COALESCE(answer.content,'') AS body,
			r.error, COALESCE(answer.created_at,r.updated_at) AS created_at,
			CASE WHEN EXISTS (SELECT 1 FROM v2_conversation_run_delegations d WHERE d.parent_run_id=r.id)
				THEN 1 ELSE 0 END AS delegated,
			CASE WHEN EXISTS (SELECT 1 FROM unreviewed u WHERE u.run_id=r.id AND u.state='pending')
				THEN 1 ELSE 0 END AS awaiting_review,
			CASE WHEN EXISTS (SELECT 1 FROM unreviewed u WHERE u.run_id=r.id AND u.state='unavailable')
				THEN 1 ELSE 0 END AS review_unavailable
		FROM chain JOIN v2_runs r ON r.id=chain.run_id
		JOIN v2_messages first_input ON first_input.id=r.first_message_id
		LEFT JOIN v2_messages answer ON answer.id=r.result_message_id AND answer.conversation_id=r.conversation_id
		ORDER BY first_input.seq,r.id`, conversation.ID, conversation.ID, conversation.WorkspaceID, conversation.ID, origins, pending, pendingResume).Scan(&executions).Error; err != nil {
		return err
	}

	for _, execution := range executions {
		state := progress[execution.CommentRoute]
		if state != nil {
			state.record(execution)
		}
	}
	for _, route := range routes {
		state := progress[route.CommentRoute]
		reply := state.reply
		switch {
		case state.waiting || state.running:
			if state.waiting {
				reply.Status = "waiting"
			} else {
				reply.Status = "running"
			}
			reply.MessageID, reply.Body, reply.Error, reply.CreatedAt = "", "", "", 0
		case conversation.IssueStatus == "closed" && (reply.Status == "pending" || state.reviewUnavailable):
			reply.Status = "cancelled"
			reply.MessageID, reply.Body, reply.Error, reply.CreatedAt = "", "", "", 0
		case state.reviewUnavailable:
			reply.Status = "failed"
			reply.MessageID, reply.Body, reply.Error, reply.CreatedAt = "", "", "", 0
		}
		i := positions[route.OriginID]
		items[i].Replies = append(items[i].Replies, reply)
	}
	return nil
}

func (state *commentProgress) record(execution commentExecution) {
	state.reviewUnavailable = state.reviewUnavailable || (execution.Status == "completed" && execution.ReviewUnavailable)
	switch {
	case execution.Status == "waiting":
		state.waiting = true
	case execution.Status == "running" || (execution.Status == "completed" && execution.AwaitingReview):
		state.running = true
	case !execution.Delegated || execution.Status != "completed":
		state.reply.Status = execution.Status
		state.reply.MessageID = execution.MessageID
		state.reply.Body = execution.Body
		state.reply.Error = execution.Error
		state.reply.CreatedAt = execution.CreatedAt
	}
}

// IsCommentDelivery walks back from a child report to the inputs of the
// requesting manager. A comment response is already included in the activity.
func (s *Service) IsCommentDelivery(ctx context.Context, tx *gorm.DB, conversation, message, agent string) (bool, error) {
	var count int64
	err := tx.WithContext(ctx).Raw(`
		WITH RECURSIVE links AS (
			SELECT parent_run_id,report_message_id FROM v2_conversation_run_delegations WHERE parent_conversation_id=?
			UNION ALL
			SELECT run_id,resume_message_id FROM v2_decisions WHERE conversation_id=? AND resume_message_id IS NOT NULL
		), ancestors(message_id) AS (
			SELECT id FROM v2_messages WHERE id=? AND namespace=? AND conversation_id=?
			UNION
			SELECT i.message_id FROM ancestors a
			JOIN links d ON d.report_message_id=a.message_id
			JOIN v2_runs r ON r.id=d.parent_run_id AND r.agent_id=?
			JOIN v2_run_inputs i ON i.run_id=r.id
		)
		SELECT COUNT(*) FROM ancestors a JOIN v2_issue_updates u ON u.conversation_message_id=a.message_id`,
		conversation, conversation, message, workspace.ID(ctx), conversation, agent).Scan(&count).Error
	return count > 0, err
}
