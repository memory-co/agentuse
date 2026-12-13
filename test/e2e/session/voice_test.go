package session

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/test/e2e/e2eutil"
)

// Requires built frontend assets, a signed-in Codex, aiortc, Playwright,
// Chromium and espeak-ng. Only the device process gets CODEX_HOME.
func TestRealVoiceRelay(t *testing.T) {
	e2eutil.Skip(t)
	if os.Getenv("AGENTUSE_REAL_VOICE") != "1" {
		t.Skip("requires real Codex Realtime")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	server := e2eutil.StartServer(t, e2eutil.Binary(t, "agentuse-server"), t.TempDir())
	cli := e2eutil.Binary(t, "agentuse")
	c := sdk.New(server.URL, server.AdminToken)
	user := "voice-test"
	u, err := c.CreateUser(ctx, sdk.CreateUserRequest{ID: user, Name: user, Email: user + "@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	cfg := filepath.Join(home, "endpoints.yaml")
	d, err := c.CreateDevice(ctx, user, "Voice device")
	if err != nil {
		t.Fatal(err)
	}
	codex, err := exec.LookPath("codex")
	if err != nil {
		t.Fatal(err)
	}
	writeAdapterConfig(t, cfg, map[string]any{"harnesses": map[string]any{"codex": map[string]any{"command": codex}}})
	original, _ := os.UserHomeDir()
	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" {
		codexHome = filepath.Join(original, ".codex")
	}
	env := nativeHarnessEnv(home, cfg, "CODEX_HOME="+codexHome, "PYTHONUSERBASE="+filepath.Join(original, ".local"))
	// Count device WebSocket upgrades independently of the browser.
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	var upgrades atomic.Int64
	counted := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			upgrades.Add(1)
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(counted.Close)
	cmd := exec.Command(cli, "register", "-server", counted.URL, "-server-pin", d.SetupServerPin, "-config", cfg)
	cmd.Stdin = strings.NewReader(d.SetupToken)
	cmd.Env = env
	e2eutil.MustRun(t, cmd)
	cmd = exec.Command(cli, "daemon", "-config", cfg)
	cmd.Env = env
	e2eutil.Start(t, cmd)
	waitOnline(t, c, user, d.ID, 1)
	runtime := sdk.AgentRuntime{DeviceID: d.ID, Harness: "codex"}
	_, err = c.CreateAgent(ctx, user, sdk.CreateAgentRequest{ID: "voice", AgentConfig: sdk.AgentConfig{Name: "Voice", Manager: runtime, Executors: []sdk.AgentRuntime{runtime}}})
	if err != nil {
		t.Fatal(err)
	}
	created, err := c.CreateConversation(ctx, user, sdk.CreateConversationRequest{Prompt: "Say READY only, no tools.", ToAgentIDs: []string{"voice"}})
	if err != nil {
		t.Fatal(err)
	}
	id := created.Conversation.ID
	first := lastResult(t, wait(t, c, user, id))
	if !first.OK {
		t.Fatal(first)
	}
	before := upgrades.Load()
	if before == 0 {
		t.Fatal("device did not connect")
	}
	browser := exec.CommandContext(ctx, "python3", "voice_browser.py", server.URL, id)
	browser.Stdin = strings.NewReader(u.OneTimePassword)
	out, err := browser.CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.SendMessage(ctx, user, id, sdk.MessageRequest{Prompt: "Respond with TEXT_OK only, no tools.", ToAgentIDs: []string{"voice"}})
	if err != nil {
		t.Fatal(err)
	}
	detail := wait(t, c, user, id)
	if len(detail.Runs) != 3 || len(detail.RunInputs) != 3 {
		t.Fatalf("expected one voice task between two text turns, got %d runs and %d inputs", len(detail.Runs), len(detail.RunInputs))
	}
	speech := map[string]bool{}
	seen := map[string]bool{}
	tasks := 0
	for _, msg := range detail.Messages {
		if msg.Source == "voice_task" {
			tasks++
		}
		if msg.Source != "voice" {
			continue
		}
		key := msg.VoiceCallID + "/" + msg.VoiceItemID
		if msg.VoiceCallID == "" || msg.VoiceItemID == "" || seen[key] || len(msg.ToAgentIDs) > 0 {
			t.Fatal("invalid voice message", msg.ID)
		}
		seen[key] = true
		speech[msg.AuthorRole] = true
	}
	if !speech["user"] || !speech["agent"] || tasks != 1 {
		t.Fatal("missing voice history or unexpected handoff count", speech, tasks)
	}
	for _, run := range detail.Runs {
		if run.Status != "completed" || run.SessionID != first.SessionID {
			t.Fatal(run.ID, run.Status)
		}
	}
	for _, event := range detail.Events {
		if strings.Contains(string(event.Payload), "voice.audio") {
			t.Fatal("audio in persisted event")
		}
	}
	if n := upgrades.Load() - before; n != 0 {
		t.Fatalf("%d additional device WebSockets", n)
	}
	last := lastResult(t, detail)
	if !last.OK || last.SessionID != first.SessionID || !strings.Contains(last.Output, "TEXT_OK") {
		t.Fatal(last)
	}
}
