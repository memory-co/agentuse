package test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/memory-co/agentuse/internal/securews"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	clientservice "github.com/memory-co/agentuse/server/internal/service/client"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

func TestDeviceSetup(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	alice, _, _, _ := s.UserService.CreateUser(ctx, "", "alice", "alice@example.test", agentuse.RoleUser)
	bob, _, _, _ := s.UserService.CreateUser(ctx, "", "bob", "bob@example.test", agentuse.RoleUser)

	d, err := s.ClientService.CreateDevice(ctx, alice.ID, "  ")
	if err != nil || d.Status != agentuse.DevicePending || d.SetupToken == "" || d.Name != "" {
		t.Fatalf("create: %v %+v", err, d)
	}
	unknown, _, err := securews.GenerateDeviceKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := enrollDevice(t, s, unknown, "h"); !errors.Is(err, database.ErrNotFound) {
		t.Fatalf("unknown key: %v", err)
	}

	credentials, err := securews.ImportDeviceKey(d.SetupToken)
	if err != nil {
		t.Fatal(err)
	}
	policy := securews.Policy{ServerNonce: "test"}
	proof, err := credentials.Proof(policy)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ClientService.Authenticate(ctx, policy, proof); !errors.Is(err, database.ErrNotFound) {
		t.Fatalf("pending registration could authenticate: %v", err)
	}

	// 没起名字：用主机名;主机名也没有就用 id
	reg, err := enrollDevice(t, s, d.SetupToken, "")
	if err != nil || reg.Name != reg.SN || reg.Status != agentuse.DeviceOffline {
		t.Fatalf("register: %v %+v", err, reg)
	}
	if _, err := enrollDevice(t, s, d.SetupToken, "h"); err != nil {
		t.Fatal("key could not be imported again", err)
	}
	got, peer, err := s.ClientService.Authenticate(ctx, policy, proof)
	if err != nil || got.ID != d.ID || got.SetupToken != "" {
		t.Fatal("wrong registration", err)
	}
	if err = s.ClientService.CheckPeer(ctx, peer); err != nil {
		t.Fatal(err)
	}
	// 重置：新安装令牌，旧密钥失效;别人重置不了
	if _, err := s.ClientService.ResetDeviceSetup(ctx, bob, d.ID); !errors.Is(err, database.ErrNotFound) {
		t.Fatalf("bob reset: %v", err)
	}
	reset, err := s.ClientService.ResetDeviceSetup(ctx, alice, d.ID)
	if err != nil || reset.Status != agentuse.DevicePending || reset.SetupToken == "" || reset.SetupToken == d.SetupToken {
		t.Fatalf("reset: %v %+v", err, reset)
	}
	if err := s.ClientService.CheckPeer(ctx, peer); err == nil {
		t.Fatal("old connection remained valid")
	}
	if _, _, err := s.ClientService.Authenticate(ctx, policy, proof); err == nil {
		t.Fatal("old key should be invalid after reset")
	}
	if _, err := s.ClientService.DeviceConnected(ctx, got, nil); !errors.Is(err, database.ErrNotFound) {
		t.Fatalf("old heartbeat could reactivate a reset registration: %v", err)
	}
	if again, err := enrollDevice(t, s, reset.SetupToken, "other-host", reg.SN); err != nil || again.Name != reg.SN || again.Hostname != "other-host" {
		t.Fatalf("re-register keeps name: %v %+v", err, again)
	}
	credentials, err = securews.ImportDeviceKey(reset.SetupToken)
	if err != nil {
		t.Fatal(err)
	}
	proof, err = credentials.Proof(policy)
	if err != nil {
		t.Fatal(err)
	}
	_, next, err := s.ClientService.Authenticate(ctx, policy, proof)
	if err != nil || next.PublicKeyHash == "" || next.PublicKeyHash == peer.PublicKeyHash {
		t.Fatal("expected a new public key", err)
	}
	if err := s.ClientService.CheckPeer(ctx, peer); err == nil {
		t.Fatal("old peer valid after re-enrollment")
	}
	if err := s.ClientService.DeleteDevice(ctx, alice, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.ClientService.CheckPeer(ctx, next); err == nil {
		t.Fatal("deleted registration remained valid")
	}
	if _, _, err := s.ClientService.Authenticate(ctx, policy, proof); err == nil {
		t.Fatal("deleted key could authenticate")
	}
}

func TestDeviceStatus(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	alice, _, _, _ := s.UserService.CreateUser(ctx, "", "alice", "alice@example.test", agentuse.RoleUser)
	bob, _, _, _ := s.UserService.CreateUser(ctx, "", "bob", "bob@example.test", agentuse.RoleUser)
	root, _, _, _ := s.UserService.CreateUser(ctx, "", "root", "root@example.test", agentuse.RoleAdmin)
	d := registered(t, s, alice, "laptop", "claude", "codex")
	b := registered(t, s, bob, "bob-pc")

	got, err := s.ClientService.GetDevice(ctx, alice, d.ID)
	if err != nil || got.Status != agentuse.DeviceOnline || got.LastSeenAt == nil || len(got.Harnesses) != 2 {
		t.Fatalf("online: %v %+v", err, got)
	}
	if h := got.Harnesses[0]; h.Harness != "claude" || !h.Available || h.Scope != agentuse.HarnessPrivate || h.UserID != alice.ID {
		t.Fatalf("reported harness: %+v", h)
	}
	if _, err := s.ClientService.GetDevice(ctx, bob, d.ID); !errors.Is(err, database.ErrNotFound) {
		t.Fatalf("bob sees alice's device: %v", err)
	}
	if _, err := s.ClientService.GetDevice(ctx, root, d.ID); err != nil {
		t.Fatalf("admin sees all: %v", err)
	}
	if l, _ := s.ClientService.ListDevices(ctx, alice); len(l) != 1 || len(l[0].Harnesses) != 2 {
		t.Fatalf("alice list: %+v", l)
	}
	if l, _ := s.ClientService.ListDevices(ctx, root); len(l) != 2 || l[1].ID != b.ID || len(l[1].Harnesses) != 0 {
		t.Fatalf("admin list: %+v", l)
	}

	// 仅登记人可以共享已上报的执行器。
	if err := s.ClientService.SetDeviceHarnessScope(ctx, bob, d.ID, "claude", agentuse.HarnessNamespace); !errors.Is(err, database.ErrNotFound) {
		t.Fatalf("bob shares: %v", err)
	}
	if err := s.ClientService.SetDeviceHarnessScope(ctx, alice, d.ID, "ghost", agentuse.HarnessNamespace); !errors.Is(err, database.ErrNotFound) {
		t.Fatalf("unreported harness: %v", err)
	}
	if err := s.ClientService.SetDeviceHarnessScope(ctx, root, d.ID, "codex", agentuse.HarnessNamespace); !errors.Is(err, database.ErrNotFound) {
		t.Fatal("admin shared another member's runtime", err)
	}
	if err := s.ClientService.SetDeviceHarnessScope(ctx, alice, d.ID, "codex", agentuse.HarnessNamespace); err != nil {
		t.Fatal(err)
	}
	// 重连少报了 claude:标不可用，保留 codex 的共享权限
	s.ClientService.DeviceConnected(ctx, d, []clientservice.ReportedHarness{{Name: "codex", Version: "2"}})
	got, _ = s.ClientService.GetDevice(ctx, alice, d.ID)
	if got.Harnesses[0].Available || !got.Harnesses[1].Available || got.Harnesses[1].Scope != agentuse.HarnessNamespace || got.Harnesses[1].Version != "2" {
		t.Fatalf("after reconnect: %+v", got.Harnesses)
	}

	seen := *got.LastSeenAt
	if err := s.ClientService.TouchDevice(ctx, d.ID, &agentuse.DeviceMetrics{SampledAt: 12345}); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.ClientService.GetDevice(ctx, alice, d.ID); *got.LastSeenAt <= seen {
		t.Fatal("touch should bump last_seen_at")
	}
	s.ClientService.DeviceDisconnected(ctx, d.ID)
	if got, _ = s.ClientService.GetDevice(ctx, alice, d.ID); got.Status != agentuse.DeviceOffline || got.Metrics == nil || got.Metrics.SampledAt != 12345 {
		t.Fatalf("disconnected: %+v", got)
	}
	// pending 的不会被断线改成 offline
	p, _ := s.ClientService.CreateDevice(ctx, alice.ID, "new")
	s.ClientService.DeviceDisconnected(ctx, p.ID)
	if got, _ = s.ClientService.GetDevice(ctx, alice, p.ID); got.Status != agentuse.DevicePending {
		t.Fatalf("pending after disconnect: %+v", got)
	}

	s.ClientService.DeviceConnected(ctx, d, nil)
	s.ClientService.MarkAllDevicesOffline(ctx)
	all, _ := s.ClientService.ListDevices(ctx, root)
	for _, d := range all {
		if d.Status == agentuse.DeviceOnline {
			t.Fatalf("still online after MarkAllDevicesOffline: %+v", d)
		}
	}
}

func TestDeviceReportsKeepScopeAndCapabilities(t *testing.T) {
	s, u, d, a := runFixture(t)
	ctx := context.Background()
	report := []clientservice.ReportedHarness{{Name: a.Manager.Harness, Version: "2", Revision: "package-v2", Capabilities: []string{"file.read", "file.write", "file.read"}}}
	if _, err := s.ClientService.DeviceConnected(ctx, d, report); err != nil {
		t.Fatal(err)
	}
	current, err := s.ClientService.GetDevice(ctx, u, d.ID)
	if err != nil || len(current.Harnesses) != 1 {
		t.Fatal(current, err)
	}
	h := current.Harnesses[0]
	if h.Scope != agentuse.HarnessPrivate || !h.Available || h.HarnessRevision != "package-v2" || len(h.Capabilities) != 2 {
		t.Fatal("report lost user settings or metadata", h)
	}
	if err = s.ClientService.SetDeviceHarnessScope(ctx, u, d.ID, a.Manager.Harness, agentuse.HarnessNamespace); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClientService.DeviceConnected(ctx, d, report); err != nil {
		t.Fatal(err)
	}
	current, err = s.ClientService.GetDevice(ctx, u, d.ID)
	if err != nil || current.Harnesses[0].Scope != agentuse.HarnessNamespace {
		t.Fatal("reconnect lost namespace grant", current, err)
	}
}

func TestDeviceHarnessGrantsFollowInstallation(t *testing.T) {
	s, u, d, a := runFixture(t)
	ctx := t.Context()
	name := a.Manager.Harness
	second := registered(t, s, u, "second", name)
	for _, device := range []agentuse.Device{d, second} {
		if err := s.ClientService.SetDeviceHarnessScope(ctx, u, device.ID, name, agentuse.HarnessNamespace); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want int64) {
		t.Helper()
		var count int64
		if err := s.DB.Model(&models.ResourcePermission{}).Where("resource_type=? AND subject_type=? AND role=?", permission.DeviceHarness, permission.Namespace, permission.Use).Count(&count).Error; err != nil || count != want {
			t.Fatal("installation grants", count, err)
		}
	}
	check(2)
	if _, err := s.ClientService.ResetDeviceSetup(ctx, u, d.ID); err != nil {
		t.Fatal(err)
	}
	check(1)
	if err := s.ClientService.CheckRuntime(ctx, s.DB, u.ID, d.ID, name); !errors.Is(err, clientservice.ErrRuntimeUnavailable) {
		t.Fatal("reset left runtime available", err)
	}
	if err := s.ClientService.CheckRuntime(ctx, s.DB, u.ID, second.ID, name); err != nil {
		t.Fatal(err)
	}
	if err := s.ClientService.DeleteDevice(ctx, u, second.ID); err != nil {
		t.Fatal(err)
	}
	check(0)
}

func TestDeviceDeletionPreservesActualRunsAndFixedVersions(t *testing.T) {
	s, u, d, a := runFixture(t)
	ctx := context.Background()
	live, _, err := s.ConversationService.CreateConversation(ctx, u, "", "", "live", []string{a.ID}, nil, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	delivery, err := s.RunService.DispatchMessage(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	run := uuid.NewString()
	reportNative(t, s, d, delivery, "native", 1, acceptedEvent(run, "one", "live"))
	sent, _, err := s.ConversationService.CreateConversation(ctx, u, "", "", "uncertain", []string{a.ID}, nil, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.RunService.DispatchMessage(ctx, d); err != nil {
		t.Fatal(err)
	}
	pending, _, err := s.ConversationService.CreateConversation(ctx, u, "", "", "pending", []string{a.ID}, nil, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ClientService.DeleteDevice(ctx, u, d.ID); err != nil {
		t.Fatal(err)
	}
	actual, err := s.RunService.GetRun(ctx, u, live.ID, run)
	if err != nil || actual.Status != "running" || actual.ResultMessageID != nil {
		t.Fatal("device deletion invented a native result", actual, err)
	}
	for id, want := range map[string]string{sent.ID: "unknown", pending.ID: "rejected"} {
		detail, err := s.ConversationService.ReadConversation(ctx, u, id)
		if err != nil || len(detail.RunInputs) != 0 || len(detail.Messages) != 1 || detail.Messages[0].AgentErrors[a.ID].Error == "" || detail.Messages[0].AgentErrors[a.ID].Uncertain != (want == "unknown") {
			t.Fatal(id, detail, err)
		}
	}
	version, err := s.AgentService.GetAgentVersion(ctx, u, a.ID, a.CurrentVersionID)
	if err != nil || version.Manager.DeviceID != d.ID {
		t.Fatal("historical device binding was changed", version, err)
	}
}

func TestNodeCapabilitySnapshot(t *testing.T) {
	s := newService(t)
	ctx := t.Context()
	u, _, _, _ := s.UserService.CreateUser(ctx, "", "owner", "owner@example.test", agentuse.RoleUser)
	d := registered(t, s, u, "snapshot")
	check := func(want ...string) {
		t.Helper()
		got, err := s.ClientService.GetDevice(ctx, u, d.ID)
		if err != nil || !slices.Equal(got.Capabilities, want) {
			t.Fatal(got.Capabilities, err)
		}
	}
	report := func(names ...string) {
		t.Helper()
		if _, err := s.ClientService.DeviceConnected(ctx, d, nil, names); err != nil {
			t.Fatal(err)
		}
	}
	report("node-docker", "client-upgrade", "node-docker")
	if err := s.ClientService.UpdateNetwork(ctx, d); err != nil {
		t.Fatal(err)
	}
	check("client-upgrade", "node-docker")
	report("node-podman")
	check("node-podman")
	report()
	check()
	report("node-docker")
	var n models.Node
	if err := s.DB.Take(&n, "client_id=?", d.ID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClientService.ResetDeviceSetup(ctx, u, d.ID); err != nil {
		t.Fatal(err)
	}
	var cleared models.Node
	if err := s.DB.Take(&cleared, "namespace=? AND id=?", n.Namespace, n.ID).Error; err != nil || cleared.Capabilities != "[]" {
		t.Fatal(cleared.Capabilities, err)
	}
}
