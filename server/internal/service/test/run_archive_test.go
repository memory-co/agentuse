package test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/file"
)

type archiveStore struct {
	file.Local
	failRange     bool
	reads, ranges int
	bytes         int64
}

func (b *archiveStore) Get(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	b.reads++
	return b.Local.Get(ctx, key)
}
func (b *archiveStore) GetRange(ctx context.Context, key string, offset, length int64) (io.ReadCloser, int64, error) {
	if b.failRange {
		return nil, 0, file.ErrRange
	}
	b.ranges++
	b.bytes += length
	return b.Local.GetRange(ctx, key, offset, length)
}

func TestRunArchiveCutoverAndReplay(t *testing.T) {
	s, u, d, a := runFixture(t)
	ctx := t.Context()
	store := &archiveStore{Local: file.Local{Root: t.TempDir()}}
	files := file.New(store)
	if err := s.ConfigureFiles(files); err != nil {
		t.Fatal(err)
	}
	svc := s.RunService
	conv, _, err := s.ConversationService.CreateConversation(ctx, u, "", "archive", "first", []string{a.ID}, nil, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := svc.DispatchMessage(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	report := func(seq int64, event map[string]any) protocol.ClientEvent {
		event["run_id"] = id
		return reportNative(t, s, d, p, "archive-session", seq, event)
	}
	accepted := report(1, acceptedEvent(id, "one", p.Content))
	// Interleaved session diagnostics stay outside this run.
	reportNative(t, s, d, p, "archive-session", 2, map[string]any{"type": "log", "message": "session"})
	noise := make([]byte, 512<<10)
	if _, err = rand.Read(noise); err != nil {
		t.Fatal(err)
	}
	large := report(3, map[string]any{"type": "log", "message": strings.Repeat("測", 5000) + base64.StdEncoding.EncodeToString(noise)})
	for seq := int64(4); seq <= 134; seq++ {
		report(seq, map[string]any{"type": "log", "topic": "text.delta", "data": map[string]any{"data_text": "测"}})
	}
	report(135, map[string]any{"type": "thinking.process", "data": map[string]any{"text": "checking"}})
	report(136, map[string]any{"type": "pretty.trace", "data": map[string]any{"action": "Read"}})
	report(137, map[string]any{"type": "message", "message_id": "answer", "text": "ok"})
	count := func(want int64) {
		t.Helper()
		var n int64
		if err := s.DB.Model(&models.RunEvent{}).Where("run_id=?", id).Count(&n).Error; err != nil || n != want {
			t.Fatal("live events", n, want, err)
		}
	}
	if err = svc.ArchivePending(ctx); err != nil {
		t.Fatal(err)
	}
	count(136)
	result := report(138, map[string]any{"type": "result", "status": "completed", "input_ids": []string{"one"}, "output": "ok"})
	before, err := s.ConversationService.ReadConversation(ctx, u, conv.ID)
	if err != nil || len(before.Events) != 138 {
		t.Fatal(len(before.Events), err)
	}
	page := func(after int64, process bool) sdk.RunEventPage {
		t.Helper()
		v, err := svc.PageEvents(ctx, u, conv.ID, id, after, 6, process)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	first, mid, process := page(0, false), page(before.Events[125].ID, false), page(0, true)
	if mid.NextCursor == nil || len(process.Events) != 3 || first.Events[1].PayloadPreview == "" {
		t.Fatal("missing event page fixture")
	}
	store.failRange = true
	if err = svc.ArchivePending(ctx); !errors.Is(err, file.ErrRange) {
		t.Fatal("failed range check must abort", err)
	}
	count(137)
	if !reflect.DeepEqual(first, page(0, false)) {
		t.Fatal("failed archive changed page")
	}
	store.failRange = false
	if err = svc.ArchivePending(ctx); err != nil {
		t.Fatal(err)
	}
	count(0)
	if err = svc.ArchivePending(ctx); err != nil {
		t.Fatal(err)
	}
	var uses int64
	scope := file.Scope{WorkspaceID: conv.WorkspaceID, Kind: "run_events", ID: id}
	if err = scope.Uses(ctx, s.DB).Count(&uses).Error; err != nil || uses != 1 {
		t.Fatal("unexpected archive references", uses, err)
	}
	store.bytes, store.reads, store.ranges = 0, 0, 0
	if !reflect.DeepEqual(first, page(0, false)) || !reflect.DeepEqual(mid, page(before.Events[125].ID, false)) || !reflect.DeepEqual(process, page(0, true)) {
		t.Fatal("archive page, cursor, or process mismatch")
	}
	if store.reads != 0 || store.ranges == 0 || store.bytes >= int64(len(noise)) {
		t.Fatal("unbounded preview", store.reads, store.ranges, store.bytes)
	}
	if raw, err := svc.EventPayload(ctx, u, conv.ID, id, before.Events[2].ID); err != nil || raw != string(large.Event) {
		t.Fatal("full payload mismatch", err)
	}
	if _, err = svc.EventPayload(ctx, u, conv.ID, id, before.Events[1].ID); !errors.Is(err, database.ErrNotFound) {
		t.Fatal("session event visible in run", err)
	}
	if _, err = svc.PageEvents(workspace.WithID(ctx, "other"), u, conv.ID, id, 0, 2, false); err == nil {
		t.Fatal("archive visible outside workspace")
	}
	for _, event := range []protocol.ClientEvent{accepted, large, result} {
		if err = s.ConversationService.ReportClientEvent(ctx, d.ID, event); err != nil {
			t.Fatal("replay", err)
		}
	}
	result.Event = []byte(strings.Replace(string(result.Event), "ok", "tampered", 1))
	if err = s.ConversationService.ReportClientEvent(ctx, d.ID, result); err == nil {
		t.Fatal("conflicting replay accepted")
	}
	report(139, map[string]any{"type": "log", "message": "late"})
	count(0)
	after, err := s.ConversationService.ReadConversation(ctx, u, conv.ID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("conversation changed", err)
	}
	round, err := s.ConversationService.ReadRound(ctx, u, conv.ID, 1)
	if err != nil || len(round.Events) != 137 {
		t.Fatal("round archive", len(round.Events), err)
	}
	full, err := s.ConversationService.ReadRun(ctx, u, conv.ID, id, false)
	if err != nil || len(full.Events) != 137 || string(full.Events[1].Payload) != string(large.Event) {
		t.Fatal("full run", len(full.Events), err)
	}
	if err = s.ConversationService.DeleteConversation(ctx, u, conv.ID); err != nil {
		t.Fatal(err)
	}
	if err = scope.Uses(ctx, s.DB).Count(&uses).Error; err != nil || uses != 0 {
		t.Fatal("archive reference leak", uses, err)
	}
	if err = files.CollectGarbage(ctx, s.DB); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveWorkerRecoversTerminalRuns(t *testing.T) {
	s, u, d, a := runFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	files, err := file.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigureFiles(files); err != nil {
		t.Fatal(err)
	}
	s.Now = time.Now
	done := make(chan struct{})
	started := false
	defer func() {
		cancel()
		if started {
			<-done
		}
	}()
	for _, status := range []string{"failed", "cancelled"} {
		conv, _, err := s.ConversationService.CreateConversation(ctx, u, "", status, status, []string{a.ID}, nil, "", 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		p, err := s.RunService.DispatchMessage(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		id := uuid.NewString()
		reportNative(t, s, d, p, status, 1, acceptedEvent(id, "one", p.Content))
		reportNative(t, s, d, p, status, 2, map[string]any{"type": "result", "run_id": id, "status": status, "input_ids": []string{"one"}, "output": "stopped"})
		if !started {
			started = true
			// Simulate a restart with no in-memory wakeup.
			select {
			case <-s.RunService.ArchiveWake:
			default:
			}
			go func() { defer close(done); s.RunService.ArchiveWorker(ctx, log.Default()) }()
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			var r models.Run
			if err = s.DB.Take(&r, "id=?", id).Error; err != nil {
				t.Fatal(err)
			}
			if r.EventArchiveID != nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("worker did not archive", status)
			}
			time.Sleep(20 * time.Millisecond)
		}
		detail, err := s.ConversationService.ReadRun(ctx, u, conv.ID, id, false)
		if err != nil || len(detail.Events) != 2 || !json.Valid(detail.Events[1].Payload) {
			t.Fatal("archive missing", err)
		}
	}
}
