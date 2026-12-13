package controller

import (
	"context"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/memory-co/agentuse/internal/protocol"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/hub"
)

// Never accept a device or a native session selected by the browser. Route
// through an existing completed run owned by the authenticated user.
func (s *Server) voiceRoute(ctx context.Context, actor sdk.User, f protocol.Voice) (*hub.Hub, sdk.Run) {
	h, ok := s.cfg.ClientHandler.(*hub.Hub)
	if !ok || f.RunID == "" || f.ConversationID == "" {
		return nil, sdk.Run{}
	}
	conv, err := s.service.ConversationService.GetConversation(ctx, actor, f.ConversationID)
	if err != nil || conv.UserID != actor.ID || conv.Status != "idle" || conv.IssueStatus == "closed" {
		return nil, sdk.Run{}
	}
	run, err := s.service.RunService.GetRun(ctx, actor, conv.ID, f.RunID)
	if err != nil || run.Status != "completed" || run.SessionID == "" || !h.CanVoice(ctx, actor.ID, run) {
		return nil, sdk.Run{}
	}
	return h, run
}

type browserVoice struct {
	call    *hub.VoiceCall
	id      string
	events  <-chan protocol.Voice
	offline <-chan struct{}
}

func (b *browserVoice) close() {
	if b.call != nil {
		b.call.Close()
	}
	*b = browserVoice{}
}
func (b *browserVoice) handle(s *Server, ctx context.Context, r *http.Request, f protocol.Voice, valid func() bool, write func(any) error) error {
	if f.CallID == "" || len(f.CallID) > 80 {
		return nil
	}
	reply := func(kind, msg string) error { return write(protocol.Voice{Type: kind, CallID: f.CallID, Message: msg}) }
	switch f.Type {
	case "voice.probe", "voice.start":
		if !valid() {
			return reply("voice.error", "Session expired")
		}
		h, run := s.voiceRoute(ctx, currentUser(r), f)
		if f.Type == "voice.probe" {
			if h != nil {
				return reply("voice.available", "")
			}
			return reply("voice.unavailable", "")
		}
		if h == nil || b.call != nil {
			return reply("voice.error", "Voice unavailable")
		}
		call, err := h.StartVoice(ctx, currentUser(r), run)
		if err != nil {
			return reply("voice.error", "Device offline")
		}
		*b = browserVoice{call: call, id: f.CallID, events: call.Events(), offline: call.Disconnected()}
	case "voice.audio", "voice.interrupt", "voice.stop":
		if b.call == nil || f.CallID != b.id {
			return nil
		}
		if f.Type == "voice.audio" && !f.ValidMedia() {
			return nil
		}
		frame := protocol.Voice{Type: f.Type}
		if f.ValidMedia() {
			frame.Audio = f.Audio
		}
		if err := b.call.Send(ctx, frame); err != nil {
			b.close()
			return reply("voice.error", "Device offline")
		}
	}
	return nil
}

func readBrowser(ctx context.Context, cancel context.CancelFunc, ws *websocket.Conn, frames chan<- protocol.Voice) {
	defer cancel()
	ws.SetReadLimit(4096)
	for {
		var f protocol.Voice
		if wsjson.Read(ctx, ws, &f) != nil {
			return
		}
		if f.Type == "voice.audio" && len(frames) >= 10 {
			continue
		}
		select {
		case frames <- f:
		case <-ctx.Done():
			return
		}
	}
}

func writeBrowser(ctx context.Context, ws *websocket.Conn, notice any) error {
	sendCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return wsjson.Write(sendCtx, ws, notice)
}
