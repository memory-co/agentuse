package test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/inbox"
)

func TestInboxAggregatesPendingSourcesAndDeletesOnlySeenVersions(t *testing.T) {
	s := newService(t)
	box := s.InboxService
	ctx := context.Background()
	root := inbox.Ref{Type: "conversation", ID: "A"}
	b := inbox.Ref{Type: "conversation", ID: "B"}
	c := inbox.Ref{Type: "conversation", ID: "C"}
	send := func(ctx context.Context, resource, source inbox.Ref, event string, seq int64) {
		t.Helper()
		if err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
			return box.Deliver(ctx, tx, inbox.Delivery{UserIDs: []string{"alice", "bob", "bob"}, Resource: resource, Source: source, EventType: event, Seq: seq})
		}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(ctx context.Context, user string, resource inbox.Ref, want int) {
		t.Helper()
		got, err := box.List(ctx, user, resource.Type, 1)
		if err != nil || len(got) != 1 || got[0].ResourceID != resource.ID || got[0].UnreadCount != int64(want) {
			t.Fatalf("summary %s %s: %v, %v, want %d", user, resource.ID, got, err, want)
		}
		details, err := box.ListNotifications(ctx, user, resource)
		if err != nil || len(details) != want {
			t.Fatalf("notifications %s: %v, %v, want %d", user, details, err, want)
		}
	}
	read := func(source inbox.Ref, seq int64, want bool) {
		t.Helper()
		if err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
			changed, err := box.MarkRead(ctx, tx, "alice", root, source, "completed", seq)
			if changed != want {
				t.Errorf("read %s %d: changed=%t, want %t", source.ID, seq, changed, want)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	other := workspace.WithID(ctx, "other")
	flow := inbox.Ref{Type: "workflow", ID: "A"}
	send(other, root, b, "completed", 8)
	send(ctx, flow, b, "completed", 8)
	send(ctx, root, b, "completed", 8)
	send(ctx, root, b, "completed", 9)
	send(ctx, root, b, "completed", 8)
	send(ctx, root, c, "completed", 3)
	check(ctx, "alice", root, 2)
	read(b, 8, false)
	check(ctx, "alice", root, 2)
	read(b, 9, true)
	read(b, 9, false)
	check(ctx, "alice", root, 1)
	read(c, 3, true)
	check(ctx, "alice", root, 0)
	check(ctx, "bob", root, 2)
	check(ctx, "alice", flow, 1)
	check(other, "alice", root, 1)
	rollback := errors.New("rollback event")
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		if err := box.Deliver(ctx, tx, inbox.Delivery{UserIDs: []string{"alice"}, Resource: root, Source: b, EventType: "completed", Seq: 10}); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	check(ctx, "alice", root, 0)
}

func TestChildInboxDirectAndDelegatedRounds(t *testing.T) {
	ctx := context.Background()
	f := roundSetup(t, true)
	s := f.s.ConversationService
	parent, child := f.parent.ID, f.child.ID
	member, _, _, err := f.s.UserService.CreateUser(ctx, "reader", "reader", "reader@example.test", sdk.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	setMember := func(add bool) {
		t.Helper()
		if err := s.SetMember(ctx, f.u, parent, member.ID, add); err != nil {
			t.Fatal(err)
		}
	}
	check := func(u sdk.User, want int64, children ...string) {
		t.Helper()
		list, err := s.Inbox(ctx, u, 100)
		if err != nil || len(list) != 1 || list[0].Conversation.ID != parent || list[0].UnreadCount != want || list[0].Unread != (want > 0) {
			t.Fatalf("%s: want %d unread in parent, got %+v, %v", u.ID, want, list, err)
		}
		ids, err := s.UnreadChildren(ctx, u, parent)
		if err != nil || !slices.Equal(ids, children) {
			t.Fatalf("%s: want child IDs %v, got %v, %v", u.ID, children, ids, err)
		}
	}
	setMember(true)
	check(f.u, 0)
	check(member, 0)
	f.result(t, f.executor.ID, "completed", "Initial delegated result")
	check(f.u, 1, child)
	check(member, 1, child)
	if err := s.MarkInboxRead(ctx, f.u, parent, parentNotices(t, f)[0].Seq); err != nil {
		t.Fatal(err)
	}
	check(f.u, 1, child)
	first, err := s.ReadRound(ctx, f.u, child, 1)
	if err != nil {
		t.Fatal(err)
	}
	firstEnd := *first.Rounds[0].EndMessageSeq
	if err := s.MarkInboxRead(ctx, f.u, child, firstEnd); err != nil {
		t.Fatal(err)
	}
	check(f.u, 0)
	check(member, 1, child)
	if _, err := s.SendMessage(ctx, f.u, child, "Direct follow-up", []string{f.coordinator.ID}, nil, nil, ""); err != nil {
		t.Fatal(err)
	}
	check(f.u, 0)
	input, err := f.s.RunService.DispatchMessage(ctx, f.d, protocol.Message{
		ActiveStreams: []protocol.StreamRef{{ConversationID: child, AgentID: f.executor.ID, AgentVersionID: f.executor.CurrentVersionID}},
	})
	if err != nil || input.ConversationID != child {
		t.Fatal(input, err)
	}
	session, run := uuid.NewString(), uuid.NewString()
	reportNative(t, f.s, f.d, input, session, 1, acceptedEvent(run, "follow-up", input.Content))
	reportNative(t, f.s, f.d, input, session, 2, map[string]any{"type": "result", "run_id": run, "input_ids": []string{"follow-up"}, "status": "completed", "output": "Done"})
	if len(parentNotices(t, f)) != 1 {
		t.Fatal("direct follow-up notified the manager")
	}
	if err := s.MarkInboxRead(ctx, f.u, child, firstEnd); err != nil {
		t.Fatal(err)
	}
	check(f.u, 1, child)
	check(member, 1, child)
	note, err := s.SendMessage(ctx, member, parent, "Another message", nil, nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	check(f.u, 2, child)
	check(member, 1, child)
	if err = s.MarkInboxRead(ctx, f.u, parent, note.Message.Seq); err != nil {
		t.Fatal(err)
	}
	check(f.u, 1, child)
	setMember(false)
	setMember(true)
	check(member, 0)
	if err = s.DeleteConversation(ctx, f.u, child); err != nil {
		t.Fatal(err)
	}
	check(f.u, 0)
}
