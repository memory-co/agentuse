package controller

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestConversationMembershipAndInbox(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	owner, alice := e.user("alice", sdk.RoleUser)
	member, bob := e.user("bob", sdk.RoleUser)
	_, admin := e.user("admin", sdk.RoleAdmin)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := sdk.New(e.ts.URL, alice)
	created, err := client.CreateConversation(ctx, "", sdk.CreateConversationRequest{Title: "Shared thread", Prompt: "Before sharing"})
	if err != nil {
		t.Fatal(err)
	}
	id := created.Conversation.ID
	const api = "/api/workspaces/default/conversations"
	path := api + "/" + id
	attachment, err := client.UploadAttachment(ctx, "", id, "example.txt", strings.NewReader("shared file"))
	if err != nil {
		t.Fatal(err)
	}
	status := func(token, method, url string, body any, want int) {
		t.Helper()
		if got := e.code(token, method, url, body); got != want {
			t.Fatalf("%s %s: status %d, want %d", method, url, got, want)
		}
	}
	inbox := func(token string, count int, unread bool) {
		t.Helper()
		var rows []sdk.InboxEntry
		if got := e.req(token, "GET", api+"/inbox", nil, &rows).StatusCode; got != 200 || len(rows) != count {
			t.Fatalf("inbox: %d %+v, want %d entries", got, rows, count)
		}
		if count > 0 && (rows[0].Conversation.ID != id || rows[0].Unread != unread) {
			t.Fatalf("inbox entry: %+v, want %s unread=%v", rows[0], id, unread)
		}
	}
	status(bob, "GET", path, nil, 200)
	inbox(alice, 1, false)
	inbox(bob, 0, false)
	inbox(admin, 0, false)
	status(bob, "GET", path+"/unread-children", nil, 404)
	status(bob, "PUT", path+"/read", sdk.ReadInboxRequest{MessageSeq: 1}, 404)

	cookie := e.browserSession(member)
	socket, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.ts.URL, "http")+"/api/workspaces/default/browser/ws",
		&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {cookie.String()}}})
	if err != nil {
		t.Fatal(err)
	}
	defer socket.CloseNow()
	var ready browserNotice
	if err := wsjson.Read(ctx, socket, &ready); err != nil || ready.Type != "ready" {
		t.Fatal(ready, err)
	}
	waitFor := func(resource string) {
		t.Helper()
		for {
			var notice browserNotice
			if err := wsjson.Read(ctx, socket, &notice); err != nil {
				t.Fatal(resource, err)
			}
			for _, change := range notice.Changes {
				if change.Resource == resource && (change.ID == id || resource == "inbox") {
					return
				}
			}
		}
	}
	var candidates []sdk.ConversationPerson
	if got := e.req(alice, "GET", path+"/member-candidates", nil, &candidates).StatusCode; got != 200 || len(candidates) != 2 {
		t.Fatal("workspace candidates", got, candidates)
	}
	memberPath := path + "/members/" + member.ID
	status(alice, "PUT", memberPath, nil, 204)
	waitFor("conversation_members")
	status(alice, "PUT", memberPath, nil, 204)
	inbox(bob, 1, false)
	var members []sdk.ConversationMember
	if got := e.req(bob, "GET", path+"/members", nil, &members).StatusCode; got != 200 || len(members) != 2 || members[0].UserID != owner.ID || members[0].Role != "owner" || members[1].UserID != member.ID {
		t.Fatal("conversation members", got, members)
	}
	var detail sdk.ConversationDetail
	if got := e.req(bob, "GET", path, nil, &detail).StatusCode; got != 200 || len(detail.Messages) != 1 {
		t.Fatal("shared history", got, detail.Messages)
	}
	status(bob, "GET", attachment.DownloadPath, nil, 200)
	status(bob, "GET", path+"/member-candidates", nil, 403)
	status(bob, "DELETE", memberPath, nil, 403)
	status(bob, "DELETE", path, nil, 403)
	status(bob, "POST", path+"/messages", sdk.MessageRequest{Prompt: "Dispatch owner agent", ToAgentIDs: []string{"owner-agent"}}, 403)
	status(alice, "POST", path+"/messages", sdk.MessageRequest{Prompt: "Hello Bob", ToUserIDs: []string{member.ID}}, 201)
	waitFor("conversations")
	inbox(bob, 1, true)
	status(alice, "POST", path+"/messages", sdk.MessageRequest{Prompt: "One more message"}, 201)
	status(bob, "PUT", path+"/read", sdk.ReadInboxRequest{MessageSeq: 2}, 204)
	inbox(bob, 1, true)
	status(bob, "PUT", path+"/read", sdk.ReadInboxRequest{MessageSeq: 3}, 204)
	waitFor("inbox")
	status(bob, "PUT", path+"/read", sdk.ReadInboxRequest{MessageSeq: 2}, 204)
	inbox(bob, 1, false)
	status(bob, "POST", path+"/messages", sdk.MessageRequest{Prompt: "Hello Alice"}, 201)
	inbox(alice, 1, true)
	inbox(bob, 1, false)
	status(alice, "DELETE", memberPath, nil, 204)
	waitFor("conversation_members")
	inbox(bob, 0, false)
	status(bob, "GET", path, nil, 200)
	status(bob, "GET", attachment.DownloadPath, nil, 200)
	status(bob, "DELETE", path+"/attachments/"+attachment.ID, nil, 404)
	status(bob, "DELETE", path+"/files/"+attachment.RelativePath, nil, 404)
	status(bob, "GET", attachment.DownloadPath, nil, 200)
	status(bob, "POST", path+"/messages", sdk.MessageRequest{Prompt: "After removal"}, 404)

	status(alice, "PUT", memberPath, nil, 204)
	status(alice, "DELETE", path, nil, 204)
	inbox(alice, 0, false)
	inbox(bob, 0, false)
	for table, field := range map[any]string{
		&models.Inbox{}: "resource_id", &models.InboxNotification{}: "resource_id", &models.ConversationMember{}: "conversation_id",
	} {
		var count int64
		if err := e.st.DB.Model(table).Where(map[string]any{field: id}).Count(&count).Error; err != nil || count != 0 {
			t.Fatal("conversation retained orphan rows", table, count, err)
		}
	}
}
