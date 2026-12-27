package channel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/memory-co/agentuse/server/internal/service/conversation"
)

const dingTopic = "/v1.0/im/bot/messages/get"

type dingFrame struct {
	Type    string            `json:"type"`
	Headers map[string]string `json:"headers"`
	Data    string            `json:"data"`
}

type dingAck struct {
	Code    int               `json:"code"`
	Headers map[string]string `json:"headers"`
	Message string            `json:"message"`
	Data    string            `json:"data"`
}

func (f dingFrame) handle(receive func(conversation.ChannelMessage) error) dingAck {
	a := dingAck{200, map[string]string{"messageId": f.Headers["messageId"], "contentType": "application/json"}, "ok", ""}
	if f.Type == "SYSTEM" && f.Headers["topic"] == "ping" {
		a.Data = f.Data
		return a
	}
	if f.Type != "CALLBACK" || f.Headers["topic"] != dingTopic {
		return a
	}
	var v struct {
		ConversationId, ConversationTitle, ConversationType string
		MsgId, SenderId, SenderNick, ChatbotUserId, Msgtype string
		CreateAt                                            int64
		Text                                                struct{ Content string }
	}
	if json.Unmarshal([]byte(f.Data), &v) != nil {
		a.Code, a.Message = 400, "invalid message"
		return a
	}
	if v.Msgtype != "text" || v.ConversationType != "2" || v.SenderId == v.ChatbotUserId {
		return a
	}
	err := receive(conversation.ChannelMessage{
		ChatType: "group", ChatID: v.ConversationId, ChatName: v.ConversationTitle, ID: v.MsgId,
		SenderID: v.SenderId, SenderName: v.SenderNick, Text: v.Text.Content, SentAt: v.CreateAt / 1000,
	})
	if err != nil {
		a.Code, a.Message = 500, "cannot save message"
	}
	return a
}

func listenDingTalk(ctx context.Context, s stream) error {
	payload, err := json.Marshal(map[string]any{
		"clientId": s.app, "clientSecret": s.secret, "ua": "agentuse-server",
		"subscriptions": []map[string]string{{"type": "CALLBACK", "topic": dingTopic}},
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.dingtalk.com/v1.0/gateway/connections/open", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	httpClient := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var ticket struct{ Endpoint, Ticket string }
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&ticket) != nil || ticket.Ticket == "" {
		return errors.New("DingTalk connection rejected")
	}
	u, err := url.Parse(ticket.Endpoint)
	if err != nil || u.Scheme != "wss" || !strings.HasSuffix(u.Hostname(), ".dingtalk.com") {
		return errors.New("invalid DingTalk endpoint")
	}
	q := u.Query()
	q.Set("ticket", ticket.Ticket)
	u.RawQuery = q.Encode()
	dial, cancel := context.WithTimeout(ctx, 15*time.Second)
	conn, _, err := websocket.Dial(dial, u.String(), nil)
	cancel()
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(2 << 20)
	s.ready()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Minute):
				ping, done := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Ping(ping)
				done()
				if err != nil {
					stop()
					return
				}
			}
		}
	}()
	for {
		var f dingFrame
		if err := wsjson.Read(ctx, conn, &f); err != nil {
			return err
		}
		if f.Type == "SYSTEM" && f.Headers["topic"] == "disconnect" {
			return nil
		}
		ack := f.handle(s.receive)
		write, done := context.WithTimeout(ctx, 5*time.Second)
		err := wsjson.Write(write, conn, ack)
		done()
		if err != nil {
			return err
		}
	}
}
