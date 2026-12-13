package run

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/memory-co/agentuse/client/internal/service/harness"
	"github.com/memory-co/agentuse/internal/protocol"
)

type voiceInput struct {
	frames chan protocol.Voice
	cancel context.CancelFunc
}

func (d *endpointConnection) voiceFrame(ctx context.Context, workers *sync.WaitGroup, calls *sync.Map, m protocol.Message) {
	if m.Voice == nil {
		return
	}
	f := *m.Voice
	if f.Type == "voice.start" {
		callCtx, cancel := context.WithCancel(ctx)
		input := voiceInput{make(chan protocol.Voice, 15), cancel}
		if _, loaded := calls.LoadOrStore(m.ID, input); loaded {
			cancel()
			return
		}
		workers.Go(func() {
			defer calls.Delete(m.ID)
			defer cancel()
			closed := false
			finish := func(err error) {
				if closed || ctx.Err() != nil {
					return
				}
				closed = true
				result := protocol.Voice{Type: "voice.closed"}
				if err != nil && callCtx.Err() == nil {
					result.Type = "voice.error"
					result.Message = err.Error()
				}
				_ = d.send(ctx, protocol.VoiceFrame(m.ID, result))
			}
			finish(d.runVoice(ctx, callCtx, m.ID, f, input.frames, finish))
		})
		return
	}
	value, ok := calls.Load(m.ID)
	if !ok {
		return
	}
	in := value.(voiceInput)
	if f.Type == "voice.stop" {
		in.cancel()
		return
	}
	if f.Type != "voice.interrupt" && !f.ValidMedia() {
		return
	}
	if f.ValidMedia() && len(in.frames) >= 10 {
		return
	}
	select {
	case in.frames <- f:
	default:
		if f.Type == "voice.interrupt" {
			// Never leave the browser muted awaiting an acknowledgement
			// for a control we could not deliver.
			in.cancel()
		}
	}
}

func (d *endpointConnection) runVoice(connection, ctx context.Context, id string, start protocol.Voice, frames <-chan protocol.Voice, finish func(error)) (result error) {
	// Before the process starts there can be no accepted handoffs.
	// Afterwards only the ordered session journal may retire this route.
	started := false
	defer func() {
		if !started && connection.Err() == nil {
			_ = d.send(connection, protocol.VoiceFrame(id, protocol.Voice{Type: "voice.drained"}))
		}
	}()
	service := d.cfg.RunService
	if !service.upgradeGate.TryRLock() {
		return errors.New("Client restarting")
	}
	defer service.upgradeGate.RUnlock()
	sessions := service.Sessions
	meta, err := sessions.Session(ctx, d.cfg.EndpointID, start.ConversationID, start.SessionID)
	if err != nil {
		return errors.New("Session unavailable")
	}
	a, err := d.cfg.Harness.ResolveRevision(meta.Harness, meta.HarnessRevision, meta.HarnessPackageKey)
	if err != nil || !a.CanVoice() {
		return errors.New("Session adapter does not support voice")
	}
	meta, cwd, err := sessions.AcquireExistingSession(ctx, d.cfg.EndpointID, start.ConversationID, meta.ID, a.Revision, a.PackageKey)
	if err != nil {
		return ErrLocalBusy
	}
	route := protocol.StreamRef{ConversationID: meta.ConversationID, AgentID: meta.AgentID, AgentVersionID: meta.AgentVersionID}
	released := make(chan struct{})
	if _, busy := d.voiceSessions.LoadOrStore(route, released); busy {
		sessions.Release(meta, true)
		return ErrLocalBusy
	}
	defer func() {
		sessions.Release(meta, true)
		d.voiceSessions.Delete(route)
		close(released)
	}()
	select {
	case service.slots <- struct{}{}:
		defer func() { <-service.slots }()
	default:
		return ErrLocalBusy
	}
	a.Env = []string{"AGENTUSE_SERVER=" + d.cfg.Server, "AGENTUSE_TOKEN=", "AGENTUSE_CONFIG=" + d.cfg.ConfigPath, "AGENTUSE_CONVERSATION=" + meta.ConversationID, "AGENTUSE_AGENT=" + meta.AgentID, "AGENTUSE_ENDPOINT=" + meta.EndpointID, "AGENTUSE_RUN=", "AGENTUSE_MESSAGE_ID=", "AGENTUSE_ATTEMPT=", "AGENTUSE_PROMPT="}
	if exe, e := os.Executable(); e == nil {
		a.Env = append(a.Env, "PATH="+filepath.Dir(exe)+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	if err = service.prepareContext(meta, &a); err != nil {
		return errors.New("Cannot prepare voice context")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, a.Path, "voice", "stream", harness.EventsPath(cwd, meta.ID))
	cmd.Env = append(append(os.Environ(), a.Env...), "AGENTUSE_VOICE_CALL="+id)
	cmd.WaitDelay = 2 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	cmd.Cancel = stdin.Close
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return errors.New("Cannot start voice adapter")
	}
	started = true

	defer func() {
		cancel()
		cmd.Wait()
		finish(result)
		// Hangup ends media immediately. Keep ownership of the session until
		// native work finishes so the next text send cannot recycle it.
		for connection.Err() == nil {
			state, err := service.Harness.Status(connection, a, harness.EventsPath(cwd, meta.ID))
			if err != nil || state.State == "idle" || state.State == "failed" {
				return
			}
			select {
			case <-connection.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	}()
	go func() {
		defer stdin.Close()
		enc := json.NewEncoder(stdin)
		for {
			select {
			case <-ctx.Done():
				return
			case f := <-frames:
				if enc.Encode(f) != nil {
					cancel()
					return
				}
			}
		}
	}()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(nil, 2<<20)
	for scanner.Scan() {
		var event protocol.Voice
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			return errors.New("Invalid voice response")
		}
		switch event.Type {
		case "voice.audio":
			if !event.ValidMedia() {
				return errors.New("Invalid PCM frame")
			}
		case "voice.task":
			// The durable accepted event is the only producer of voice.task.
			continue
		case "voice.transcript":
			if d.voiceHistory {
				continue
			} // Only the journal may publish final speech.
		case "voice.ready", "voice.connecting", "voice.interrupted":
		case "voice.closed":
			return nil
		case "voice.error":
			return errors.New(event.Message)
		default:
			continue
		}
		event.CallID = ""
		if err = d.send(connection, protocol.VoiceFrame(id, event)); err != nil {
			return errors.New("Voice relay failed")
		}
	}
	return errors.New("Voice adapter disconnected")
}

func (d *endpointConnection) bindVoiceInput(ctx context.Context, sessionID string, e harness.Event) error {
	if d.voiceRetries == nil {
		d.voiceRetries = make(map[string]time.Time)
	}
	if time.Now().Before(d.voiceRetries[e.InputID]) {
		return nil
	}
	task := protocol.Voice{Type: "voice.task", SessionID: sessionID, RunID: e.RunID, InputID: e.InputID, Text: e.Text}
	if err := d.send(ctx, protocol.VoiceFrame(e.VoiceCallID, task)); err != nil {
		return err
	}
	d.voiceRetries[e.InputID] = time.Now().Add(3 * time.Second)
	return nil
}
