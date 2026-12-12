package controller

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	conversationservice "github.com/memory-co/agentuse/server/internal/service/conversation"
)

func TestConversationFileVersionsAndPinnedReferences(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	route := "/api/conversations/" + f.conversation.ID + "/files/"
	if code := f.e.code(f.token, "PUT", route+"user_input/report.txt", "raw file"); code != 204 {
		t.Fatal(code)
	}
	client := sdk.New(f.e.ts.URL, f.token)
	metadata, err := client.UploadAttachment(ctx, "", f.conversation.ID, "report.txt", strings.NewReader("attachment"))
	if err != nil || metadata.RelativePath != "user_input/report (2).txt" || metadata.Version != 1 {
		t.Fatal("raw namespace collision was ignored", metadata, err)
	}
	if _, err := client.SendMessage(ctx, "", f.conversation.ID, sdk.MessageRequest{Prompt: "keep this file", AttachmentIDs: []string{metadata.ID}}); err != nil {
		t.Fatal(err)
	}
	target := route + "user_input/report%20%282%29.txt"
	put := f.e.req(f.token, "PUT", target+"?expected_version=1", "replace", nil)
	if put.StatusCode != 204 || put.Header.Get("X-File-Version") != "2" {
		t.Fatal("could not append version 2", put.StatusCode, put.Header)
	}
	if code := f.e.code(f.token, "PUT", target+"?expected_version=1", "stale"); code != 409 {
		t.Fatal("out-of-date write did not conflict", code)
	}
	get := func(path, want string) {
		t.Helper()
		req, err := http.NewRequest("GET", f.e.ts.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+f.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != 200 || string(body) != want {
			t.Fatal(path, resp.StatusCode, string(body), err)
		}
	}
	get(target, "replace")
	get(target+"?version=1", "attachment")
	get(metadata.DownloadPath, "attachment")
	if code := f.e.code(f.token, "PUT", route+"copies/report.txt", "attachment"); code != 204 {
		t.Fatal(code)
	}
	var uses, blobs int64
	if err := f.e.st.DB.Model(&models.FileUse{}).Where("file_sha256=?", metadata.SHA256).Count(&uses).Error; err != nil || uses != 2 {
		t.Fatal("expected two path uses of the same content", uses, err)
	}
	if err := f.e.st.DB.Model(&models.File{}).Where("workspace_id=? AND sha256=?", metadata.WorkspaceID, metadata.SHA256).Count(&blobs).Error; err != nil || blobs != 1 {
		t.Fatal("expected one stored object", blobs, err)
	}
	deleted := f.e.req(f.token, "DELETE", target+"?expected_version=2", nil, nil)
	if deleted.StatusCode != 204 || deleted.Header.Get("X-File-Version") != "3" || f.e.code(f.token, "GET", target, nil) != 404 {
		t.Fatal("deletion did not create a tombstone", deleted.StatusCode, deleted.Header)
	}
	get(metadata.DownloadPath, "attachment")
	if code := f.e.code(f.token, "DELETE", target+"?expected_version=2", nil); code != 409 {
		t.Fatal("out-of-date deletion did not conflict", code)
	}
	restored := f.e.req(f.token, "PUT", target+"?expected_version=3", "restored", nil)
	if restored.StatusCode != 204 || restored.Header.Get("X-File-Version") != "4" {
		t.Fatal("recreating a path reused its version", restored.StatusCode, restored.Header)
	}
	files, err := client.AllAttachments(ctx, "", f.conversation.ID)
	if err != nil || len(files) != 3 {
		t.Fatal("list must only contain visible path heads", files, err)
	}
}

func TestConversationFileReadsEnforceBusinessAccess(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	path := "reports/result.txt"
	owner := conversationservice.AttachmentAccess{User: f.u, Token: f.token}
	if _, err := f.e.st.ConversationService.PutConversationFile(ctx, owner, f.conversation.ID, path, strings.NewReader("result"), nil); err != nil {
		t.Fatal(err)
	}
	stream, size, err := f.e.st.ConversationService.OpenConversationFile(ctx, owner, f.conversation.ID, path, 0)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(stream)
	stream.Close()
	if err != nil || size != int64(len(data)) || string(data) != "result" {
		t.Fatal(string(data), size, err)
	}
	stranger, token := f.e.user("stranger", sdk.RoleUser)
	reader := conversationservice.AttachmentAccess{User: stranger, Token: token}
	stream, _, err = f.e.st.ConversationService.OpenConversationFile(ctx, reader, f.conversation.ID, path, 0)
	if err != nil {
		t.Fatal(err)
	}
	stream.Close()
	if _, err = f.e.st.ConversationService.DeleteConversationFile(ctx, reader, f.conversation.ID, path, nil); !errors.Is(err, database.ErrNotFound) {
		t.Fatal("reader deleted file", err)
	}
	for _, access := range []conversationservice.AttachmentAccess{
		{User: stranger, Token: f.token},
		{DeviceID: f.d.ID, Token: f.key}, // No message has been delivered to this device.
	} {
		if stream, _, err := f.e.st.ConversationService.OpenConversationFile(ctx, access, f.conversation.ID, path, 0); !errors.Is(err, database.ErrNotFound) && !errors.Is(err, conversationservice.ErrAttachmentUnauthorized) {
			if stream != nil {
				stream.Close()
			}
			t.Fatal("conversation file bypassed business authorization", err)
		}
	}
}

func TestWorkspaceFileStorageIsolation(t *testing.T) {
	root := t.TempDir()
	e := newEnv(t, Config{FilesDir: root})
	_, token := e.user("file-admin", sdk.RoleAdmin)
	ctx := context.Background()
	base := sdk.New(e.ts.URL, token)
	team, err := base.CreateWorkspace(ctx, sdk.CreateWorkspaceRequest{Name: "Other Files"})
	if err != nil {
		t.Fatal(err)
	}

	upload := func(client *sdk.Client) *sdk.Attachment {
		t.Helper()
		conversation, err := client.CreateConversation(ctx, "", sdk.CreateConversationRequest{Title: "Files"})
		if err != nil {
			t.Fatal(err)
		}
		file, err := client.UploadAttachment(ctx, "", conversation.Conversation.ID, "shared.txt", strings.NewReader("same bytes"))
		if err != nil {
			t.Fatal(err)
		}
		return file
	}

	first := upload(base)
	if stream, _, err := e.st.Files.OpenUse(ctx, e.st.DB, team.ID, first.SHA256); !errors.Is(err, database.ErrNotFound) {
		if stream != nil {
			stream.Close()
		}
		t.Fatal("file is visible in a workspace that has never stored it", err)
	}

	other := base.WithWorkspace(team.ID)
	second := upload(other)
	if second.SHA256 != first.SHA256 {
		t.Fatal("same bytes produced different digests")
	}
	var files []models.File
	if err := e.st.DB.Where("sha256=?", first.SHA256).Find(&files).Error; err != nil || len(files) != 2 {
		t.Fatal("expected an independent file row in each workspace", files, err)
	}
	for _, file := range files {
		want := filepath.Join(root, "blobs", "workspaces", file.WorkspaceID, "sha256", file.SHA256[:2], file.SHA256)
		if file.StorageBackend != "local" || string(file.StoragePath) != want || file.SizeBytes != int64(len("same bytes")) {
			t.Fatalf("unexpected recorded file location or size: %+v", file)
		}
		if body, err := os.ReadFile(want); err != nil || string(body) != "same bytes" {
			t.Fatal(want, string(body), err)
		}
	}

	if err := base.DeleteAttachment(ctx, "", first.ConversationID, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Files.CollectGarbage(ctx, e.st.DB); err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		_, err := os.Stat(string(file.StoragePath))
		if file.WorkspaceID == first.WorkspaceID && !errors.Is(err, os.ErrNotExist) {
			t.Fatal("garbage collection left the unreferenced file", err)
		}
		if file.WorkspaceID == second.WorkspaceID && err != nil {
			t.Fatal("garbage collection touched another workspace", err)
		}
	}
	if code := e.code(token, "GET", second.DownloadPath, nil); code != 200 {
		t.Fatal("other workspace lost its file", code)
	}
}
