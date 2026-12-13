package test

import (
	"context"
	"testing"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	deviceservice "github.com/memory-co/agentuse/server/internal/service/device"
)

func TestHarnessIdentitiesComeOnlyFromDeviceReports(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	hs, err := s.DeviceService.ListHarnesses(ctx, agentuse.User{})
	if err != nil || len(hs) != 0 {
		t.Fatal("server seeded native adapters", hs, err)
	}
	u, _, _, _ := s.UserService.CreateUser(ctx, "u", "user", "user@example.test", agentuse.RoleUser)
	d := registered(t, s, u, "device", "anything-local")
	if _, err = s.DeviceService.DeviceConnected(ctx, d, []deviceservice.ReportedHarness{{Name: "another-adapter", Version: "v42", Revision: "local-revision"}}); err != nil {
		t.Fatal(err)
	}
	hs, err = s.DeviceService.ListHarnesses(ctx, u)
	if err != nil || len(hs) != 1 || hs[0].Name != "another-adapter" {
		t.Fatal(hs, err)
	}
	got, _ := s.DeviceService.GetDevice(ctx, u, d.ID)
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
		if _, err := s.DeviceService.DeviceConnected(ctx, d, []deviceservice.ReportedHarness{{Name: "codex", Catalog: catalog}}); err != nil {
			t.Fatal(err)
		}
	}
	id := "provider/fast"
	report(&agentuse.RuntimeModels{Models: []agentuse.RuntimeModel{{ID: id, Name: "Fast"}}, DefaultModel: &id})
	report(nil)
	if err := s.DeviceService.DeviceDisconnected(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	devices, err := s.DeviceService.ListRuntimeDevices(ctx, u)
	if err != nil || len(devices) != 1 || devices[0].Status != "offline" || len(devices[0].Harnesses) != 1 {
		t.Fatal(devices, err)
	}
	h := devices[0].Harnesses[0]
	if len(h.Models) != 1 || h.Models[0].ID != id || h.DefaultModel == nil || *h.DefaultModel != id {
		t.Fatal(h)
	}
	report(&agentuse.RuntimeModels{Models: []agentuse.RuntimeModel{}})
	devices, err = s.DeviceService.ListRuntimeDevices(ctx, u)
	if err != nil || len(devices) != 1 || len(devices[0].Harnesses) != 1 {
		t.Fatal(devices, err)
	}
	h = devices[0].Harnesses[0]
	if h.Models == nil || len(h.Models) != 0 || h.DefaultModel != nil {
		t.Fatal("explicit empty catalog was ignored", h)
	}
}
