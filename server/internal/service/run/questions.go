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
	if r.Status != "running" && r.Status != "waiting" {
		return ErrQuestionClosed
	}
	if !json.Valid(answer) {
		return fmt.Errorf("answer must be JSON")
	}
	_, err = s.queueControl(ctx, r, protocol.TypeAnswer, request, answer, u.ID)
	return err
}

var ErrQuestionClosed = decision.ErrClosed
