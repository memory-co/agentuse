package run

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/memory-co/agentuse/client/internal/fileutil"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
)

func TestRemoteOutboxWaitsForCommitAckAndReplaysSource(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	files, err := openFileServices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	metadata, _, err := files.Sessions.Acquire(ctx, "https---example.com", "conversation", "agent", "custom", "v1", "agent-version", "")
	if err != nil {
		t.Fatal(err)
	}
	connection, err := newConnection(Config{Server: "http://example.com", Credentials: &securews.Credentials{}, EndpointID: metadata.EndpointID, RunService: files}, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := connection.sessionDir(metadata)
	line := []byte(`{"type":"accepted","run_id":"550e8400-e29b-41d4-a716-446655440000","input_id":"input","text":"hello"}` + "\n")
	if err = os.WriteFile(filepath.Join(dir, "events.jsonl"), append(line, []byte(`{"type":`)...), 0600); err != nil {
		t.Fatal(err)
	}
	if err = fileutil.WriteJSON(filepath.Join(dir, ".server", "stream.json"), streamReceipt{}); err != nil {
		t.Fatal(err)
	}
	receipt := messageReceipt{Message: protocol.ConversationMessage{MessageID: "m7", AgentID: "agent", ConversationID: metadata.ConversationID}, State: "accepted", SessionID: metadata.ID, RunID: "550e8400-e29b-41d4-a716-446655440000", InputID: "input"}
	if err = fileutil.WriteJSON(connection.receiptPath(metadata, "m:m7:agent"), receipt); err != nil {
		t.Fatal(err)
	}
	received := connectOutbox(t, ctx, connection)
	if err = connection.flushEvents(ctx); err != nil {
		t.Fatal(err)
	}
	first := <-received
	if first.ClientEvent == nil || first.ClientEvent.MessageID != "m7" || first.ClientEvent.Seq != int64(len(line)) {
		t.Fatalf("bad envelope %+v", first)
	}
	if string(first.ClientEvent.Event) != strings.TrimSpace(string(line)) {
		t.Fatal("source event translated")
	}
	if err = connection.ackEvent(metadata.ID, int64(len(line))+1); err == nil {
		t.Fatal("foreign ACK accepted")
	}
	// Lost ACK/reconnection: only the in-memory send window is discarded.
	connection.streamPending = map[string]int64{}
	if err = connection.flushEvents(ctx); err != nil {
		t.Fatal(err)
	}
	second := <-received
	if string(second.ClientEvent.Event) != string(first.ClientEvent.Event) || second.ClientEvent.Seq != first.ClientEvent.Seq {
		t.Fatal("replay changed identity")
	}
	if err = connection.ackEvent(metadata.ID, first.ClientEvent.Seq); err != nil {
		t.Fatal(err)
	}
	if err = connection.flushEvents(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-received:
		t.Fatal("partial tail or ACKed event sent")
	default:
	}
	var cursor streamReceipt
	data, _ := os.ReadFile(filepath.Join(dir, ".server", "stream.json"))
	if json.Unmarshal(data, &cursor) != nil || cursor.Offset != int64(len(line)) {
		t.Fatal("ACK not durable")
	}
}

func TestRecoverRemoteReceiptUsesOnlyCompleteAcceptedRecords(t *testing.T) {
	for _, tc := range []struct {
		name, source, state string
		ambiguous           bool
	}{
		{"accepted", `{"type":"accepted","run_id":"550e8400-e29b-41d4-a716-446655440000","input_id":"one","text":"hello"}` + "\n" + `{"type":`, "accepted", false},
		{"unaccepted", `{"type":`, "unknown", false},
		{"voice", `{"type":"accepted","voice_call_id":"550e8400-e29b-41d4-a716-446655440001","run_id":"550e8400-e29b-41d4-a716-446655440000","input_id":"one","text":"hello"}` + "\n", "unknown", false},
		{"ambiguous", strings.Repeat(`{"type":"accepted","run_id":"550e8400-e29b-41d4-a716-446655440000","input_id":"one","text":"hello"}`+"\n", 2), "unknown", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, _ := openFileServices(t.TempDir())
			metadata, _, err := files.Sessions.Acquire(context.Background(), "https---example.com", "conversation", "agent", "custom", "v", "agent-version", "")
			if err != nil {
				t.Fatal(err)
			}
			d, _ := newConnection(Config{Server: "http://example.com", Credentials: &securews.Credentials{}, EndpointID: metadata.EndpointID, RunService: files}, nil)
			dir := d.sessionDir(metadata)
			path := d.receiptPath(metadata, "m:m1:agent")
			if err = fileutil.WriteJSON(path, messageReceipt{Message: protocol.ConversationMessage{MessageID: "m1", AgentID: "agent", ConversationID: metadata.ConversationID, Content: "hello"}, SessionID: metadata.ID, State: "submitting"}); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(tc.source), 0600); err != nil {
				t.Fatal(err)
			}
			err = files.recoverRemoteReceipts(context.Background())
			if tc.ambiguous {
				if err == nil {
					t.Fatal("ambiguous input guessed")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			data, _ := os.ReadFile(path)
			var receipt messageReceipt
			if json.Unmarshal(data, &receipt) != nil || receipt.State != tc.state {
				t.Fatalf("bad recovery %s", data)
			}
			if receipt.State == "unknown" {
				pinned, e := files.pendingConversation(context.Background(), metadata.EndpointID, metadata.ConversationID)
				if e != nil || !pinned {
					t.Fatal("uncertain input can be reclaimed", e)
				}
			}

			after, _ := os.ReadFile(filepath.Join(dir, "events.jsonl"))
			if string(after) != tc.source {
				t.Fatal("recovery rewrote execution facts")
			}
		})
	}
}

func TestMessageReceiptSurvivesConversationReclamation(t *testing.T) {
	files, err := openFileServices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d, err := newConnection(Config{Server: "http://example.com", Credentials: &securews.Credentials{}, EndpointID: "remote", RunService: files}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := protocol.ConversationMessage{ConversationID: "conversation", MessageID: "message", AgentID: "agent", AgentVersionID: "version", Content: "hello"}
	r := messageReceipt{Message: p, State: "accepted", SessionID: "session", RunID: "run", InputID: "input"}
	if err = d.saveReceipt(r); err != nil {
		t.Fatal(err)
	}
	if err = d.saveTombstone(r); err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(filepath.Join(files.Sessions.Root, "remote", "conversation")); err != nil {
		t.Fatal(err)
	}
	recovered, found, err := d.findReceipt(context.Background(), p)
	if err != nil || !found || recovered.State != "unknown" || recovered.RunID != "run" {
		t.Fatal("collected history permitted native replay", recovered, found, err)
	}
	p.Content = "different"
	if _, _, err = d.findReceipt(context.Background(), p); err == nil {
		t.Fatal("retained identity accepted conflicting content")
	}
	conversations, err := files.Sessions.Conversations(context.Background(), "remote")
	if err != nil || len(conversations) != 0 {
		t.Fatal("transport metadata exposed as conversation", conversations, err)
	}
}
func TestLateAcceptedResolvesUncertainMessageWithoutReplay(t *testing.T) {
	files, err := openFileServices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	metadata, _, err := files.Sessions.Acquire(context.Background(), "remote", "conversation", "agent", "custom", "revision", "version", "")
	if err != nil {
		t.Fatal(err)
	}
	d, err := newConnection(Config{Server: "http://example.com", Credentials: &securews.Credentials{}, EndpointID: "remote", RunService: files}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := protocol.ConversationMessage{ConversationID: "conversation", MessageID: "message", AgentID: "agent", AgentVersionID: "version", Content: "hello"}
	r := messageReceipt{Message: p, State: "unknown", SessionID: metadata.ID}
	if err = d.saveReceipt(r); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"type":"accepted","run_id":"550e8400-e29b-41d4-a716-446655440000","input_id":"input","text":"hello"}` + "\n")
	if err = os.WriteFile(filepath.Join(d.sessionDir(metadata), "events.jsonl"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	id, err := d.lateAcceptance(context.Background(), p.ConversationID, metadata.ID, "550e8400-e29b-41d4-a716-446655440000", "input", int64(len(raw)), []messageReceipt{r})
	if err != nil || id != p.MessageID {
		t.Fatal(id, err)
	}
	recovered, found, err := d.findReceipt(context.Background(), p)
	if err != nil || !found || recovered.State != "accepted" || recovered.InputID != "input" {
		t.Fatal(recovered, found, err)
	}
}

func connectOutbox(t *testing.T, ctx context.Context, connection *endpointConnection) <-chan protocol.Message {
	t.Helper()
	id, _ := securews.NewIdentity(time.Now())
	received := make(chan protocol.Message, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, e := websocket.Accept(w, r, nil)
		if e != nil {
			return
		}
		defer c.CloseNow()
		channel, _, e := securews.Accept(ctx, c, id, true)
		if e != nil {
			return
		}
		for {
			var m protocol.Message
			if channel.Read(ctx, &m) != nil {
				return
			}
			received <- m
		}
	}))
	t.Cleanup(server.Close)
	channel, _, err := securews.Connect(ctx, server.URL, &securews.Credentials{ServerFingerprint: securews.ServerID(id.CA)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { channel.Close() })
	connection.conn = channel.WS
	connection.channel = channel

	return received
}

func TestVoiceOutboxReplaysWithoutMediaAndWaitsForReceipt(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	files, err := openFileServices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, _, err := files.Sessions.Acquire(ctx, "https---example.com", "conversation", "agent", "codex", "v1", "agent-version", "")
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Server: "http://example.com", Credentials: &securews.Credentials{}, EndpointID: m.EndpointID, RunService: files}
	d, err := newConnection(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := d.sessionDir(m)
	call, run, input := uuid.NewString(), uuid.NewString(), uuid.NewString()
	line, _ := json.Marshal(map[string]string{"type": "accepted", "run_id": run, "input_id": input, "text": "hello", "voice_call_id": call})
	line = append(line, '\n')
	drained := []byte(`{"type":"log","topic":"voice.drained","data":{"call_id":"` + call + `"}}` + "\n")
	transcript := []byte(`{"type":"log","topic":"voice.transcript","data":{"call_id":"` + call + `","role":"user","text":"hello"}}` + "\n")
	line = append(transcript, line...)
	if err = os.WriteFile(filepath.Join(dir, "events.jsonl"), append(line, drained...), 0600); err != nil {
		t.Fatal(err)
	}
	if err = fileutil.WriteJSON(filepath.Join(dir, ".server", "stream.json"), streamReceipt{}); err != nil {
		t.Fatal(err)
	}
	var received <-chan protocol.Message
	flush := func() protocol.Message {
		t.Helper()
		if err := d.flushEvents(ctx); err != nil {
			t.Fatal(err)
		}
		select {
		case frame := <-received:
			return frame
		case <-ctx.Done():
			t.Fatal(ctx.Err())
			return protocol.Message{}
		}
	}
	for attempt := range 3 {
		// Start a completely new connection without a media process. The first
		// delivery response was lost before any local message receipt existed.
		d, err = newConnection(cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		d.voiceHistory = true
		received = connectOutbox(t, ctx, d)
		f := flush()
		if attempt < 2 {
			if f.ID != call || f.Voice == nil || f.Voice.Type != "voice.transcript" || f.Voice.Seq != int64(len(transcript)) || f.Voice.Role != "user" || f.Voice.Text != "hello" || f.Voice.SessionID != m.ID {
				t.Fatalf("lost final transcript %+v", f)
			}
			if attempt == 0 { // Disconnect before ACK.
				continue
			}
			if err = d.ackEventID(protocol.EventID(m.ID, f.Voice.Seq)); err != nil {
				t.Fatal(err)
			}
			f = flush()
		}
		if f.ID != call || f.Voice == nil || f.Voice.Type != "voice.task" || f.Voice.InputID != input || f.Voice.RunID != run || f.Voice.SessionID != m.ID {
			t.Fatalf("missing handoff %+v", f)
		}
	}
	d.receiveMessage(ctx, protocol.ConversationMessage{AgentID: m.AgentID, AgentVersionID: m.AgentVersionID, Harness: m.Harness, ConversationID: m.ConversationID, MessageID: "m7", Content: "hello", VoiceInputID: input, VoiceRunID: run, ResumeSessionID: m.ID})
	f := flush()
	if f.ClientEvent == nil || f.ClientEvent.MessageID != "m7" || f.ClientEvent.Seq != int64(len(line)) {
		t.Fatalf("missing accepted %+v", f)
	}
	if err = d.ackEvent(m.ID, f.ClientEvent.Seq); err != nil {
		t.Fatal(err)
	}
	if f = flush(); f.ID != call || f.Voice == nil || f.Voice.Type != "voice.drained" {
		t.Fatalf("missing drain %+v", f)
	}
	if f.Voice.Seq != int64(len(line)+len(drained)) {
		t.Fatal("drain was not ordered")
	}
	if err = d.ackEventID(protocol.EventID(m.ID, f.Voice.Seq)); err != nil {
		t.Fatal(err)
	}
}
