package session

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/test/e2e/e2eutil"
)

type imageContextProof struct {
	Context struct {
		RunID          string `json:"run_id"`
		SessionID      string `json:"session_id"`
		ConversationID string `json:"conversation_id"`
		Status         string `json:"status"`
	} `json:"context"`
	Attachments struct {
		Attachments []struct {
			ID string `json:"id"`
		} `json:"attachments"`
	} `json:"attachments"`
	File struct {
		LocalPath string `json:"local_path"`
		MIMEType  string `json:"mime_type"`
	} `json:"file"`
	Uploaded struct {
		ID             string `json:"id"`
		RunID          string `json:"run_id"`
		ConversationID string `json:"conversation_id"`
		Direction      string `json:"direction"`
		DownloadPath   string `json:"download_path"`
	} `json:"uploaded"`
	Outputs struct {
		Attachments []struct {
			ID        string `json:"id"`
			Direction string `json:"direction"`
		} `json:"attachments"`
	} `json:"outputs"`

	SHA256 string `json:"sha256"`
}

func TestRunContextImagesAndHumanEntry(t *testing.T) {
	e2eutil.Skip(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	srv := e2eutil.StartServer(t, e2eutil.Binary(t, "agentuse-server"), t.TempDir())
	cli, fake := e2eutil.Binary(t, "agentuse"), e2eutil.Binary(t, "fakeharness")
	c := sdk.New(srv.URL, srv.AdminToken)
	home := t.TempDir()
	config := filepath.Join(home, ".agentuse", "endpoints.yaml")
	os.MkdirAll(filepath.Dir(config), 0700)
	writeAdapterConfig(t, config, map[string]any{"harnesses": map[string]any{"fake": map[string]any{"command": fake}, "codex": map[string]any{"command": fake}, "claude": map[string]any{"command": fake}}})
	user := "context-user"
	e2eutil.MustCreateUser(t, ctx, c, user)
	device, err := c.CreateDevice(ctx, user, "context machine")
	if err != nil {
		t.Fatal(err)
	}
	publishTestHarnesses(t, config, c)
	register := exec.Command(cli, "register", "--server", srv.URL, "--server-pin", device.SetupServerPin, "--config", config)
	register.Stdin = strings.NewReader(device.SetupToken)
	register.Env = e2eutil.Env(home)
	e2eutil.MustRun(t, register)
	daemon := exec.Command(cli, "daemon", "--config", config)
	daemon.Env = nativeHarnessEnv(home, config, "AGENTUSE_UI_ADDR=")
	e2eutil.Start(t, daemon)
	waitOnline(t, c, user, device.ID, 3)
	for _, name := range []string{"fake", "codex", "claude"} {
		if _, err = c.SetDeviceHarness(ctx, user, device.ID, name, true); err != nil {
			t.Fatal(err)
		}
		if _, err = c.CreateAgent(ctx, user, sdk.CreateAgentRequest{ID: "image-" + name, AgentConfig: sdk.AgentConfig{Name: "Image " + name, Manager: sdk.AgentRuntime{Harness: name, DeviceID: device.ID}, Executors: []sdk.AgentRuntime{{Harness: name, DeviceID: device.ID}}}}); err != nil {
			t.Fatal(err)
		}
	}
	image, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Wl6FZkAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(image)
	parsed, _ := url.Parse(srv.URL)
	ep := "http---" + strings.ReplaceAll(parsed.Host, ":", "%3A")
	for _, h := range []string{"fake", "codex", "claude"} {
		t.Run(h, func(t *testing.T) {
			created, err := c.CreateConversation(ctx, user, sdk.CreateConversationRequest{})
			if err != nil {
				t.Fatal(err)
			}
			conversation := created.Conversation.ID
			attachment, err := c.UploadAttachment(ctx, user, conversation, "截图.png", bytes.NewReader(image))
			if err != nil {
				t.Fatal(err)
			}
			prompt := "context-image"
			if h == "fake" {
				prompt = "context-image-hold"
			}
			first, err := c.SendMessage(ctx, user, conversation, sdk.MessageRequest{Prompt: prompt, ToAgentIDs: []string{"image-" + h}, AttachmentIDs: []string{attachment.ID}})
			if err != nil {
				t.Fatal(err)
			}
			var run sdk.Run
			e2eutil.WaitFor(t, 10*time.Second, "context image accepted", func() bool {
				detail, err := c.GetConversation(ctx, user, conversation)
				if err != nil || len(detail.Runs) == 0 {
					return false
				}
				run = detail.Runs[0]
				return run.ID != ""
			})
			workspace := filepath.Join(home, ".agentuse", "workspace", ep, conversation, "workspace")
			if h == "fake" {
				if _, err = os.Stat(filepath.Join(workspace, filepath.FromSlash(attachment.RelativePath))); !os.IsNotExist(err) {
					t.Fatal("Client downloaded before context read", err)
				}
				future, err := c.UploadAttachment(ctx, user, conversation, "later.png", bytes.NewReader(image))
				if err != nil {
					t.Fatal(err)
				}
				if _, err = c.SendMessage(ctx, user, conversation, sdk.MessageRequest{Prompt: "context-image", ToAgentIDs: []string{"image-fake"}, AttachmentIDs: []string{future.ID}}); err != nil {
					t.Fatal(err)
				}
				e2eutil.WaitFor(t, 10*time.Second, "queued run accepted", func() bool {
					detail, err := c.GetConversation(ctx, user, conversation)
					return err == nil && len(detail.Runs) == 2
				})
				if err = os.WriteFile(filepath.Join(workspace, "future-file-path"), []byte(future.RelativePath), 0600); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(workspace, "context-release"), []byte("go"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			finished, err := c.WaitMessageRuns(ctx, user, conversation, first.Message.ID, 20*time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range finished.Runs {
				if r.ID == run.ID {
					run = r
				}
			}
			var proof imageContextProof
			if run.Status != "completed" || json.Unmarshal([]byte(run.Output), &proof) != nil {
				t.Fatal("context command failed", run.Status, run.Error, run.Output)
			}
			if proof.Context.RunID != run.ID || proof.Context.SessionID == conversation || proof.Context.ConversationID != conversation {
				t.Fatal("incorrect context binding", run.Output)
			}
			expectedFiles := 1
			if h == "fake" {
				expectedFiles = 2
			}
			foundInput := false
			for _, file := range proof.Attachments.Attachments {
				if file.ID == attachment.ID {
					foundInput = true
				}
			}
			if len(proof.Attachments.Attachments) != expectedFiles || !foundInput || proof.File.MIMEType != "image/png" || proof.SHA256 != hex.EncodeToString(digest[:]) || proof.File.LocalPath != filepath.Join(workspace, filepath.FromSlash(attachment.RelativePath)) {
				t.Fatal("incorrect image snapshot", run.Output)
			}
			if proof.Uploaded.RunID != run.ID || proof.Uploaded.ConversationID != conversation || proof.Uploaded.Direction != "output" || len(proof.Outputs.Attachments) != expectedFiles+1 {
				t.Fatal("run output binding failed", run.Output)
			}
			output, err := c.GetAttachment(ctx, user, conversation, proof.Uploaded.ID)
			if err != nil || output.CreatedByRunID != run.ID || output.CreatedByAgentID != "image-"+h || output.Source != "device" || !strings.HasPrefix(output.RelativePath, "reports/") {
				t.Fatal("Server omitted output attribution", output, err)
			}
			download, err := c.DownloadAttachment(ctx, user, conversation, proof.Uploaded.ID)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(download)
			download.Close()
			if err != nil || string(body) != "image sha256: "+proof.SHA256 {
				t.Fatal("Server user could not read output", string(body), err)
			}

			path := filepath.Join(home, ".agentuse", "workspace", ep, conversation, "sessions", proof.Context.SessionID, "context.json")
			inspect := exec.Command(cli, "context", "--path", path, "--run", run.ID, "status")
			inspect.Env = e2eutil.Env(home)
			var selected struct {
				RunID string `json:"run_id"`
			}
			if err = json.Unmarshal([]byte(e2eutil.MustRun(t, inspect)), &selected); err != nil || selected.RunID != run.ID {
				t.Fatal("human context selection failed", selected, err)
			}
			// Status remains local, while terminal context credentials cannot fetch new bytes.
			if err = os.Remove(proof.File.LocalPath); err != nil {
				t.Fatal(err)
			}
			fetch := exec.Command(cli, "context", "--path", path, "--run", run.ID, "attachment", "download", attachment.RelativePath)
			fetch.Env = e2eutil.Env(home)
			fetch.Dir = t.TempDir()
			if output, e := fetch.CombinedOutput(); e == nil || !strings.Contains(string(output), "403") {
				t.Fatal("terminal context retained download access", string(output), e)
			}

			shell := filepath.Join(t.TempDir(), "shell")
			if err = os.WriteFile(shell, []byte("#!/bin/sh\ncontext status\n"), 0700); err != nil {
				t.Fatal(err)
			}
			enter := exec.Command(cli, "context", "enter", "--path", path, "--run", run.ID)
			enter.Env = e2eutil.Env(home, "SHELL="+shell, "AGENTUSE_CONTEXT=/other/context.json", "AGENTUSE_CONTEXT_RUN=other", "AGENTUSE_RUN=other")
			if err = json.Unmarshal([]byte(e2eutil.MustRun(t, enter)), &selected); err != nil || selected.RunID != run.ID {
				t.Fatal("entered shell lost run binding", selected, err)
			}
			old := exec.Command(cli, "attachment", "help")
			old.Env = e2eutil.Env(home)
			if err = old.Run(); err == nil {
				t.Fatal("old attachment management alias retained")
			}
		})
	}
}

func TestRunContextPage(t *testing.T) {
	e2eutil.Skip(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	srv := e2eutil.StartServer(t, e2eutil.Binary(t, "agentuse-server"), t.TempDir())
	c := sdk.New(srv.URL, srv.AdminToken)
	user := "page-author"
	e2eutil.MustCreateUser(t, ctx, c, user)
	device := runDaemonForMulti(t, c, user, t.TempDir(), e2eutil.Binary(t, "agentuse"), e2eutil.Binary(t, "fakeharness"), true)
	runtime := sdk.AgentRuntime{Harness: "claude", DeviceID: device.ID}
	agent, err := c.CreateAgent(ctx, user, sdk.CreateAgentRequest{ID: "chart", AgentConfig: sdk.AgentConfig{Name: "Chart", Manager: runtime, Executors: []sdk.AgentRuntime{runtime}}})
	if err != nil {
		t.Fatal(err)
	}
	created, err := c.CreateConversation(ctx, user, sdk.CreateConversationRequest{Prompt: "context-page", ToAgentIDs: []string{agent.ID}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := c.WaitMessageRuns(ctx, user, created.Conversation.ID, created.Message.ID, 50*time.Millisecond)
	if err != nil || len(result.Runs) != 1 {
		t.Fatal(err, result)
	}
	run := result.Runs[0]
	if !strings.Contains(run.Output, "/default/pages/report") {
		t.Fatalf("context page failed: %s %s", run.Status, run.Output)
	}
	pages, err := c.ListPages(ctx)
	if err != nil || len(pages) != 1 || pages[0].ConversationID != created.Conversation.ID || pages[0].RunID != run.ID || pages[0].Published != 2 || pages[0].Shared || pages[0].Owner != user || pages[0].AccessRole == "owner" {
		t.Fatal(pages, err)
	}
	var owned sdk.Page
	if err := c.Request(ctx, user, "GET", "/api/pages/report", nil, &owned); err != nil || owned.AccessRole != "owner" || owned.Shared {
		t.Fatal(owned, err)
	}
}
