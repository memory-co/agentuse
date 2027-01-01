package test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/channel"
	"github.com/memory-co/agentuse/server/internal/service/conversation"
)

func TestChannelTimeline(t *testing.T) {
	root := newService(t)
	root.Now = time.Now
	s := root.ChannelService
	ctx := t.Context()
	owner, _, _, err := root.UserService.CreateUser(ctx, "channel-admin", "channel-admin", "admin@example.test", sdk.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	all := channel.Rules{{Action: "include", Field: "chat_type", Operator: "eq", Value: "group"}}
	in := channel.Input{Spec: channel.Spec{Platform: "dingtalk", Config: channel.Config{AppID: "app1"}, Enabled: true, SyncRules: all}}
	in.Credentials.AppSecret = "fixture"
	row, err := s.Save(ctx, owner, "test", in, 0)
	if err != nil {
		t.Fatal(err)
	}
	msg := conversation.ChannelMessage{ChatType: "group", ChatID: "g1", ChatName: "Support", SenderID: "external-user", SenderName: "Alice", Text: "@bot help", ID: "m1", SentAt: 1234}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if err := s.Receive(ctx, row.ID, row.Version, msg); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	list := func() []sdk.InboxEntry {
		t.Helper()
		items, err := s.Conversations.Inbox(ctx, owner, 10)
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	items := list()
	if len(items) != 1 || items[0].UnreadCount != 1 {
		t.Fatal(items)
	}
	c := items[0].Conversation
	if c.ChannelID != row.ID || c.ExternalChatID != "g1" || c.Title != "Support" || c.ParentConversationID != "" {
		t.Fatal(c)
	}
	if err := s.Conversations.MarkInboxRead(ctx, owner, c.ID, 1); err != nil {
		t.Fatal(err)
	}
	send := func(r channel.Channel) {
		t.Helper()
		if err := s.Receive(ctx, r.ID, r.Version, msg); err != nil {
			t.Fatal(err)
		}
	}
	send(row)
	if list()[0].Unread {
		t.Fatal("duplicate restored unread")
	}
	msg.ChatName = "New name"
	msg.ID, msg.ReplyTo = "m2", "m1"
	send(row)
	if v := list()[0]; v.Conversation.ExternalChatName != "New name" || !v.Unread {
		t.Fatal(v)
	}
	messages, err := s.Conversations.Messages(ctx, c.ID)
	if err != nil || len(messages) != 2 {
		t.Fatal(messages, err)
	}
	m := messages[0]
	if m.AuthorName != "Alice" || m.AuthorUserID != "" || m.AuthorRole != "external" || m.Source != "channel" || m.ExternalCreatedAt != 1234 || m.ExternalMessageID != "m1" || m.ExternalSenderID != "external-user" || len(m.ToAgentIDs) != 0 || messages[1].ReplyToMessageID != m.ID {
		t.Fatal(messages)
	}
	var count int64
	if err := s.DB.Connection().Model(&models.Run{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal(count, err)
	}
	msg.ChatID = "g2"
	send(row)
	if len(list()) != 2 {
		t.Fatal("chats merged")
	}
	if _, err = s.Conversations.GetConversation(workspace.WithID(ctx, "other"), owner, c.ID); !errors.Is(err, database.ErrNotFound) {
		t.Fatal(err)
	}
	in.Credentials.AppSecret = ""
	in.SyncRules = channel.Rules{{Action: "include", Field: "chat_name", Operator: "eq", Value: "other"}}
	v, err := s.Save(ctx, owner, "test", in, row.Version)
	if err != nil {
		t.Fatal(err)
	}
	msg.ID, msg.ChatID = "m3", "g1"
	send(row)
	row.Version = v.Version
	send(row)
	if ms, _ := s.Conversations.Messages(ctx, c.ID); len(ms) != 2 {
		t.Fatal(ms)
	}
	in.SyncRules = all
	v, err = s.Save(ctx, owner, "test", in, v.Version)
	if err != nil {
		t.Fatal(err)
	}
	row.Version = v.Version
	send(row)
	if ms, _ := s.Conversations.Messages(ctx, c.ID); len(ms) != 3 {
		t.Fatal(ms)
	}
	if err = s.Delete(ctx, owner, "test", row.ID); err != nil {
		t.Fatal(err)
	}
	msg.ID = "m4"
	send(row)
	if ms, _ := s.Conversations.Messages(ctx, c.ID); len(ms) != 3 {
		t.Fatal(ms)
	}
}

func TestChannelCredentialRotationAndNodeControl(t *testing.T) {
	root := newService(t)
	ctx := t.Context()
	admin, _, _, err := root.UserService.CreateUser(ctx, "channel-admin", "channel-admin", "admin@example.test", sdk.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	s, nodes := root.ChannelService, root.NodeService
	in := channel.Input{Spec: channel.Spec{Platform: "feishu", Config: channel.Config{AppID: "app1"}, Enabled: true, SyncRules: channel.Rules{{Action: "include", Field: "chat_type", Operator: "eq", Value: "group"}}}}
	in.Credentials.AppSecret = "test-only-secret"
	row, err := s.Save(ctx, admin, "support", in, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Save(ctx, admin, "duplicate", in, 0); err == nil {
		t.Fatal("created competing streams")
	}
	var count int64
	if err = s.DB.Connection().Model(&models.Node{}).Where("created_by=? AND type=?", "system", "process").Count(&count).Error; err != nil || count != 1 {
		t.Fatal("orphaned process", count, err)
	}
	read := func() models.Channel {
		t.Helper()
		var c models.Channel
		if err := s.DB.Connection().Take(&c, "id=?", row.ID).Error; err != nil {
			t.Fatal(err)
		}
		return c
	}
	before := read()
	if bytes.Contains(before.Credentials, []byte(in.Credentials.AppSecret)) {
		t.Fatal("plaintext credentials")
	}
	in.Config.AppID = "another"
	if _, err = s.Save(ctx, admin, row.Name, in, row.Version); err == nil {
		t.Fatal("changed application")
	}
	in.Config.AppID = before.AppID
	in.Credentials.AppSecret = ""
	row, err = s.Save(ctx, admin, row.Name, in, row.Version)
	if err != nil || !bytes.Equal(read().Credentials, before.Credentials) {
		t.Fatal("lost credentials", err)
	}
	in.Credentials.AppSecret = "rotated"
	row, err = s.Save(ctx, admin, row.Name, in, row.Version)
	if err != nil || bytes.Equal(read().Credentials, before.Credentials) {
		t.Fatal("rotation failed", err)
	}
	n, err := nodes.Get(ctx, admin, row.NodeName)
	if err != nil || n.ID != before.NodeID || n.Status.Process == nil || n.Status.Process.ID != row.ID {
		t.Fatal("channel changed node", err)
	}
	for _, action := range []string{"delete", "renew"} {
		if _, err := nodes.Action(ctx, admin, n.Name, n.ID, action, "", nil); err == nil {
			t.Fatal("allowed direct action", action)
		}
	}
	if _, err := root.PermissionService.ListAccess(ctx, admin, "nodes", n.ID); !errors.Is(err, database.ErrNotFound) {
		t.Fatal("system node exposed to access management", err)
	}
	member := admin
	member.Role = sdk.RoleUser
	if _, err := nodes.Get(ctx, member, n.Name); err == nil {
		t.Fatal("system node exposed to non-admin")
	}
	var pipe bytes.Buffer
	msg := conversation.ChannelMessage{ChatType: "group", ChatID: "g1", SenderID: "external-user", Text: "secret test message", ID: "m1"}
	raw, err := json.Marshal(map[string]any{"message": msg})
	if err != nil {
		t.Fatal(err)
	}
	events := string(raw) + "\n" + `{"message":{"ChatType":"group","Text":"missing sender"}}`
	if err := s.ServeProcess(ctx, n, strings.NewReader(events), &pipe, func(string) {}); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	var cfg struct{ Secret string }
	if err := json.Unmarshal(pipe.Next(bytes.IndexByte(pipe.Bytes(), '\n')+1), &cfg); err != nil || cfg.Secret != "rotated" || pipe.String() != "true\nfalse\n" {
		t.Fatal("invalid worker config or acknowledgements", err)
	}
	if _, err := nodes.Action(ctx, admin, n.Name, n.ID, "stop", "", nil); err != nil {
		t.Fatal(err)
	}
	items, err := s.List(ctx, admin, row.Name)
	if err != nil || len(items) != 1 || items[0].Spec.Enabled || items[0].State != "disabled" || items[0].Version == row.Version {
		t.Fatal("channel did not follow node", items, err)
	}
	if _, err := s.Save(ctx, admin, row.Name, in, row.Version); !errors.Is(err, database.ErrResourceConflict) {
		t.Fatal("stale form reopened channel", err)
	}
	pipe.Reset()
	if err := s.ServeProcess(ctx, n, strings.NewReader(events), &pipe, func(string) {}); !errors.Is(err, database.ErrResourceConflict) || pipe.Len() != 0 {
		t.Fatal("old worker got secret", err)
	}
	msg.ID = "m2"
	if err := s.Receive(ctx, row.ID, row.Version, msg); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Connection().Model(&models.Message{}).Where("source=?", "channel").Count(&count).Error; err != nil || count != 1 {
		t.Fatal("stale callback wrote a message", count, err)
	}
}
