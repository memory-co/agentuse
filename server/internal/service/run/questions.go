package run

import (
	"context"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/decision"
)

func (s *Service) RunQuestions(ctx context.Context, conversation string) ([]agentuse.Question, error) {
	return s.QuestionsIn(ctx, s.DB, conversation, "")
}

func (s *Service) QuestionsIn(ctx context.Context, q *gorm.DB, conversation, runID string) ([]agentuse.Question, error) {
	return s.Decisions.Questions(ctx, q, conversation, runID, false)
}

func (s *Service) PendingDecisions(ctx context.Context, q *gorm.DB, conversation string) ([]agentuse.Question, error) {
	return s.Decisions.Questions(ctx, q, conversation, "", true)
}

func (s *Service) ReplyRequest(ctx context.Context, u agentuse.User, conversation, run, request string, answer json.RawMessage) error {
	r, err := s.runForControl(ctx, u, conversation, run)
	if err != nil {
		return err
	}
	if !json.Valid(answer) {
		return fmt.Errorf("answer must be JSON")
	}
	if r.Status == "completed" {
		err = s.Database.Tx(ctx, func(tx *gorm.DB) error {
			return s.Decisions.AnswerDeferred(ctx, tx, r, request, u.ID, answer, s.Now().Unix(), func(text string) (string, error) {
				return s.ConversationService.ResumeDecision(ctx, tx, u, r, text)
			})
		})
		if err == nil {
			s.ConversationService.MessageCommitted(ctx, conversation)
		}
		return err
	}
	if r.Status != "running" && r.Status != "waiting" {
		return ErrQuestionClosed
	}
	_, err = s.queueControl(ctx, r, protocol.TypeAnswer, request, answer, u.ID)
	return err
}

var ErrQuestionClosed = decision.ErrClosed
