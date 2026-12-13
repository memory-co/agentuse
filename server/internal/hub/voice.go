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
	v := &VoiceCall{device: c, id: uuid.NewString(), events: make(chan protocol.Voice, 20)}
	if err := h.service.ConversationService.RegisterVoiceCall(ctx, v.id, actor, run, c.peer.Generation); err != nil {
		return nil, err
	}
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
	if m.Voice == nil {
		return
	}
	v := *m.Voice
	// Task binding belongs to the authenticated device, even after the
	// browser is gone or the device has reconnected.
	switch v.Type {
	case "voice.drained":
		if err := h.service.ConversationService.FinishVoiceCall(ctx, m.ID, c.d.ID, c.peer.Generation); err != nil {
			h.log.Printf("voice route cleanup: %v", err)
		}
		return
	case "voice.task":
		dispatch, err := h.service.ConversationService.BindVoiceTask(ctx, m.ID, c.d.ID, c.peer.Generation, v)
		if err != nil {
			h.log.Printf("voice task binding: %v", err)
			v = protocol.Voice{Type: "voice.error", Message: "Could not bind native task"}
		} else if h.service.RunService.AttachAccess(ctx, &dispatch) != nil || c.send(ctx, protocol.DeliveryFrame(dispatch)) != nil {
			c.cancel()
			return
		}
	}
	value, ok := c.voiceCalls.Load(m.ID)
	if !ok {
		return
	}
	call := value.(*VoiceCall)
	out := call.events
	// One producer per connection. Media and captions may be dropped.
	// Reserve the final slot exclusively for a terminal notification. If
	// control frames back up, fail closed instead of leaving a live mic.
	switch v.Type {
	case "voice.audio":
		if !v.ValidMedia() || len(out) >= cap(out)-5 {
			return
		}
	case "voice.transcript":
		if len(out) >= cap(out)-2 {
			return
		}
		v.Audio = nil
	case "voice.task", "voice.ready", "voice.connecting", "voice.interrupted":
		v.Audio = nil
		if len(out) >= cap(out)-1 {
			v = protocol.Voice{Type: "voice.error", Message: "Voice connection too slow"}
		}
	case "voice.error", "voice.closed":
		v.Audio = nil
	default:
		return
	}
	if v.Type == "voice.error" || v.Type == "voice.closed" {
		c.voiceCalls.Delete(m.ID)
	}
	out <- v
}
