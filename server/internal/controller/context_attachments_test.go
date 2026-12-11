package controller

import (
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/protocol"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestContextOutputAttributionFilteringAndUploadLifetime(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	user := sdk.New(f.e.ts.URL, f.token)
	device := sdk.New(f.e.ts.URL, f.key)
	input, err := user.UploadAttachment(ctx, "", f.conversation.ID, "input.txt", strings.NewReader("input"))
	if err != nil || input.Source != "user" || input.CreatedByRunID != "" || input.DeviceID != "" {
		t.Fatal(input, err)
	}
	seq := int64(0)
	report := func(p protocol.ConversationMessage, event any) {
		t.Helper()
		seq++
		data, _ := json.Marshal(event)
		err := f.e.st.ConversationService.ReportClientEvent(ctx, f.d.ID, protocol.ClientEvent{AccessToken: p.Access.Token, ConversationID: f.conversation.ID, SessionID: "native", AgentID: f.agent, AgentVersionID: p.AgentVersionID, Revision: "test", MessageID: p.MessageID, Seq: seq, Event: data})
		if err != nil {
			t.Fatal(err)
		}
	}
	start := func(prompt, input string) (protocol.ConversationMessage, string) {
		t.Helper()
		_, err := f.e.st.ConversationService.SendMessage(ctx, f.u, f.conversation.ID, prompt, []string{f.agent}, nil, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		p, err := f.e.st.RunService.DispatchMessage(ctx, f.d)
		if err != nil {
			t.Fatal(err)
		}
		run := uuid.NewString()
		report(p, map[string]any{"type": "accepted", "run_id": run, "input_id": input, "text": prompt})
		return p, run
	}
	first, one := start("first", "one")
	device.Token = first.Access.Token
	second, two := start("queued", "two")
	for _, run := range []string{uuid.NewString()} {
		device.RunID = run
		if _, err := device.UploadAttachment(ctx, "", f.conversation.ID, "bad.txt", strings.NewReader("invalid")); !sdk.IsStatus(err, 403) {
			t.Fatal("unattributed output accepted", err)
		}
	}
	device.RunID = one
	var firstOutput sdk.Attachment
	for i := 0; i < 2; i++ {
		output, err := device.UploadAttachment(ctx, "", f.conversation.ID, "report.txt", strings.NewReader("output"))
		if err != nil || output.CreatedByRunID != one || output.CreatedByAgentID != f.agent || output.Source != "device" || output.DeviceID != f.d.ID {
			t.Fatal(output, err)
		}
		if i == 0 {
			firstOutput = *output
		}
	}
	// Replacing the path head must not change the earlier Run's pinned version.
	overwrite := "/api/conversations/" + f.conversation.ID + "/files/" + firstOutput.RelativePath
	if status := f.e.code(f.token, http.MethodPut, overwrite, "new head"); status != http.StatusNoContent {
		t.Fatal("overwrite output path", status)
	}
	device.Token = second.Access.Token
	device.RunID = two
	temporary, err := device.UploadAttachment(ctx, "", f.conversation.ID, "temporary.txt", strings.NewReader("discarded output"))
	if err != nil {
		t.Fatal(err)
	}
	if err := user.DeleteAttachment(ctx, "", f.conversation.ID, temporary.ID); err != nil {
		t.Fatal("delete output before it is pinned by a reply", err)
	}
	if outputs, err := device.AllRunAttachments(ctx, "", f.conversation.ID, two); err != nil || len(outputs) != 0 {
		t.Fatal("deleted output still attached to the run", outputs, err)
	}
	if _, err := device.UploadAttachment(ctx, "", f.conversation.ID, "other.txt", strings.NewReader("other run")); err != nil {
		t.Fatal(err)
	}
	if _, err := user.UploadAttachment(ctx, "", f.conversation.ID, "future.txt", strings.NewReader("new input")); err != nil {
		t.Fatal(err)
	}
	page, err := device.ListRunAttachments(ctx, "", f.conversation.ID, one, 1, "")
	if err != nil || len(page.Attachments) != 1 || page.NextCursor == nil {
		t.Fatal(page, err)
	}
	next, err := device.ListRunAttachments(ctx, "", f.conversation.ID, one, 1, *page.NextCursor)
	if err != nil || len(next.Attachments) != 1 || next.NextCursor != nil || next.Attachments[0].ID == page.Attachments[0].ID {
		t.Fatal(next, err)
	}
	if _, err := device.ListRunAttachments(ctx, "", f.conversation.ID, two, 1, *page.NextCursor); !sdk.IsStatus(err, 400) {
		t.Fatal("cross-run cursor accepted", err)
	}
	outputs, err := device.AllRunAttachments(ctx, "", f.conversation.ID, two)
	if err != nil || len(outputs) != 1 || outputs[0].CreatedByRunID != two {
		t.Fatal(outputs, err)
	}
	report(first, map[string]any{"type": "result", "run_id": one, "status": "completed", "input_ids": []string{"one"}, "output": "done"})
	device.Token = first.Access.Token
	device.RunID = one
	if _, err := device.UploadAttachment(ctx, "", f.conversation.ID, "late.txt", strings.NewReader("late")); !sdk.IsStatus(err, 403) {
		t.Fatal("terminal run uploaded", err)
	}
	if outputs, err = user.AllRunAttachments(ctx, "", f.conversation.ID, one); err != nil || len(outputs) != 2 {
		t.Fatal("historical outputs unreadable", outputs, err)
	}
	detail, err := user.GetConversation(ctx, "", f.conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	var pinned bool
	for _, message := range detail.Messages {
		if message.AuthorRole != sdk.RoleAgentMsg || message.ReplyToMessageID != first.MessageID {
			continue
		}
		for _, file := range message.Attachments {
			pinned = pinned || (file.ID == firstOutput.ID && file.Version == firstOutput.Version && file.CreatedByRunID == one)
		}
	}
	if !pinned {
		t.Fatal("the reply did not retain the output version produced by the run")
	}
	foreign, _, err := f.e.st.ConversationService.CreateConversation(ctx, f.u, "", "elsewhere", "", nil, nil, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := user.ListRunAttachments(ctx, "", foreign.ID, one, 100, ""); !sdk.IsStatus(err, 404) {
		t.Fatal("run queried in another conversation", err)
	}

	// End run two after the body has started, but before publishing its file.
	reader, writer := io.Pipe()
	multipartWriter := multipart.NewWriter(writer)
	req, _ := http.NewRequest("POST", f.e.ts.URL+f.path(), reader)
	req.Header.Set("Authorization", "Bearer "+second.Access.Token)
	req.Header.Set("X-Agentuse-Run", two)
	req.Header.Set("Content-Type", multipartWriter.FormDataContentType())
	done := make(chan int, 1)
	go func() {
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			done <- 0
			return
		}
		response.Body.Close()
		done <- response.StatusCode
	}()
	part, err := multipartWriter.CreateFormFile("file", "racing.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write([]byte(strings.Repeat("x", 512))); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		ready := false
		entries, _ := os.ReadDir(os.TempDir())
		for _, entry := range entries {
			if info, err := entry.Info(); err == nil && strings.HasPrefix(entry.Name(), "agentuse-upload-") && info.Size() >= 512 {
				ready = true
			}
		}
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("upload body did not reach the Server")
		}
		time.Sleep(10 * time.Millisecond)
	}
	report(second, map[string]any{"type": "result", "run_id": two, "status": "completed", "input_ids": []string{"two"}, "output": "done"})
	multipartWriter.Close()
	writer.Close()
	if status := <-done; status != 401 {
		t.Fatal("upload did not recheck run at commit", status)
	}
	files, err := user.AllAttachments(ctx, "", f.conversation.ID)
	if err != nil || len(files) != 5 {
		t.Fatal("failed upload published a file", files, err)
	}
	if status := f.e.code(f.token, http.MethodDelete, "/api/devices/"+f.d.ID, nil); status != http.StatusNoContent {
		t.Fatal("delete producing device", status)
	}
	file, err := user.GetAttachment(ctx, "", f.conversation.ID, firstOutput.ID)
	if err != nil || file.Source != "device" || file.DeviceID != "" || file.CreatedByRunID != one || file.CreatedByAgentID != f.agent {
		t.Fatal("run attribution after device deletion", file, err)
	}
	stream, err := user.DownloadAttachment(ctx, "", f.conversation.ID, firstOutput.ID)
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(stream)
	stream.Close()
	if err != nil || string(content) != "output" {
		t.Fatal("wrong pinned output after device deletion", string(content), err)
	}
	if status := f.e.code(f.token, http.MethodDelete, "/api/conversations/"+f.conversation.ID, nil); status != http.StatusNoContent {
		t.Fatal("delete conversation with run file outputs", status)
	}
	var remaining int64
	if err := f.e.st.DB.Model(&models.RunFileOutput{}).Where("run_id IN ?", []string{one, two}).Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatal("run file outputs remained after conversation deletion", remaining, err)
	}
}

func TestOnlyUserReadsOutputsAfterTerminalResult(t *testing.T) {
	for _, status := range []string{"completed", "failed", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			fixture := attachmentEnv(t, 4096, 16384)
			ctx := context.Background()
			_, err := fixture.e.st.ConversationService.SendMessage(ctx, fixture.u, fixture.conversation.ID, "output", []string{fixture.agent}, nil, nil, "")
			if err != nil {
				t.Fatal(err)
			}
			message, err := fixture.e.st.RunService.DispatchMessage(ctx, fixture.d)
			if err != nil {
				t.Fatal(err)
			}
			run := uuid.NewString()
			send := func(seq int64, event any) {
				data, _ := json.Marshal(event)
				err := fixture.e.st.ConversationService.ReportClientEvent(ctx, fixture.d.ID, protocol.ClientEvent{AccessToken: message.Access.Token, ConversationID: fixture.conversation.ID, SessionID: "native", AgentID: fixture.agent, AgentVersionID: message.AgentVersionID, Revision: "test", MessageID: message.MessageID, Seq: seq, Event: data})
				if err != nil {
					t.Fatal(err)
				}
			}
			send(1, map[string]any{"type": "accepted", "run_id": run, "input_id": "one", "text": "output"})
			client := sdk.New(fixture.e.ts.URL, message.Access.Token)
			client.RunID = run
			if _, err := client.UploadAttachment(ctx, "", fixture.conversation.ID, "output.txt", strings.NewReader("bytes")); err != nil {
				t.Fatal(err)
			}
			send(2, map[string]any{"type": "result", "run_id": run, "status": status, "input_ids": []string{"one"}, "output": "done", "error": ""})
			if _, err := client.AllRunAttachments(ctx, "", fixture.conversation.ID, run); !sdk.IsStatus(err, 403) {
				t.Fatal("terminal credential stayed usable", err)
			}
			files, err := sdk.New(fixture.e.ts.URL, fixture.token).AllRunAttachments(ctx, "", fixture.conversation.ID, run)
			if err != nil || len(files) != 1 {
				t.Fatal("terminal output unreadable", files, err)
			}
		})
	}
}
