package channel

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	"github.com/larksuite/oapi-sdk-go/v3/event"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	contact "github.com/larksuite/oapi-sdk-go/v3/service/contact/v3"
	im "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	"github.com/larksuite/oapi-sdk-go/v3/ws"

	"github.com/memory-co/agentuse/server/internal/service/conversation"
)

// SDK logs can include event payloads and authentication URLs. Expose only
// connection state to administrators.
type quietLogger struct{}

func (quietLogger) Debug(context.Context, ...any) {}
func (quietLogger) Info(context.Context, ...any)  {}
func (quietLogger) Warn(context.Context, ...any)  {}
func (quietLogger) Error(context.Context, ...any) {}

func str(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func feishuMessage(app string, e *im.P2MessageReceiveV1) (conversation.ChannelMessage, bool) {
	var msg conversation.ChannelMessage
	if e == nil || e.EventV2Base == nil || e.EventV2Base.Header == nil || e.EventV2Base.Header.AppID != app || e.Event == nil {
		return msg, false
	}
	m, sender := e.Event.Message, e.Event.Sender
	if sender == nil || sender.SenderId == nil || str(sender.SenderType) != "user" || m == nil || str(m.ChatType) != "group" || str(m.MessageType) != "text" {
		return msg, false
	}
	var content struct{ Text string }
	if json.Unmarshal([]byte(str(m.Content)), &content) != nil {
		return msg, false
	}
	var mentions []*im.MentionEvent
	for _, mention := range m.Mentions {
		if mention != nil && str(mention.Key) != "" && str(mention.Name) != "" {
			mentions = append(mentions, mention)
		}
	}
	// @_user_10 must be replaced before @_user_1.
	slices.SortFunc(mentions, func(a, b *im.MentionEvent) int { return len(*b.Key) - len(*a.Key) })
	var replacements []string
	for _, mention := range mentions {
		replacements = append(replacements, *mention.Key, "@"+*mention.Name)
	}
	sent, _ := strconv.ParseInt(str(m.CreateTime), 10, 64)
	msg = conversation.ChannelMessage{ChatType: "group", ChatID: str(m.ChatId), ID: str(m.MessageId), ReplyTo: str(m.ParentId),
		SenderID: str(sender.SenderId.OpenId), Text: strings.NewReplacer(replacements...).Replace(content.Text), SentAt: sent / 1000}
	return msg, msg.ChatID != "" && msg.SenderID != "" && msg.ID != ""
}

// Cache display names only, per connection. When the name could change an
// inclusion decision, the event handler always reads it from Feishu.
type displayNames struct {
	mu     sync.Mutex
	values map[string]string
	until  time.Time
}

func (c *displayNames) get(id string, lookup func() string) string {
	c.mu.Lock()
	if time.Now().After(c.until) || len(c.values) >= 1024 {
		c.values = make(map[string]string)
		c.until = time.Now().Add(time.Minute)
	}
	name, ok := c.values[id]
	c.mu.Unlock()
	if ok {
		return name
	}
	name = lookup()
	c.mu.Lock()
	c.values[id] = name
	c.mu.Unlock()
	return name
}

func feishuHandler(ctx context.Context, s stream, api *lark.Client) func(context.Context, *im.P2MessageReceiveV1) error {
	var names displayNames
	return func(_ context.Context, e *im.P2MessageReceiveV1) error {
		msg, ok := feishuMessage(s.app, e)
		if !ok {
			return nil
		}
		match := s.rules.match(msg.ChatType, msg.ChatID, "")
		if match == excluded {
			return nil
		}
		lookup, cancel := context.WithTimeout(ctx, 1800*time.Millisecond)
		defer cancel()
		groupName := func() string {
			chat, err := api.Im.Chat.Get(lookup, im.NewGetChatReqBuilder().ChatId(msg.ChatID).Build())
			if err == nil && chat.Success() && chat.Data != nil {
				return str(chat.Data.Name)
			}
			return ""
		}
		if match == needName {
			msg.ChatName = groupName()
			switch s.rules.match(msg.ChatType, msg.ChatID, msg.ChatName) {
			case excluded:
				return nil
			case needName:
				// The receiver reports unresolved required names for retry.
				return s.receive(msg)
			}
		} else {
			msg.ChatName = names.get("group/"+msg.ChatID, groupName)
		}
		msg.SenderName = names.get("user/"+msg.SenderID, func() string {
			person, err := api.Contact.User.Get(lookup, contact.NewGetUserReqBuilder().UserIdType("open_id").UserId(msg.SenderID).Build())
			if err == nil && person.Success() && person.Data != nil && person.Data.User != nil {
				return str(person.Data.User.Name)
			}
			return ""
		})
		return s.receive(msg)
	}
}

func listenFeishu(ctx context.Context, s stream) error {
	api := lark.NewClient(s.app, s.secret, lark.WithLogger(quietLogger{}), lark.WithHttpClient(&http.Client{Timeout: 2 * time.Second}))
	handler := dispatcher.NewEventDispatcher("", "").OnP2MessageReceiveV1(feishuHandler(ctx, s, api))
	handler.InitConfig(larkevent.WithLogger(quietLogger{}))
	client := ws.NewClient(s.app, s.secret, ws.WithLogger(quietLogger{}), ws.WithEventHandler(handler), ws.WithAutoReconnect(false), ws.WithOnReady(s.ready))
	return client.Start(ctx)
}
