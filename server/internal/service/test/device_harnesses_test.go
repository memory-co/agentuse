package test

import (
	"context"
	"testing"
	"time"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	clientservice "github.com/memory-co/agentuse/server/internal/service/client"
)

func TestHarnessIdentitiesComeOnlyFromDeviceReports(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	hs, err := s.ClientService.ListHarnesses(ctx, agentuse.User{})
	if err != nil || len(hs) != 0 {
		t.Fatal("server seeded native adapters", hs, err)
	}
	u, _, _, _ := s.UserService.CreateUser(ctx, "u", "user", "user@example.test", agentuse.RoleUser)
	d := registered(t, s, u, "device", "anything-local")
	if _, err = s.ClientService.DeviceConnected(ctx, d, []clientservice.ReportedHarness{{Name: "another-adapter", Version: "v42", Revision: "local-revision"}}); err != nil {
		t.Fatal(err)
	}
	hs, err = s.ClientService.ListHarnesses(ctx, u)
	if err != nil || len(hs) != 1 || hs[0].Name != "another-adapter" {
		t.Fatal(hs, err)
	}
	got, _ := s.ClientService.GetDevice(ctx, u, d.ID)
	found := false
	for _, h := range got.Harnesses {
		if h.Harness == "another-adapter" {
			found = h.HarnessRevision == "local-revision"
		}
	}
	if !found {
		t.Fatal("client revision was lost", got)
	}
}

func TestRuntimeModelsSurviveReconnectAndOffline(t *testing.T) {
	s := newService(t)
	ctx := t.Context()
	u, _, _, _ := s.UserService.CreateUser(ctx, "u", "user", "user@example.test", agentuse.RoleUser)
	d := registered(t, s, u, "device", "codex")
	report := func(catalog *agentuse.RuntimeModels) {
		t.Helper()
		if _, err := s.ClientService.DeviceConnected(ctx, d, []clientservice.ReportedHarness{{Name: "codex", Catalog: catalog}}); err != nil {
			t.Fatal(err)
		}
	}
	id := "provider/fast"
	report(&agentuse.RuntimeModels{Models: []agentuse.RuntimeModel{{ID: id, Name: "Fast"}}, DefaultModel: &id})
	report(nil)
	if err := s.ClientService.DeviceDisconnected(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	devices, err := s.ClientService.ListRuntimeDevices(ctx, u)
	if err != nil || len(devices) != 1 || devices[0].Status != "offline" || len(devices[0].Harnesses) != 1 {
		t.Fatal(devices, err)
	}
	h := devices[0].Harnesses[0]
	if len(h.Models) != 1 || h.Models[0].ID != id || h.DefaultModel == nil || *h.DefaultModel != id {
		t.Fatal(h)
	}
	report(&agentuse.RuntimeModels{Models: []agentuse.RuntimeModel{}})
	devices, err = s.ClientService.ListRuntimeDevices(ctx, u)
	if err != nil || len(devices) != 1 || len(devices[0].Harnesses) != 1 {
		t.Fatal(devices, err)
	}
	h = devices[0].Harnesses[0]
	if h.Models == nil || len(h.Models) != 0 || h.DefaultModel != nil {
		t.Fatal("explicit empty catalog was ignored", h)
	}
}

func TestHarnessQuotaSnapshots(t *testing.T) {
	s := newService(t)
	ctx := t.Context()
	u, _, _, _ := s.UserService.CreateUser(ctx, "u", "user", "user@example.test", agentuse.RoleUser)
	d := registered(t, s, u, "device", "codex")
	report := func(now int64, usage *agentuse.HarnessUsage) agentuse.DeviceHarness {
		t.Helper()
		s.ClientService.Now = func() time.Time { return time.Unix(now, 0) }
		if _, err := s.ClientService.DeviceConnected(ctx, d, []clientservice.ReportedHarness{{Name: "codex", Usage: usage}}); err != nil {
			t.Fatal(err)
		}
		device, err := s.ClientService.GetDevice(ctx, u, d.ID)
		if err != nil || len(device.Harnesses) != 1 {
			t.Fatal(device, err)
		}
		return device.Harnesses[0]
	}
	if h := report(1, nil); h.Usage != nil || h.UsageUpdatedAt != 0 {
		t.Fatal("missing quotas should be omitted", h)
	}
	p := 63.25
	snapshot := &agentuse.HarnessUsage{Limits: []agentuse.HarnessLimit{{Group: "group", Name: "90m", RemainingPercent: &p, ResetsAt: "2030-01-01T00:00:00Z"}}}
	report(2, snapshot)
	report(3, snapshot)
	report(4, nil)
	h := report(5, &agentuse.HarnessUsage{Limits: []agentuse.HarnessLimit{{Name: "broken"}}})
	if h.UsageUpdatedAt != 3 || h.Usage == nil || len(h.Usage.Limits) != 1 || *h.Usage.Limits[0].RemainingPercent != p || h.Usage.Limits[0].ResetsAt != snapshot.Limits[0].ResetsAt {
		t.Fatal("last successful snapshot lost", h)
	}
	h = report(6, &agentuse.HarnessUsage{Limits: []agentuse.HarnessLimit{}})
	if h.UsageUpdatedAt != 6 || h.Usage == nil || h.Usage.Limits == nil || len(h.Usage.Limits) != 0 {
		t.Fatal("explicit empty quotas should clear previous data", h)
	}
}
