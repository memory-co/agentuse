package test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/protocol"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/inbox"
	"github.com/memory-co/agentuse/server/internal/service/run"
	"gorm.io/gorm"
)

func TestChildDecisionsBatchAndUnread(t *testing.T) {
	ctx := t.Context()
	f := roundSetup(t, true)
	s := f.s
	s.Now = time.Now
	member, _, _, err := s.UserService.CreateUser(ctx, "reader", "Reader", "reader@example.test", sdk.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ConversationService.SetMember(ctx, f.u, f.parent.ID, member.ID, true); err != nil {
		t.Fatal(err)
	}
	id := f.runs[f.executor.ID]
	report := func(seq int64, event map[string]any) {
		event["run_id"] = id
		reportNative(t, s, f.d, f.inputs[f.executor.ID], "child-"+f.executor.ID, seq, event)
	}
	batch := map[string]any{"type": "request", "request_id": "batch", "state": "pending", "kind": "question", "questions": []map[string]any{
		{"id": "language", "text": "Language?", "multiple": false}, {"id": "tests", "text": "Tests?", "multiple": true},
	}}
	report(2, batch)
	report(3, batch)
	check := func(n int64) {
		t.Helper()
		for _, user := range []sdk.User{f.u, member} {
			list, err := s.ConversationService.Inbox(ctx, user, 100)
			if err != nil || len(list) != 1 || list[0].Conversation.ID != f.parent.ID || list[0].DecisionCount != n || list[0].UnreadCount != n {
				t.Fatalf("expected %d pending for %s, got %+v %v", n, user.ID, list, err)
			}
		}
		for _, conv := range []string{f.parent.ID, f.child.ID} {
			detail, err := s.ConversationService.ReadConversationSummary(ctx, f.u, conv, 0)
			if err != nil || int64(len(detail.PendingDecisions)) != n {
				t.Fatalf("pending in %s: %v %v", conv, detail.PendingDecisions, err)
			}
			for _, q := range detail.PendingDecisions {
				if q.ConversationID != f.child.ID || q.AgentID != f.executor.ID {
					t.Fatal("wrong source", q)
				}
			}
		}
	}
	check(1)
	report(4, map[string]any{"type": "request", "request_id": "approval", "state": "pending", "kind": "permission"})
	if err = s.ConversationService.MarkInboxRead(ctx, f.u, f.parent.ID, 999); err != nil {
		t.Fatal(err)
	}
	if err = s.Database.Tx(ctx, func(tx *gorm.DB) error {
		changed, err := s.InboxService.MarkRead(ctx, tx, f.u.ID, inbox.Ref{Type: "conversation", ID: f.parent.ID}, inbox.Ref{Type: "decision", ID: "batch"}, "decision", 999)
		if changed {
			t.Error("ordinary mark-read consumed a decision")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	check(2)
	submit := func(u sdk.User, answer string) error {
		return s.RunService.ReplyRequest(ctx, u, f.child.ID, id, "batch", json.RawMessage(answer))
	}
	const valid = `{"language":"Go","tests":["unit","A,B"]}`
	if err = submit(member, valid); !errors.Is(err, run.ErrAccess) {
		t.Fatal("member answered", err)
	}
	for _, invalid := range []string{`{"language":"Go"}`, `{"language":"Go","extra":"x"}`, `{"language":["Go","C"],"tests":["unit"]}`, `{"language":"Go","tests":[]}`, `{"language":"Go","tests":[" "]}`} {
		if err = submit(f.u, invalid); err == nil {
			t.Fatal("invalid answer", invalid)
		}
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- submit(f.u, valid) }()
	}
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatal("expected a single winning answer", first, second)
	}
	controls, err := s.RunService.PendingControls(ctx, f.d.ID)
	if err != nil || len(controls) != 1 || string(controls[0].Control.Answer) != valid {
		t.Fatal("batch split", controls, err)
	}
	for _, ack := range []string{protocol.AckUnknown, protocol.AckOK} {
		if err = s.RunService.ConfirmControl(ctx, f.d.ID, controls[0].ID, ack, ""); err != nil {
			t.Fatal(err)
		}
		check(2)
	}
	report(5, map[string]any{"type": "request", "request_id": "batch", "state": "replied", "answer": json.RawMessage(valid)})
	report(6, batch)
	check(1)
	r, err := s.RunService.GetRun(ctx, f.u, f.child.ID, id)
	if err != nil || r.Status != "waiting" {
		t.Fatal("other decision still open", r, err)
	}
	report(7, map[string]any{"type": "request", "request_id": "approval", "state": "expired"})
	check(0)
	detail, err := s.ConversationService.ReadRun(ctx, f.u, f.child.ID, id, true)
	if err != nil || len(detail.Questions) != 2 {
		t.Fatal(detail, err)
	}
	for _, q := range detail.Questions {
		if q.RequestID == "batch" && (q.State != "replied" || q.AnsweredBy != f.u.ID || q.AnsweredAt == nil || string(q.Answer) != valid) {
			t.Fatal("missing history", q)
		}
	}
}

func TestDecisionRetryAndTerminalCleanup(t *testing.T) {
	ctx := t.Context()
	f := roundSetup(t, true)
	s := f.s
	id := f.parentRun
	reportNative(t, s, f.d, f.parentInput, "parent-native", 2, map[string]any{"type": "request", "run_id": id, "request_id": "approval", "kind": "permission", "state": "pending"})
	reply := func() {
		if err := s.RunService.ReplyRequest(ctx, f.u, f.parent.ID, id, "approval", json.RawMessage(`"deny"`)); err != nil {
			t.Fatal(err)
		}
	}
	reply()
	controls, err := s.RunService.PendingControls(ctx, f.d.ID)
	if err != nil || len(controls) != 1 {
		t.Fatal(controls, err)
	}
	if err := s.RunService.ConfirmControl(ctx, f.d.ID, controls[0].ID, protocol.AckError, "retry"); err != nil {
		t.Fatal(err)
	}
	detail, err := s.ConversationService.ReadConversationSummary(ctx, f.u, f.parent.ID, 0)
	if err != nil || len(detail.PendingDecisions) != 1 || detail.PendingDecisions[0].State != "pending" || detail.PendingDecisions[0].AnsweredBy != "" {
		t.Fatal(detail, err)
	}
	reply()
	reportNative(t, s, f.d, f.parentInput, "parent-native", 3, map[string]any{"type": "result", "run_id": id, "status": "cancelled", "input_ids": []string{"plan-input"}})
	list, err := s.ConversationService.Inbox(ctx, f.u, 100)
	if err != nil || len(list) != 1 || list[0].DecisionCount != 0 || list[0].Unread {
		t.Fatal(list, err)
	}
	qs, err := s.RunService.RunQuestions(ctx, f.parent.ID)
	if err != nil || len(qs) != 1 || qs[0].State != "cancelled" || qs[0].Answer != nil {
		t.Fatal(qs, err)
	}
	if controls, err = s.RunService.PendingControls(ctx, f.d.ID); err != nil || len(controls) != 0 {
		t.Fatal("stale control", controls, err)
	}
}
