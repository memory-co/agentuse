package install

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/test/e2e/e2eutil"
)

func TestServerSecuritySurvivesFreshLocalDirectory(t *testing.T) {
	e2eutil.Skip(t)
	bin := e2eutil.Binary(t, "agentuse-server")
	firstDir := t.TempDir()
	dbPath := filepath.Join(firstDir, "server.db")
	first := e2eutil.StartServer(t, bin, firstDir)
	session := activateAdmin(t, first.URL, adminActivation(t, first.Proc.Output()), "a persistent administrator password")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	admin := sdk.New(first.URL, first.AdminToken)
	device, err := admin.CreateDevice(ctx, "", "Persistent worker")
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := securews.ImportDeviceKey(device.SetupToken)
	if err != nil {
		t.Fatal(err)
	}
	enrollment, policy, err := securews.ConnectForEnrollment(ctx, first.URL, device.SetupServerPin, credentials)
	if err != nil {
		t.Fatal(err)
	}
	defer enrollment.Close()
	proof, err := credentials.EnrollmentProof(policy, "persistent-worker")
	if err != nil {
		t.Fatal(err)
	}
	if err := enrollment.Write(ctx, proof); err != nil {
		t.Fatal(err)
	}
	var enrolled securews.AuthResult
	if err := enrollment.Read(ctx, &enrolled); err != nil || enrolled.Type != "enrolled" {
		t.Fatal("device enrollment failed", err)
	}
	enrollment.Close()
	if _, err := credentials.SetCertificate(enrolled.Certificate, time.Now()); err != nil {
		t.Fatal(err)
	}
	channel, _, err := securews.Authenticate(ctx, first.URL, credentials)
	if err != nil {
		t.Fatal(err)
	}
	defer channel.Close()
	if err := channel.Write(ctx, protocol.Message{Type: protocol.TypeHeartbeat, ID: "first", FreeSessions: 1, Harnesses: []protocol.Harness{{Name: "claude"}}}); err != nil {
		t.Fatal(err)
	}
	var ack protocol.Message
	if err := channel.Read(ctx, &ack); err != nil || ack.Status != protocol.AckOK {
		t.Fatal("heartbeat failed", err)
	}
	if _, err := admin.SetDeviceHarness(ctx, "", device.ID, "claude", true); err != nil {
		t.Fatal(err)
	}
	agent, err := admin.CreateAgent(ctx, "", sdk.CreateAgentRequest{AgentConfig: sdk.AgentConfig{Name: "Persistent Agent", Manager: sdk.AgentRuntime{DeviceID: device.ID, Harness: "claude"}, Executors: []sdk.AgentRuntime{{DeviceID: device.ID, Harness: "claude"}}}})
	if err != nil {
		t.Fatal(err)
	}
	conversation, err := admin.CreateConversation(ctx, "", sdk.CreateConversationRequest{Prompt: "Keep the execution ticket", ToAgentIDs: []string{agent.ID}})
	if err != nil {
		t.Fatal(err)
	}
	var delivery protocol.Message
	if err := channel.Read(ctx, &delivery); err != nil || delivery.Delivery == nil || delivery.Delivery.Access == nil {
		t.Fatal("expected execution credentials before restart", err)
	}
	channel.Close()
	first.Proc.Stop()

	secondDir := t.TempDir()
	cmd := exec.Command(bin, "start", "--addr", "127.0.0.1:0", "--db", dbPath)
	cmd.Env = e2eutil.Env(secondDir)
	restarted := e2eutil.Start(t, cmd)
	var address string
	e2eutil.WaitFor(t, 10*time.Second, "Server starts with only the old database", func() bool {
		match := serverAddressPattern.FindStringSubmatch(restarted.Output())
		if match == nil {
			return false
		}
		address = match[1]
		return true
	})
	clientChannel, auth, err := securews.Authenticate(ctx, address, credentials)
	if err != nil || auth.Type != "authenticated" || auth.DeviceID != device.ID {
		t.Fatal("the original device credentials must authenticate after restart", err)
	}
	defer clientChannel.Close()
	ticketClient := sdk.New(address, delivery.Delivery.Access.Token)
	if _, err = ticketClient.GetConversation(ctx, "", conversation.Conversation.ID); err != nil {
		t.Fatal("the original execution ticket must validate after restart", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/api/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(session)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatal("the original browser session must validate after restart", resp.StatusCode)
	}
	for _, name := range []string{"settings.yaml", "security"} {
		if _, err := os.Stat(filepath.Join(secondDir, ".agentuse", name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("startup should not create local security material at %s: %v", name, err)
		}
	}
}
