package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func (s *Service) RunQuestions(ctx context.Context, conversation string) ([]agentuse.Question, error) {
	return s.QuestionsIn(ctx, s.DB, conversation, "")
}

func (s *Service) QuestionsIn(ctx context.Context, q *gorm.DB, conversation, runID string) ([]agentuse.Question, error) {
	query := q.WithContext(ctx).Model(&models.RunRequest{}).Where("conversation_id=?", conversation)
	if runID != "" {
		query = query.Where("run_id=?", runID)
	}
	latest := q.WithContext(ctx).Table("run_controls c").Select("c.error").
		Where("c.request_id=run_requests.request_id AND c.kind='answer'").Order("c.created_at DESC,c.seq DESC").Limit(1)
	var rows []struct {
		models.RunRequest
		DeliveryError string
	}
	if err := query.Select("run_requests.*,(?) AS delivery_error", latest).Order("created_at,request_id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]agentuse.Question, len(rows))
	for i, row := range rows {
		r := agentuse.Question{RequestID: row.RequestID, ConversationID: row.ConversationID, RunID: row.RunID, Payload: json.RawMessage(row.Payload), State: row.State, CreatedAt: row.CreatedAt, DeliveryError: row.DeliveryError}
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

func (s *Service) ReplyRequest(ctx context.Context, u agentuse.User, conversation, run, request string, answer json.RawMessage) error {
	r, err := s.runForControl(ctx, u, conversation, run)
	if err != nil {
		return err
	}
	if r.Status != "running" && r.Status != "waiting" {
		return ErrQuestionClosed
	}
	if !json.Valid(answer) {
		return fmt.Errorf("answer must be JSON")
	}
	var state string
	if err = s.DB.WithContext(ctx).Model(&models.RunRequest{}).Select("state").Where("request_id=? AND run_id=?", request, run).Row().Scan(&state); err != nil {
		return err
	}
	if state != "pending" {
		return ErrQuestionClosed
	}
	_, err = s.queueControl(ctx, r, protocol.TypeAnswer, request, answer, u.ID)
	return err
}

var ErrQuestionClosed = errors.New("request is no longer awaiting a reply")
