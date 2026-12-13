package hub

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

type VoiceCall struct {
	actor  sdk.User
	source sdk.Run
	tasks  map[string]bool
	device *deviceConn
	id     string
	events chan protocol.Voice
}

func (h *Hub) voiceDevice(ctx context.Context, owner string, run sdk.Run) *deviceConn {
	h.mu.Lock()
	c := h.conns[run.DeviceID]
	h.mu.Unlock()
	if c == nil || c.d.UserID != owner || c.d.WorkspaceID != workspace.ID(ctx) {
		return nil
	}
	adapters, _ := c.voiceHarnesses.Load().([]protocol.Harness)
	for _, a := range adapters {
		if a.Name == run.Harness && slices.Contains(a.Capabilities, protocol.VoiceCapability) {
			return c
		}
	}
	return nil
}

func (h *Hub) CanVoice(ctx context.Context, owner string, run sdk.Run) bool {
	return h.voiceDevice(ctx, owner, run) != nil
}

func (h *Hub) StartVoice(ctx context.Context, actor sdk.User, run sdk.Run) (*VoiceCall, error) {
	c := h.voiceDevice(ctx, actor.ID, run)
	if c == nil {
		return nil, errors.New("voice unavailable")
	}
	v := &VoiceCall{actor: actor, source: run, tasks: make(map[string]bool), device: c, id: uuid.NewString(), events: make(chan protocol.Voice, 20)}
	c.voiceCalls.Store(v.id, v)
	if err := v.Send(ctx, protocol.Voice{Type: "voice.start", ConversationID: run.ConversationID, SessionID: run.SessionID}); err != nil {
		c.voiceCalls.Delete(v.id)
		return nil, err
	}
	return v, nil
}
func (v *VoiceCall) Events() <-chan protocol.Voice { return v.events }
func (v *VoiceCall) Disconnected() <-chan struct{} { return v.device.disconnected }
func (v *VoiceCall) Send(ctx context.Context, frame protocol.Voice) error {
	return v.device.send(ctx, protocol.VoiceFrame(v.id, frame))
}
func (v *VoiceCall) Close() {
	v.device.voiceCalls.Delete(v.id)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = v.Send(ctx, protocol.Voice{Type: "voice.stop"})
}

func (h *Hub) deliverVoice(ctx context.Context, c *deviceConn, m protocol.Message) {
	value, ok := c.voiceCalls.Load(m.ID)
	if !ok {
		return
	}
	call := value.(*VoiceCall)
	out := call.events
	v := *m.Voice
	switch v.Type {
	case "voice.audio":
		if !v.ValidMedia() || len(out) >= cap(out)-5 {
			return
		}
	case "voice.task":
		if call.tasks[v.InputID] || uuid.Validate(v.RunID) != nil || uuid.Validate(v.InputID) != nil || len(v.Text) > 256<<10 {
			return
		}
		call.tasks[v.InputID] = true
		dispatch, err := h.service.ConversationService.BindVoiceTask(ctx, call.actor, call.source, v)
		if err != nil {
			v = protocol.Voice{Type: "voice.error", Message: "Could not bind native task"}
		} else {
			if h.service.RunService.AttachAccess(ctx, &dispatch) != nil || c.send(ctx, protocol.DeliveryFrame(dispatch)) != nil {
				c.cancel()
				return
			}
		}
	case "voice.ready", "voice.connecting", "voice.error", "voice.closed", "voice.transcript", "voice.interrupted":
		v.Audio = nil
	default:
		return
	}
	// A slow browser must never stall the shared device connection.
	select {
	case out <- v:
	default:
	}
}
