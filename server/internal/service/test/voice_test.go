package test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
)

func TestVoiceTaskBindingSurvivesMediaAndIsIdempotent(t *testing.T) {
	ctx := t.Context()
	s, u, d, a := runFixture(t)
	svc := s.ConversationService
	c, _, err := svc.CreateConversation(ctx, u, "", "", "hello", []string{a.ID}, nil, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.RunService.DispatchMessage(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	run := uuid.NewString()
	reportNative(t, s, d, p, "native", 1, acceptedEvent(run, "first", "hello"))
	reportNative(t, s, d, p, "native", 2, map[string]any{"type": "result", "run_id": run, "status": "completed", "input_ids": []string{"first"}, "output": "done"})
	source, err := s.RunService.GetRun(ctx, u, c.ID, run)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	if err = svc.RegisterVoiceCall(ctx, id, u, source, 1); err != nil {
		t.Fatal(err)
	}
	task := protocol.Voice{Type: "voice.task", SessionID: "native", RunID: uuid.NewString(), InputID: uuid.NewString(), Text: "check"}
	if _, err = svc.BindVoiceTask(ctx, id, "other", 1, task); err == nil {
		t.Fatal("foreign device")
	}
	if _, err = svc.BindVoiceTask(ctx, id, d.ID, 2, task); err == nil {
		t.Fatal("wrong credential generation")
	}
	if _, err = svc.BindVoiceTask(workspace.WithID(ctx, "other"), id, d.ID, 1, task); err == nil {
		t.Fatal("foreign workspace")
	}
	first, err := svc.BindVoiceTask(ctx, id, d.ID, 1, task)
	if err != nil || first.VoiceRunID != task.RunID || first.VoiceInputID != task.InputID {
		t.Fatal(first, err)
	}
	again, err := svc.BindVoiceTask(ctx, id, d.ID, 1, task)
	if err != nil || again.MessageID != first.MessageID {
		t.Fatal("duplicate task created a second message", again, err)
	}
	if err = s.RunService.AttachAccess(ctx, &first); err != nil {
		t.Fatal(err)
	}
	event := acceptedEvent(task.RunID, task.InputID, task.Text)
	event["voice_call_id"] = id
	reportNative(t, s, d, first, "native", 3, event)
	reportNative(t, s, d, first, "native", 4, map[string]any{"type": "result", "run_id": task.RunID, "status": "completed", "input_ids": []string{task.InputID}, "output": "Checked"})
	got, err := s.RunService.GetRun(ctx, u, c.ID, task.RunID)
	if err != nil || got.Output != "Checked" || got.Status != "completed" {
		t.Fatal(got, err)
	}
	task.Text = "conflict"
	if _, err = svc.BindVoiceTask(ctx, id, d.ID, 1, task); err == nil {
		t.Fatal("accepted conflicting replay")
	}
	task.InputID, task.RunID = uuid.NewString(), uuid.NewString()
	second, err := svc.BindVoiceTask(ctx, id, d.ID, 1, task)
	if err != nil || second.MessageID == first.MessageID {
		t.Fatal("second task", second, err)
	}
	if err = svc.FinishVoiceCall(ctx, id, d.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.BindVoiceTask(ctx, id, d.ID, 1, task); err == nil {
		t.Fatal("accepted an input after drain")
	}
}
