package hub

import (
	"testing"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func TestVoiceRouteScopedToOwnerWorkspaceAndConnection(t *testing.T) {
	c := &deviceConn{d: sdk.Device{UserID: "owner", WorkspaceID: "space"}}
	h := Hub{conns: map[string]*deviceConn{"device": c}}
	run := sdk.Run{DeviceID: "device", Harness: "codex"}
	ctx := workspace.WithID(t.Context(), "space")
	if h.CanVoice(ctx, "owner", run) {
		t.Fatal("old adapter")
	}
	c.voiceHarnesses.Store([]protocol.Harness{{Name: "codex", Capabilities: []string{protocol.VoiceCapability}}})
	if !h.CanVoice(ctx, "owner", run) || h.CanVoice(ctx, "other", run) || h.CanVoice(workspace.WithID(ctx, "other"), "owner", run) {
		t.Fatal("wrong authorization")
	}
	call := &VoiceCall{events: make(chan protocol.Voice, 20)}
	c.voiceCalls.Store("call", call)
	media := protocol.VoiceFrame("call", protocol.Voice{Type: "voice.audio", Audio: make([]byte, protocol.VoiceBytes)})
	h.deliverVoice(ctx, &deviceConn{}, media)
	h.deliverVoice(ctx, c, protocol.VoiceFrame("other", *media.Voice))
	h.deliverVoice(ctx, c, protocol.VoiceFrame("call", protocol.Voice{Type: "voice.audio", Audio: []byte{1}}))
	if len(call.events) != 0 {
		t.Fatal("misrouted or malformed frame")
	}
	for range 100 {
		h.deliverVoice(ctx, c, media)
	}
	h.deliverVoice(ctx, c, protocol.VoiceFrame("call", protocol.Voice{Type: "voice.closed"}))
	if len(call.events) != 16 {
		t.Fatal("media should leave space for control messages")
	}
	for range 15 {
		<-call.events
	}
	if (<-call.events).Type != "voice.closed" {
		t.Fatal("lost hangup")
	}
}

func TestVoiceSlowBrowserAlwaysReceivesTerminal(t *testing.T) {
	for _, terminal := range []string{"voice.error", "voice.closed"} {
		t.Run(terminal, func(t *testing.T) {
			c, h := &deviceConn{}, &Hub{}
			call := &VoiceCall{events: make(chan protocol.Voice, 20)}
			c.voiceCalls.Store("a", call)
			send := func(f protocol.Voice) { h.deliverVoice(t.Context(), c, protocol.VoiceFrame("a", f)) }
			for range 15 {
				send(protocol.Voice{Type: "voice.audio", Audio: make([]byte, protocol.VoiceBytes)})
			}
			for range 5 {
				send(protocol.Voice{Type: "voice.transcript", Text: "test"})
			}
			send(protocol.Voice{Type: "voice.interrupted"})
			send(protocol.Voice{Type: terminal})
			send(protocol.Voice{Type: "voice.closed"})
			var last string
			interrupted := false
			for len(call.events) > 0 {
				last = (<-call.events).Type
				interrupted = interrupted || last == "voice.interrupted"
			}
			if !interrupted || last != terminal {
				t.Fatal("lost control event", last)
			}
		})
	}
}
