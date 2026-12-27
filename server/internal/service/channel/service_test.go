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

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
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

func fixture(t *testing.T) (*Service, sdk.User, Input, models.Channel) {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	q := db.Connection()
	u := sdk.User{ID: "admin", Role: "admin"}
	if err = q.Create(&models.User{ID: u.ID, Name: u.ID, Email: "admin@example.org", TokenHash: "x"}).Error; err != nil {
		t.Fatal(err)
	}
	if err = q.Create(&models.NamespaceMember{Namespace: "default", UserID: u.ID, Role: "admin"}).Error; err != nil {
		t.Fatal(err)
	}

	s := New(db, nil, time.Now)
	if err = s.ConfigureKey(make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	in := Input{Spec: Spec{Platform: "dingtalk", Config: Config{AppID: "app1"}, Enabled: true, SyncRules: all}}
	in.Credentials.AppSecret = "test-only-secret"
	saved, err := s.Save(t.Context(), u, "test", in, 0)
	if err != nil {
		t.Fatal(err)
	}
	var row models.Channel
	if err = q.Take(&row, "id=?", saved.ID).Error; err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(row.Credentials, []byte(in.Credentials.AppSecret)) {
		t.Fatal("plaintext credential")
	}
	return s, u, in, row
}

func TestChannelStreamLifecycle(t *testing.T) {
	s, u, in, row := fixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started, stopped, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		s.run(ctx, map[string]listener{"dingtalk": func(ctx context.Context, st stream) error {
			if st.app != "app1" || st.secret != "test-only-secret" {
				return errors.New("wrong credentials")
			}
			st.ready()
			close(started)
			<-ctx.Done()
			close(stopped)
			return ctx.Err()
		}})
	}()
	wait := func(signal chan struct{}) {
		t.Helper()
		select {
		case <-signal:
		case <-time.After(5 * time.Second):
			t.Fatal("worker timeout")
		}
	}
	wait(started)
	if s.state(row) != "connected" {
		t.Fatal(s.state(row))
	}
	in.Enabled = false
	if _, err := s.Save(ctx, u, "test", in, row.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	wait(stopped)
	cancel()
	wait(done)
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

func TestChannelCredentialRotation(t *testing.T) {
	s, admin, in, row := fixture(t)
	ctx := t.Context()
	if _, err := s.Save(ctx, admin, "duplicate", in, 0); err == nil {
		t.Fatal("created competing streams for one app")
	}
	in.Config.AppID = "another"
	if _, err := s.Save(ctx, admin, row.Name, in, row.UpdatedAt); err == nil {
		t.Fatal("changed application for existing channel")
	}
	in.Config.AppID = row.AppID
	in.Credentials.AppSecret = ""
	read := func() models.Channel {
		t.Helper()
		var current models.Channel
		if err := s.DB.Connection().Take(&current, "id=?", row.ID).Error; err != nil {
			t.Fatal(err)
		}
		return current
	}
	v, err := s.Save(ctx, admin, row.Name, in, row.UpdatedAt)
	if err != nil || !bytes.Equal(read().Credentials, row.Credentials) {
		t.Fatal("lost credentials on update", err)
	}
	in.Credentials.AppSecret = "changed"
	if _, err = s.Save(ctx, admin, row.Name, in, v.Version); err != nil {
		t.Fatal(err)
	}
	now := read()
	key, err := s.secrets.Open(nil, nil, now.Credentials, aad(now))
	if err != nil || string(key) != "changed" {
		t.Fatal("rotation failed", err)
	}
	now.Namespace = "different"
	if _, err = s.secrets.Open(nil, nil, now.Credentials, aad(now)); err == nil {
		t.Fatal("credentials could be copied across namespaces")
	}
}
