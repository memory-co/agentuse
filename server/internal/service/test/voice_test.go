package test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database"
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
	var keyHash string
	if err := s.DB.Table("v2_nodes").Select("client_public_key_hash").Where("client_id=?", d.ID).Row().Scan(&keyHash); err != nil {
		t.Fatal(err)
	}
	if err = svc.RegisterVoiceCall(ctx, id, u, source, keyHash); err != nil {
		t.Fatal(err)
	}
	speech := protocol.Voice{Type: "voice.transcript", SessionID: "native", Role: "user", Seq: 100, Text: "check"}
	if err = svc.RecordVoiceTranscript(ctx, id, "other", keyHash, speech); err == nil {
		t.Fatal("foreign device")
	}
	if err = svc.RecordVoiceTranscript(ctx, id, d.ID, "other-key", speech); err == nil {
		t.Fatal("wrong key")
	}
	if err = svc.RecordVoiceTranscript(workspace.WithID(ctx, "other"), id, d.ID, keyHash, speech); err == nil {
		t.Fatal("foreign workspace")
	}
	wrong := speech
	wrong.SessionID = "other"
	if err = svc.RecordVoiceTranscript(ctx, id, d.ID, keyHash, wrong); err == nil {
		t.Fatal("foreign session")
	}
	for range 2 {
		if err = svc.RecordVoiceTranscript(ctx, id, d.ID, keyHash, speech); err != nil {
			t.Fatal(err)
		}
	}
	wrong = speech
	wrong.Text = "modified"
	if err = svc.RecordVoiceTranscript(ctx, id, d.ID, keyHash, wrong); err == nil {
		t.Fatal("conflicting replay")
	}
	speech.Seq = 150
	if err = svc.RecordVoiceTranscript(ctx, id, d.ID, keyHash, speech); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RunService.DispatchMessage(ctx, d); !errors.Is(err, database.ErrNotFound) {
		t.Fatal("transcription dispatched", err)
	}
	if state, e := svc.GetConversation(ctx, u, c.ID); e != nil || state.Status != "idle" {
		t.Fatal(state, e)
	}
	task := protocol.Voice{Type: "voice.task", SessionID: "native", RunID: uuid.NewString(), InputID: uuid.NewString(), Text: "check"}
	if _, err = svc.BindVoiceTask(ctx, id, "other", keyHash, task); err == nil {
		t.Fatal("foreign device")
	}
	if _, err = svc.BindVoiceTask(ctx, id, d.ID, "other-key", task); err == nil {
		t.Fatal("wrong key")
	}
	if _, err = svc.BindVoiceTask(workspace.WithID(ctx, "other"), id, d.ID, keyHash, task); err == nil {
		t.Fatal("foreign workspace")
	}
	first, err := svc.BindVoiceTask(ctx, id, d.ID, keyHash, task)
	if err != nil || first.VoiceRunID != task.RunID || first.VoiceInputID != task.InputID {
		t.Fatal(first, err)
	}
	again, err := svc.BindVoiceTask(ctx, id, d.ID, keyHash, task)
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
	speech.Seq, speech.Role, speech.Text = 350, "assistant", "All done"
	if err = svc.RecordVoiceTranscript(ctx, id, d.ID, keyHash, speech); err != nil {
		t.Fatal(err)
	}
	task.Text = "conflict"
	if _, err = svc.BindVoiceTask(ctx, id, d.ID, keyHash, task); err == nil {
		t.Fatal("accepted conflicting replay")
	}
	task.InputID, task.RunID = uuid.NewString(), uuid.NewString()
	second, err := svc.BindVoiceTask(ctx, id, d.ID, keyHash, task)
	if err != nil || second.MessageID == first.MessageID {
		t.Fatal("second task", second, err)
	}
	if err = svc.FinishVoiceCall(ctx, id, d.ID, keyHash); err != nil {
		t.Fatal(err)
	}
	if err = svc.RecordVoiceTranscript(ctx, id, d.ID, keyHash, speech); err == nil {
		t.Fatal("accepted speech after drain")
	}
	history, err := svc.Messages(ctx, c.ID)
	if err != nil || len(history) != 8 {
		t.Fatal(history, err)
	}
	if history[0].Source != "text" || history[1].Source != "text" {
		t.Fatal("lost text messages")
	}
	for _, msg := range history[2:4] {
		if msg.Source != "voice" || msg.AuthorUserID != u.ID || msg.AuthorRole != "user" || msg.Content != "check" || len(msg.ToAgentIDs) != 0 || msg.VoiceCallID != id {
			t.Fatal(msg)
		}
	}
	if history[2].VoiceItemID != "100" || history[3].VoiceItemID != "150" {
		t.Fatal("merged independent utterances")
	}
	if history[4].Source != "voice_task" || history[4].ID != first.MessageID || history[4].VoiceCallID != id || history[4].VoiceItemID != first.VoiceInputID || history[5].Content != "Checked" {
		t.Fatal(history[4:6])
	}
	if msg := history[6]; msg.Source != "voice" || msg.AuthorRole != "agent" || msg.AuthorAgentID != a.ID || msg.AuthorAgentVersionID != source.AgentVersionID || msg.AuthorUserID != "" || msg.Content != "All done" || msg.VoiceCallID != id {
		t.Fatal(msg)
	}
	if _, err = svc.BindVoiceTask(ctx, id, d.ID, keyHash, task); err == nil {
		t.Fatal("accepted an input after drain")
	}
	id = uuid.NewString()
	if err := svc.RegisterVoiceCall(ctx, id, u, source, keyHash); err != nil {
		t.Fatal(err)
	}
	reset, err := s.ClientService.ResetDeviceSetup(ctx, u, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = enrollDevice(t, s, reset.SetupToken, "new", d.SN); err != nil {
		t.Fatal(err)
	}
	var newKey string
	if err := s.DB.Table("v2_nodes").Select("client_public_key_hash").Where("client_id=?", d.ID).Row().Scan(&newKey); err != nil {
		t.Fatal(err)
	}
	for _, hash := range []string{keyHash, newKey} {
		if err := svc.RecordVoiceTranscript(ctx, id, d.ID, hash, speech); err == nil {
			t.Fatal("old call accepted speech after reset")
		}
		if _, err := svc.BindVoiceTask(ctx, id, d.ID, hash, task); err == nil {
			t.Fatal("old call accepted a task after reset")
		}
	}
}
