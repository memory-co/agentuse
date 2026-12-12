package test

import (
	"context"
	"errors"
	"testing"
	"time"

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
	for _, req := range []agentuse.DevicePortRequest{{Port: -1}, {Port: 0}, {Port: 65536}, {Port: 80, Access: []agentuse.AccessGrant{{Role: "public"}}}, {Port: 80, Name: "a\nb"}} {
		if _, err := ds.ChangePort(ctx, alice, d.ID, "", &req); err == nil {
			t.Fatalf("invalid port accepted: %+v", req)
		}
	}
	req := agentuse.DevicePortRequest{Port: 65535, Name: " Demo "}
	p, err := ds.ChangePort(ctx, alice, d.ID, "", &req)
	if err != nil || p.Name != "Demo" || !p.Enabled || p.Shared {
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
	req.Access = []agentuse.AccessGrant{{Subject: agentuse.AccessSubject{Kind: "NamespaceMembers"}, Role: "user"}}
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

func TestPortExpiryAndAudit(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	alice, _, _, _ := s.UserService.CreateUser(ctx, "", "alice", "alice@example.test", agentuse.RoleUser)
	bob, _, _, _ := s.UserService.CreateUser(ctx, "", "bob", "bob@example.test", agentuse.RoleAdmin)
	d := registered(t, s, alice, "ttl")
	ds := s.DeviceService
	now := time.Now()
	ds.Now = func() time.Time { return now }
	req := agentuse.DevicePortRequest{Port: 3000, Access: []agentuse.AccessGrant{{Subject: agentuse.AccessSubject{Kind: "NamespaceMembers"}, Role: "user"}}}
	p, err := ds.ChangePort(ctx, alice, d.ID, "", &req)
	if err != nil || p.ExpiresAt != now.Unix()+3600 {
		t.Fatal(p, err)
	}
	if err := ds.RecordPortPreview(ctx, bob, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.PortHistory(ctx, bob, d.ID); err == nil {
		t.Fatal("admin read owner's history")
	}
	now = now.Add(30 * time.Minute)
	req.Name = "rename"
	if edited, err := ds.ChangePort(ctx, alice, d.ID, p.ID, &req); err != nil || edited.ExpiresAt != p.ExpiresAt {
		t.Fatal(edited, err)
	}
	now = now.Add(30 * time.Minute)
	if rows, err := ds.EnabledPorts(ctx, d.ID); err != nil || len(rows) > 0 {
		t.Fatal(rows, err)
	}
	if rows, err := ds.VisiblePorts(ctx, bob, d.ID); err != nil || len(rows) > 0 {
		t.Fatal(rows, err)
	}
	if err := ds.RecordPortPreview(ctx, alice, p.ID); err == nil {
		t.Fatal("expired preview")
	}
	for i := 0; i < 2; i++ {
		if err := ds.ExpirePorts(ctx); err != nil {
			t.Fatal(err)
		}
	}
	events, err := ds.PortHistory(ctx, alice, d.ID)
	if err != nil || len(events) != 4 || events[0].Action != "expire" || events[0].ActorType != "system" || events[2].Action != "preview" || events[2].UserID != bob.ID || events[3].ActorType != "human" {
		t.Fatal(events, err)
	}
	on, zero := true, 0
	req.Enabled, req.TTLMinutes = &on, &zero
	if _, err := ds.ChangePort(ctx, alice, d.ID, p.ID, &req); err != nil {
		t.Fatal(err)
	}
	now = now.Add(365 * 24 * time.Hour)
	if err := ds.ExpirePorts(ctx); err != nil {
		t.Fatal(err)
	}
	if rows, err := ds.EnabledPorts(ctx, d.ID); err != nil || len(rows) != 1 || rows[0].ExpiresAt != 0 {
		t.Fatal(rows, err)
	}
}
