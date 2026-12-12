package session

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/test/e2e/e2eutil"
)

func versionZIP(t *testing.T, body string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, _ := z.Create("SKILL.md")
	fmt.Fprint(f, "---\nname: review\ndescription: Version integration test\n---\n"+body)
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func TestAgentAssetVersionsThroughClientInit(t *testing.T) {
	e2eutil.Skip(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	srv := e2eutil.StartServer(t, e2eutil.Binary(t, "agentuse-server"), t.TempDir())
	c := agentuse.New(srv.URL, srv.AdminToken)
	cli := e2eutil.Binary(t, "agentuse")
	user := "version-user"
	e2eutil.MustCreateUser(t, ctx, c, user)
	home := t.TempDir()
	backendSource, e := os.ReadFile("../../../harnessctl/tests/fake_backend.py")
	if e != nil {
		t.Fatal(e)
	}
	backend := filepath.Join(home, "codex")
	if e = os.WriteFile(backend, backendSource, 0700); e != nil {
		t.Fatal(e)
	}
	d, e := c.CreateDevice(ctx, user, "versions")
	if e != nil {
		t.Fatal(e)
	}
	cfg := filepath.Join(home, ".agentuse", "endpoints.yaml")
	os.MkdirAll(filepath.Dir(cfg), 0700)
	writeAdapterConfig(t, cfg, map[string]any{"harnesses": map[string]any{"codex": map[string]any{"command": backend}, "claude": map[string]any{"disabled": true}}})
	publishTestHarnesses(t, cfg, c)
	cmd := exec.Command(cli, "register", "-server", srv.URL, "-server-pin", d.SetupServerPin, "-config", cfg)
	cmd.Stdin = strings.NewReader(d.SetupToken)
	cmd.Env = nativeHarnessEnv(home, cfg)
	e2eutil.MustRun(t, cmd)
	cmd = exec.Command(cli, "daemon", "-config", cfg)
	cmd.Env = nativeHarnessEnv(home, cfg)
	e2eutil.Start(t, cmd)
	waitOnline(t, c, user, d.ID, 1)
	if _, e = c.SetDeviceHarness(ctx, user, d.ID, "codex", true); e != nil {
		t.Fatal(e)
	}
	skill, e := c.PublishAsset(ctx, user, "", 0, agentuse.AssetUpload{Kind: "skill", Filename: "skill.zip"}, bytes.NewReader(versionZIP(t, "skill-one")))
	if e != nil {
		t.Fatal(e)
	}
	doc, e := c.PublishAsset(ctx, user, "", 0, agentuse.AssetUpload{Kind: "file", Filename: "guide.txt"}, strings.NewReader("pinned guide"))
	if e != nil {
		t.Fatal(e)
	}
	a, e := c.CreateAgent(ctx, user, agentuse.CreateAgentRequest{ID: "version-agent", AgentConfig: agentuse.AgentConfig{Name: "Version Agent", Instructions: "Agent one", Assets: []agentuse.AssetRef{{AssetID: skill.ID, AssetVersion: skill.CurrentVersion}, {AssetID: doc.ID, AssetVersion: 1}}, Manager: agentuse.AgentRuntime{DeviceID: d.ID, Harness: "codex", Model: "test-model"}, Executors: []agentuse.AgentRuntime{{DeviceID: d.ID, Harness: "codex", Model: "test-model"}}}})
	if e != nil {
		t.Fatal(e)
	}
	created, e := c.CreateConversation(ctx, user, agentuse.CreateConversationRequest{Prompt: "hello", ToAgentIDs: []string{a.ID}})
	if e != nil {
		t.Fatal(e)
	}
	id := created.Conversation.ID
	first := wait(t, c, user, id)
	if len(first.Runs) != 1 || first.Runs[0].AgentVersionID != a.CurrentVersionID || first.Runs[0].Status != "completed" {
		t.Fatal(first.Runs)
	}
	firstSession := first.Runs[0].SessionID
	paths, e := filepath.Glob(filepath.Join(home, ".agentuse", "workspace", "*", id, "workspace", ".agentuse-assets", doc.ID, "1", "guide.txt"))
	if e != nil || len(paths) != 1 {
		t.Fatal("missing bound asset", paths, e)
	}
	if data, e := os.ReadFile(paths[0]); e != nil || string(data) != "pinned guide" {
		t.Fatal("incorrect bound file", e)
	}
	if _, err := c.SendMessage(ctx, user, id, agentuse.MessageRequest{Prompt: "shared-note-between-turns"}); err != nil {
		t.Fatal(err)
	}
	acceptedText := func(detail *agentuse.ConversationDetail, runID string) string {
		t.Helper()
		for _, event := range detail.Events {
			if event.Kind == "accepted" && event.RunID == runID {
				var body struct {
					Text string `json:"text"`
				}
				if err := json.Unmarshal(event.Payload, &body); err != nil {
					t.Fatal(err)
				}
				return body.Text
			}
		}
		t.Fatal("accepted event missing")
		return ""
	}
	newer, e := c.PublishAsset(ctx, user, skill.ID, skill.CurrentVersion, agentuse.AssetUpload{Kind: "skill", Filename: "skill.zip"}, bytes.NewReader(versionZIP(t, "skill-two")))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.SendMessage(ctx, user, id, agentuse.MessageRequest{Prompt: "again", ToAgentIDs: []string{a.ID}}); e != nil {
		t.Fatal(e)
	}
	second := wait(t, c, user, id)
	if len(second.Runs) != 2 {
		t.Fatal(second.Runs)
	}
	for _, r := range second.Runs {
		if r.SessionID != firstSession || r.AgentVersionID != a.CurrentVersionID {
			t.Fatal("skill publication changed agent binding", r)
		}
	}
	for _, run := range second.Runs {
		if run.ID != first.Runs[0].ID {
			text := acceptedText(second, run.ID)
			if !strings.Contains(text, "complete_messages") || !strings.Contains(text, "shared-note-between-turns") || strings.Contains(text, "hello") || strings.Count(text, "again") != 1 {
				t.Fatalf("incorrect continuation context: %s", text)
			}
		}
	}
	v, e := c.PublishAgentVersion(ctx, user, a.ID, agentuse.PublishAgentVersionRequest{BaseVersionID: a.CurrentVersionID, AgentConfig: agentuse.AgentConfig{Name: a.Name, Instructions: "Agent two", Assets: []agentuse.AssetRef{{AssetID: skill.ID, AssetVersion: newer.CurrentVersion}}, Manager: agentuse.AgentRuntime{DeviceID: d.ID, Harness: "codex", Model: "test-model"}, Executors: []agentuse.AgentRuntime{{DeviceID: d.ID, Harness: "codex", Model: "test-model"}}}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.SendMessage(ctx, user, id, agentuse.MessageRequest{Prompt: "continue after publish", ToAgentIDs: []string{a.ID}}); e != nil {
		t.Fatal(e)
	}
	third := wait(t, c, user, id)
	if len(third.Runs) != 3 {
		t.Fatal(third.Runs)
	}
	for _, run := range third.Runs {
		if run.AgentVersionID != a.CurrentVersionID || run.SessionID != firstSession {
			t.Fatal("existing conversation changed its binding", run)
		}
	}
	fresh, e := c.CreateConversation(ctx, user, agentuse.CreateConversationRequest{Prompt: "new version", ToAgentIDs: []string{a.ID}})
	if e != nil {
		t.Fatal(e)
	}
	fourth := wait(t, c, user, fresh.Conversation.ID)
	if len(fourth.Runs) != 1 || fourth.Runs[0].AgentVersionID != v.ID || fourth.Runs[0].SessionID == firstSession || fourth.Runs[0].Status != "completed" {
		t.Fatal("new conversation did not use the latest version", fourth.Runs)
	}
	session2 := fourth.Runs[0].SessionID
	last := fourth.Messages[len(fourth.Messages)-1]
	if last.AuthorAgentVersionID != v.ID {
		t.Fatal("reply lost author version", last)
	}
	for sid, want := range map[string]string{firstSession: "Agent one", session2: "Agent two"} {
		conversation := id
		if sid == session2 {
			conversation = fresh.Conversation.ID
		}
		roots, e := filepath.Glob(filepath.Join(home, ".agentuse", "workspace", "*", conversation, "sessions", sid, "events.jsonl.d", "resources"))
		if e != nil || len(roots) != 1 {
			t.Fatal(roots, e)
		}
		data, e := os.ReadFile(filepath.Join(roots[0], "agents.md"))
		if e != nil || !strings.HasPrefix(string(data), want+"\n") || !strings.Contains(string(data), "context attachment download PATH") {
			t.Fatal(string(data), e)
		}
		data, e = os.ReadFile(filepath.Join(roots[0], "skills", "review", "SKILL.md"))
		suffix := "skill-one"
		if sid == session2 {
			suffix = "skill-two"
		}
		if e != nil || !strings.Contains(string(data), suffix) {
			t.Fatal(string(data), e)
		}
	}
	workspace, e := filepath.Glob(filepath.Join(home, ".agentuse", "workspace", "*", id, "workspace", "AGENTS.md"))
	if e != nil || len(workspace) != 0 {
		t.Fatal("resources polluted workspace", workspace, e)
	}
}
