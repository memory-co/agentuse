package test

import (
	"context"
	"errors"
	"testing"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
)

func TestDevicePorts(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	alice, _, _, _ := s.UserService.CreateUser(ctx, "", "alice", "alice@example.test", agentuse.RoleUser)
	bob, _, _, _ := s.UserService.CreateUser(ctx, "", "bob", "bob@example.test", agentuse.RoleAdmin)
	d := registered(t, s, alice, "device")
	ds := s.DeviceService
	for _, req := range []agentuse.DevicePortRequest{{Port: -1}, {Port: 0}, {Port: 65536}, {Port: 80, Visibility: "public"}, {Port: 80, Name: "a\nb"}} {
		if _, err := ds.ChangePort(ctx, alice, d.ID, "", &req); err == nil {
			t.Fatalf("invalid port accepted: %+v", req)
		}
	}
	req := agentuse.DevicePortRequest{Port: 65535, Name: " Demo "}
	p, err := ds.ChangePort(ctx, alice, d.ID, "", &req)
	if err != nil || p.Name != "Demo" || !p.Enabled || p.Visibility != "private" {
		t.Fatal("create", p, err)
	}
	if _, err := ds.ChangePort(ctx, alice, d.ID, "", &req); err == nil {
		t.Fatal("duplicate target accepted")
	}
	if _, err := ds.ChangePort(ctx, bob, d.ID, p.ID, nil); !errors.Is(err, database.ErrNotFound) {
		t.Fatal("admin edited private port", err)
	}
	if _, err := ds.ChangePort(workspace.WithID(ctx, "other"), alice, d.ID, p.ID, &req); !errors.Is(err, database.ErrNotFound) {
		t.Fatal("cross-workspace port", err)
	}
	off := false
	req.Enabled = &off
	req.Visibility = "workspace"
	if _, err := ds.ChangePort(ctx, alice, d.ID, p.ID, &req); err != nil {
		t.Fatal(err)
	}
	if ports, err := ds.VisiblePorts(ctx, bob, d.ID); err != nil || len(ports) != 0 {
		t.Fatal("disabled port exposed", err)
	}
	if ports, err := ds.EnabledPorts(ctx, d.ID); err != nil || len(ports) != 0 {
		t.Fatal("disabled port distributed", err)
	}
	for i := 1; i < protocol.MaxDevicePorts; i++ {
		if _, err := ds.ChangePort(ctx, alice, d.ID, "", &agentuse.DevicePortRequest{Port: i}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ds.ChangePort(ctx, alice, d.ID, "", &agentuse.DevicePortRequest{Port: 8000}); err == nil {
		t.Fatal("capacity check missing")
	}
	if _, err := ds.ResetDeviceSetup(ctx, alice, d.ID); err != nil {
		t.Fatal(err)
	}
	if ports, err := ds.VisiblePorts(ctx, alice, d.ID); err != nil || len(ports) != 0 {
		t.Fatal("device reset retained ports", err)
	}
	if _, err := ds.ChangePort(ctx, alice, d.ID, "", &agentuse.DevicePortRequest{Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := ds.DeleteDevice(ctx, alice, d.ID); err != nil {
		t.Fatal(err)
	}
	if ports, err := ds.EnabledPorts(ctx, d.ID); err != nil || len(ports) != 0 {
		t.Fatal("deleted device retained ports", err)
	}
}
