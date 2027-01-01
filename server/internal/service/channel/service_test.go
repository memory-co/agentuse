package channel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	im "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"

	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/conversation"
)

var all = Rules{{"include", "chat_type", "eq", "group"}}

func TestChannelRules(t *testing.T) {
	prefix := Rule{"include", "chat_name", "starts_with", "研发"}
	exclude := Rule{"exclude", "chat_name", "contains", "测试"}
	for _, c := range []struct {
		rules Rules
		name  string
		match bool
	}{
		{nil, "研发", false}, {Rules{prefix, exclude}, "研发一组", true},
		{Rules{prefix, exclude}, "研发测试", false}, {Rules{exclude, all[0]}, "研发测试", false},
		{Rules{prefix, exclude}, "产品", false}, {Rules{all[0], exclude}, "", false},
		{Rules{{"include", "chat_id", "eq", "g"}}, "", true},
	} {
		if err := c.rules.validate(); err != nil {
			t.Fatal(err)
		}
		if (c.rules.match("group", "g", c.name) == included) != c.match || c.rules.match("private", "g", c.name) != excluded {
			t.Fatal(c)
		}
	}
	for _, r := range []Rule{exclude, {"include", "chat_type", "eq", "private"}, {"include", "chat_name", "regex", ".*"}, {"include", "chat_id", "contains", " "}} {
		if (Rules{r}).validate() == nil {
			t.Fatal("accepted", r)
		}
	}
}

func TestChatEvents(t *testing.T) {
	var e im.P2MessageReceiveV1
	if err := json.Unmarshal([]byte(`{"header":{"app_id":"a"},"event":{"sender":{"sender_type":"user","sender_id":{"open_id":"ou_1"}},"message":{"message_id":"om_1","parent_id":"om_0","chat_type":"group","chat_id":"oc_1","message_type":"text","create_time":"1234000","content":"{\"text\":\"hi @_user_1\"}","mentions":[{"key":"@_user_1","name":"A"}]}}}`), &e); err != nil {
		t.Fatal(err)
	}
	m, ok := feishuMessage("a", &e)
	if !ok || m.Text != "hi @A" || m.SentAt != 1234 || m.ReplyTo != "om_0" || m.SenderID != "ou_1" {
		t.Fatal(m)
	}
	if _, ok := feishuMessage("other", &e); ok {
		t.Fatal("wrong installation")
	}
	*e.Event.Sender.SenderType = "app"
	if _, ok := feishuMessage("a", &e); ok {
		t.Fatal("bot loop")
	}
	f := dingFrame{Type: "CALLBACK", Headers: map[string]string{"topic": dingTopic, "messageId": "envelope"}, Data: `{"conversationId":"g","conversationTitle":"研发","conversationType":"2","msgtype":"text","msgId":"message","senderId":"u","senderNick":"Alice","createAt":1234000,"text":{"content":"hi"}}`}
	a := f.handle(func(msg conversation.ChannelMessage) error { m = msg; return nil })
	if m.ID != "message" || m.ChatName != "研发" || m.SentAt != 1234 || m.Text != "hi" || a.Code != 200 || a.Headers["messageId"] != "envelope" {
		t.Fatal(m, a)
	}
	a = f.handle(func(conversation.ChannelMessage) error { return errors.New("db error") })
	if a.Code != 500 {
		t.Fatal("acknowledged failed transaction")
	}
}

type feishuAPI struct {
	group         string
	groups, users int
}

func (f *feishuAPI) Do(r *http.Request) (*http.Response, error) {
	var data string
	switch r.URL.Path {
	case "/open-apis/auth/v3/tenant_access_token/internal":
		data = `{"code":0,"tenant_access_token":"stub","expire":7200}`
	case "/open-apis/im/v1/chats/oc_1":
		f.groups++
		data = `{"code":0,"data":{"name":"` + f.group + `"}}`
	case "/open-apis/contact/v3/users/ou_1":
		f.users++
		data = `{"code":0,"data":{"user":{"name":"Alice"}}}`
	default:
		return nil, errors.New("unexpected API call")
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
}

func TestFeishuGroupRename(t *testing.T) {
	var e im.P2MessageReceiveV1
	if err := json.Unmarshal([]byte(`{"header":{"app_id":"test-feishu"},"event":{"sender":{"sender_type":"user","sender_id":{"open_id":"ou_1"}},"message":{"message_id":"om_1","chat_type":"group","chat_id":"oc_1","message_type":"text","content":"{\"text\":\"hello\"}"}}}`), &e); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	f := &feishuAPI{group: "研发"}
	api := lark.NewClient("test-feishu", "unused", lark.WithHttpClient(f), lark.WithLogger(quietLogger{}))
	var got []conversation.ChannelMessage
	s := stream{app: "test-feishu", rules: Rules{all[0], {"exclude", "chat_name", "contains", "测试"}}, receive: func(m conversation.ChannelMessage) error {
		got = append(got, m)
		return nil
	}}
	handler := feishuHandler(ctx, s, api)
	for _, group := range []string{"研发", "研发测试", "研发新群"} {
		f.group = group
		if err := handler(ctx, &e); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != 2 || got[0].ChatName != "研发" || got[1].ChatName != "研发新群" || got[0].SenderName != "Alice" || f.users != 1 || f.groups != 3 {
		t.Fatal(got, f)
	}
	s.rules = Rules{all[0], {"exclude", "chat_id", "eq", "oc_1"}}
	if err := feishuHandler(ctx, s, api)(ctx, &e); err != nil || len(got) != 2 || f.groups != 3 || f.users != 1 {
		t.Fatal("queried excluded group", f, err)
	}
}

func TestChannelSecretScope(t *testing.T) {
	s := New(nil, nil, nil, time.Now)
	if err := s.ConfigureKey(make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	row := models.Channel{ID: "id", Namespace: "ns", Platform: "dingtalk", AppID: "app"}
	box := s.secrets.Seal(nil, nil, []byte("private-secret"), aad(row))
	if bytes.Contains(box, []byte("private-secret")) {
		t.Fatal("plaintext secret")
	}
	row.Namespace = "other"
	if _, err := s.secrets.Open(nil, nil, box, aad(row)); err == nil {
		t.Fatal("copied to another namespace")
	}
}

func TestChannelStreamLifecycle(t *testing.T) {
	input, send := io.Pipe()
	output, receive := io.Pipe()
	defer send.Close()
	defer output.Close()
	done := make(chan error, 1)
	adapter := func(ctx context.Context, st stream) error {
		if st.app != "app1" || st.secret != "test-only-secret" {
			t.Error("invalid credentials")
		}
		st.ready()
		m := conversation.ChannelMessage{ID: "1", ChatID: "g", ChatType: "group", SenderID: "u", Text: "hello"}
		if err := st.receive(m); err == nil {
			t.Error("negative acknowledgement ignored")
		}
		if err := st.receive(m); err != nil {
			t.Error(err)
		}
		<-ctx.Done()
		return ctx.Err()
	}
	go func() {
		defer receive.Close()
		done <- runWorker("id", input, receive, map[string]listener{"stub": adapter})
	}()
	enc, dec := json.NewEncoder(send), json.NewDecoder(output)
	if err := enc.Encode(workerConfig{ID: "id", Platform: "stub", AppID: "app1", Secret: "test-only-secret", Rules: all}); err != nil {
		t.Fatal(err)
	}
	var ready event
	if err := dec.Decode(&ready); err != nil || ready.State != "connected" {
		t.Fatal(err, ready)
	}
	for _, ack := range []bool{false, true} {
		var msg event
		if err := dec.Decode(&msg); err != nil || msg.Message == nil || msg.Message.ID != "1" {
			t.Fatal(err, msg)
		}
		if err := enc.Encode(ack); err != nil {
			t.Fatal(err)
		}
	}
	// Losing the parent must stop an idle connection without another event.
	send.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not exit")
	}
}
