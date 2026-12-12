package api_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/sdk/golang/api"
)

func TestGeneratedRequests(t *testing.T) {
	const base = "/apis/agentuse.net/v1/namespaces/demo"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/vnd.agentuse.dto+json" ||
			r.Header.Get("Authorization") != "Bearer token" ||
			r.Header.Get("X-Agentuse-User") != "member" || r.Header.Get("X-Agentuse-Run") != "run" {
			t.Error("missing credentials or DTO headers")
		}
		switch r.Method + " " + r.URL.RequestURI() {
		case "PUT " + base + "/conversations/c/files/a/b%20c%23d?expected_version=0":
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != "file" || r.Header.Get("Content-Type") != "application/octet-stream" {
				t.Error("invalid file payload")
			}
			w.WriteHeader(204)
		case "GET " + base + "/items?match_any_person=false":
			fmt.Fprint(w, `{"items":[{"title":"test"}]}`)
		case "GET " + base + "/agents/missing":
			w.WriteHeader(404)
			fmt.Fprint(w, `{"error":"missing agent"}`)
		default:
			t.Errorf("unexpected request %v", r.URL)
			w.WriteHeader(400)
		}
	}))
	defer s.Close()
	client := agentuse.New(s.URL, "token").WithNamespace("demo")
	client.RunID = "run"
	c := client.API("member")
	ctx := context.Background()
	err := c.UploadConversationFile(ctx, api.UploadConversationFileParams{
		ID: "c", Path: "a/b c#d", ExpectedVersion: api.Ptr(int64(0)), Body: strings.NewReader("file"),
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := c.ListIssues(ctx, api.ListIssuesParams{MatchAnyPerson: api.Ptr(false)})
	if err != nil || len(page.Items) != 1 || page.Items[0].Title != "test" {
		t.Fatalf("wrong page: %v, %v", page, err)
	}
	_, err = c.GetAgent(ctx, api.GetAgentParams{ID: "missing"})
	if !agentuse.IsStatus(err, 404) || !strings.Contains(err.Error(), "missing agent") {
		t.Fatalf("unexpected error %v", err)
	}
	if _, err = c.GetAgent(ctx, api.GetAgentParams{ID: ".."}); err == nil {
		t.Fatal("accepted invalid segment")
	}
}

// TestSDKServer runs after Python and Node have written fixtures in an isolated namespace.
func TestSDKServer(t *testing.T) {
	if os.Getenv("SDK_TEST_URL") == "" {
		t.Skip("run make sdk-test to start a temporary server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client := agentuse.New(os.Getenv("SDK_TEST_URL"), os.Getenv("SDK_TEST_TOKEN")).WithNamespace(os.Getenv("SDK_TEST_NAMESPACE"))
	c := client.API("")
	views, err := c.ListViews(ctx, api.ListViewsParams{Kind: "issue"})
	if err != nil || len(views) != 1 || views[0].Name != "Python" {
		t.Fatalf("unexpected views: %v, %v", views, err)
	}
	items, err := c.ListIssues(ctx, api.ListIssuesParams{})
	if err != nil || len(items.Items) != 1 || items.Items[0].Title != "Test SDK" {
		t.Fatalf("unexpected items: %v, %v", items, err)
	}
	assets, err := c.ListAssets(ctx, api.ListAssetsParams{})
	i := slices.IndexFunc(assets, func(a api.Asset) bool { return a.Filename == "test.zip" })
	if err != nil || i < 0 {
		t.Fatalf("list assets: %v", err)
	}
	zip, err := c.PreviewAssetZIP(ctx, api.PreviewAssetZIPParams{ID: assets[i].ID, Version: fmt.Sprint(assets[i].CurrentVersion)})
	if err != nil || len(zip.Entries) != 1 || zip.Entries[0].Name != "hello.txt" {
		t.Fatalf("ZIP: %v, %v", zip, err)
	}
	created, err := c.CreateConversation(ctx, api.CreateConversationParams{Body: api.CreateConversationRequest{Prompt: api.Ptr("hello")}})
	if err != nil || created.Message == nil {
		t.Fatalf("create: %v", err)
	}
	id := created.Conversation.ID
	if _, err = client.WaitConversation(ctx, "", id, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	inbox, err := c.ListInbox(ctx)
	if err != nil || !slices.ContainsFunc(inbox, func(entry api.InboxEntry) bool { return entry.Conversation.ID == id }) {
		t.Fatalf("inbox: %d, %v", len(inbox), err)
	}
	if err = c.MarkInboxRead(ctx, api.MarkInboxReadParams{ID: id, Body: api.ReadInboxRequest{MessageSeq: created.Message.Seq}}); err != nil {
		t.Fatal(err)
	}
	pdf, err := c.UploadAttachment(ctx, api.UploadAttachmentParams{ID: id, File: api.Upload{Filename: "doc.pdf", Reader: strings.NewReader("%PDF-1.7\n%%EOF")}})
	if err != nil {
		t.Fatal(err)
	}
	part, err := c.PreviewAttachmentPDF(ctx, api.PreviewAttachmentPDFParams{ID: id, AttachmentID: pdf.ID, Range: "bytes=0-3"})
	if err != nil {
		t.Fatal(err)
	}
	defer part.Body.Close()
	data, err := io.ReadAll(part.Body)
	if err != nil || part.StatusCode != 206 || string(data) != "%PDF" {
		t.Fatalf("PDF: %q, %v", data, err)
	}
}
