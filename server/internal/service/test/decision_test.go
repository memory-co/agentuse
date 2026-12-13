package test

import (
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"strings"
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

func finishWithQuestions(t *testing.T, f roundFixture) string {
	t.Helper()
	agent := f.executor.ID
	id := f.runs[agent]
	q := map[string]any{"type": "request", "kind": "question", "state": "pending", "request_id": "choose", "run_id": id, "questions": []any{
		map[string]any{"id": "dev", "text": "Language?"}, map[string]any{"id": "tests", "text": "Tests?", "multiple": true}}}
	reportNative(t, f.s, f.d, f.inputs[agent], "child-"+agent, 2, map[string]any{"type": "result", "run_id": id, "input_ids": []string{"initial"}, "status": "completed", "output": "", "deferred_questions": []any{q}})
	return id
}

func TestDeferredDecisionResumesChildOnce(t *testing.T) {
	ctx := t.Context()
	f := roundSetup(t, true)
	s := f.s
	id := finishWithQuestions(t, f)
	child, err := s.ConversationService.GetConversation(ctx, f.u, f.child.ID)
	if err != nil || child.Status != "waiting" || len(parentNotices(t, f)) != 0 {
		t.Fatal("premature child completion", child, err)
	}
	summary, err := s.ConversationService.ReadConversationSummary(ctx, f.u, f.parent.ID, 0)
	if err != nil || len(summary.PendingDecisions) != 1 || !summary.PendingDecisions[0].Deferred {
		t.Fatal(summary, err)
	}
	now := s.Now().Add(72 * time.Hour)
	s.Now = func() time.Time { return now }
	reply := func(v string) error {
		return s.RunService.ReplyRequest(ctx, f.u, f.child.ID, id, "choose", json.RawMessage(v))
	}
	if reply(`{"dev":"Go"}`) == nil {
		t.Fatal("partial answer accepted")
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- reply(`{"dev":"Go","tests":["A,B","Integration"]}`) }()
	}
	a, b := <-results, <-results
	if (a == nil) == (b == nil) {
		t.Fatal("one continuation expected", a, b)
	}
	if controls, err := s.RunService.PendingControls(ctx, f.d.ID); err != nil || len(controls) != 0 {
		t.Fatal("sent reply to ended run", controls, err)
	}
	msg, err := s.RunService.DispatchMessage(ctx, f.d)
	session := "child-" + f.executor.ID
	if err != nil || msg.ResumeSessionID != session || msg.AgentID != f.executor.ID || !strings.Contains(msg.Content, "Language?") || !strings.Contains(msg.Content, `["A,B","Integration"]`) {
		t.Fatal(msg, err)
	}
	replay, err := s.RunService.PendingMessages(ctx, f.d.ID)
	if err != nil || len(replay) != 1 || replay[0].MessageID != msg.MessageID || replay[0].ResumeSessionID != session {
		t.Fatal("lost replay identity", replay, err)
	}
	next := uuid.NewString()
	reportNative(t, s, f.d, msg, session, 3, acceptedEvent(next, "resume", msg.Content))
	reportNative(t, s, f.d, msg, session, 4, map[string]any{"type": "result", "run_id": next, "input_ids": []string{"resume"}, "status": "completed", "output": "done"})
	questions, err := s.RunService.RunQuestions(ctx, f.child.ID)
	if err != nil || len(questions) != 1 || questions[0].State != "replied" || questions[0].ResumeRunID == nil || *questions[0].ResumeRunID != next || questions[0].RunID != id || len(parentNotices(t, f)) != 1 {
		t.Fatal(questions, err)
	}
}

func TestCancelDeferredDecision(t *testing.T) {
	ctx := t.Context()
	f := roundSetup(t, true)
	id := finishWithQuestions(t, f)
	if _, err := f.s.RunService.CancelRun(ctx, f.u, f.child.ID, id); err != nil {
		t.Fatal(err)
	}
	q, err := f.s.RunService.RunQuestions(ctx, f.child.ID)
	if err != nil || len(q) != 1 || q[0].State != "cancelled" || q[0].ResumeMessageID != nil {
		t.Fatal(q, err)
	}
	if err = f.s.RunService.ReplyRequest(ctx, f.u, f.child.ID, id, "choose", json.RawMessage(`{"dev":"a","tests":["b"]}`)); !errors.Is(err, run.ErrQuestionClosed) {
		t.Fatal(err)
	}
}

func pendingCoordinatorChoice(t *testing.T) (roundFixture, string) {
	t.Helper()
	ctx := t.Context()
	f := roundSetup(t, true)
	s := f.s
	reportNative(t, s, f.d, f.parentInput, "parent-native", 2, map[string]any{"type": "result", "run_id": f.parentRun, "input_ids": []string{"plan-input"}, "status": "completed", "output": "Inventory delegated"})
	f.result(t, f.executor.ID, "completed", "Read-only inventory. Choose A or C.")
	review, err := s.RunService.DispatchMessage(ctx, f.d)
	send := "context conversation send " + f.child.ID + " MESSAGE"
	if err != nil || !strings.Contains(review.Context, send) || !strings.Contains(review.Content, "Keep the child open") {
		t.Fatal("missing intermediate-stage instructions", review, err)
	}
	id := uuid.NewString()
	reportNative(t, s, f.d, review, "parent-native", 3, acceptedEvent(id, "review", review.Content))
	q := map[string]any{"type": "request", "kind": "question", "state": "pending", "request_id": "scope", "run_id": id, "questions": []any{map[string]any{"id": "plan", "text": "Which plan?"}}}
	reportNative(t, s, f.d, review, "parent-native", 4, map[string]any{"type": "result", "run_id": id, "input_ids": []string{"review"}, "status": "completed", "output": "", "deferred_questions": []any{q}})
	child, err := s.ConversationService.GetConversation(ctx, f.u, f.child.ID)
	if err != nil || child.Status != sdk.ConversationIdle {
		t.Fatal(child, err)
	}
	return f, id
}

func answerCoordinatorChoice(t *testing.T, f roundFixture, id string) protocol.ConversationMessage {
	t.Helper()
	ctx := t.Context()
	s := f.s
	if err := s.RunService.ReplyRequest(ctx, f.u, f.parent.ID, id, "scope", json.RawMessage(`{"plan":"C"}`)); err != nil {
		t.Fatal(err)
	}
	answer, err := s.RunService.DispatchMessage(ctx, f.d)
	if err != nil || answer.ResumeSessionID != "parent-native" || !strings.Contains(answer.Content, `"C"`) {
		t.Fatal("lost child on decision resume", answer, err)
	}
	return answer
}

func TestCoordinatorDecisionIgnoresSupersededReport(t *testing.T) {
	f, id := pendingCoordinatorChoice(t)
	ctx := t.Context()
	s := f.s
	extra, err := s.ConversationService.SendMessage(ctx, f.u, f.child.ID, "Revised inventory", []string{f.executor.ID}, nil, nil, "")
	if err != nil || extra.Round == nil || extra.Round.Seq != 2 {
		t.Fatal(extra, err)
	}
	work, err := s.RunService.DispatchMessage(ctx, f.d)
	if err != nil || work.ConversationID != f.child.ID {
		t.Fatal(work, err)
	}
	run := uuid.NewString()
	reportNative(t, s, f.d, work, "child-"+f.executor.ID, 3, acceptedEvent(run, "update", work.Content))
	reportNative(t, s, f.d, work, "child-"+f.executor.ID, 4, map[string]any{"type": "result", "run_id": run, "input_ids": []string{"update"}, "status": "completed", "output": "C is no longer available"})
	answer := answerCoordinatorChoice(t, f, id)
	if strings.Contains(answer.Context, f.child.ID) {
		t.Fatal("suggested a stale child report", answer.Context)
	}
}

func TestCoordinatorDecisionContinuesReportedChild(t *testing.T) {
	f, id := pendingCoordinatorChoice(t)
	ctx := t.Context()
	s := f.s
	answer := answerCoordinatorChoice(t, f, id)
	if !strings.Contains(answer.Context, "context conversation send "+f.child.ID+" MESSAGE") {
		t.Fatal("missing continuation target", answer.Context)
	}
	next := uuid.NewString()
	reportNative(t, s, f.d, answer, "parent-native", 5, acceptedEvent(next, "choice", answer.Content))
	source, err := s.RunService.ExecutionSource(ctx, f.d.ID, f.parent.ID, f.coordinator.ID, "parent-native", next)
	if err != nil {
		t.Fatal(err)
	}
	source.User = f.u
	follow, err := s.ConversationService.SendAgentMessage(ctx, source, f.child.ID, "Apply C and verify", []string{f.executor.ID}, nil, nil, "")
	if err != nil || follow.Round == nil || follow.Round.Seq != 2 {
		t.Fatal(follow, err)
	}
	reportNative(t, s, f.d, answer, "parent-native", 6, map[string]any{"type": "result", "run_id": next, "input_ids": []string{"choice"}, "status": "completed", "output": "C delegated"})
	work, err := s.RunService.DispatchMessage(ctx, f.d)
	if err != nil || work.ConversationID != f.child.ID || work.AgentID != f.executor.ID {
		t.Fatal(work, err)
	}
	run := uuid.NewString()
	reportNative(t, s, f.d, work, "child-"+f.executor.ID, 3, acceptedEvent(run, "apply", work.Content))
	reportNative(t, s, f.d, work, "child-"+f.executor.ID, 4, map[string]any{"type": "result", "run_id": run, "input_ids": []string{"apply"}, "status": "completed", "output": "C verified"})
	final, err := s.RunService.DispatchMessage(ctx, f.d)
	if err != nil || !strings.Contains(final.Context, "context conversation resolve "+f.child.ID+" --round 2") {
		t.Fatal(final, err)
	}
	reviewID := uuid.NewString()
	reportNative(t, s, f.d, final, "parent-native", 7, acceptedEvent(reviewID, "verify", final.Content))
	source, err = s.RunService.ExecutionSource(ctx, f.d.ID, f.parent.ID, f.coordinator.ID, "parent-native", reviewID)
	if err != nil {
		t.Fatal(err)
	}
	source.User = f.u
	if _, err = s.ConversationService.ResolveChildConversation(ctx, source, f.child.ID, 1); err == nil {
		t.Fatal("accepted stale report")
	}
	done, err := s.ConversationService.ResolveChildConversation(ctx, source, f.child.ID, 2)
	if err != nil || done.Status != sdk.ConversationResolved {
		t.Fatal(done, err)
	}
	children, err := s.ConversationService.ListChildren(ctx, f.u, f.parent.ID, 10)
	if err != nil || len(children) != 1 {
		t.Fatal(children, err)
	}
}
