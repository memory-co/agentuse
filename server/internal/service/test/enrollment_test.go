package test

import (
	"errors"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestNodeEnrollment(t *testing.T) {
	s := newService(t)
	ctx := t.Context()
	u, _, _, err := s.UserService.CreateUser(ctx, "", "alice", "alice@example.test", sdk.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	create := func(ns, target string) sdk.Device {
		t.Helper()
		d, err := s.ClientService.CreateConfiguredDevice(workspace.WithID(ctx, ns), u.ID, sdk.CreateDeviceRequest{Name: "host", TargetNodeID: target})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	enroll := func(d sdk.Device, ns, sn string, want error) sdk.Device {
		t.Helper()
		key, e := securews.ImportDeviceKey(d.SetupToken)
		if e != nil {
			t.Fatal(e)
		}
		policy := securews.Policy{ServerNonce: "enroll"}
		proof, e := key.EnrollmentProof(policy, "host", securews.Enrollment{SN: sn, Namespace: ns})
		if e != nil {
			t.Fatal(e)
		}
		got, e := s.ClientService.Enroll(ctx, policy, proof)
		if !errors.Is(e, want) {
			t.Fatalf("enrollment %s: %v want %v", ns, e, want)
		}
		if e == nil && (got.ID != d.ID || got.SN != sn || got.WorkspaceID != ns) {
			t.Fatalf("unexpected registration %+v", got)
		}
		return got
	}
	count := func(m any, ns string, want int64) {
		t.Helper()
		var got int64
		if e := s.DB.Model(m).Where("namespace=?", ns).Count(&got).Error; e != nil || got != want {
			t.Fatalf("%T %s: %d want %d err=%v", m, ns, got, want, e)
		}
	}
	const sn = "machine-host-1"
	d := create("default", "")
	count(&models.Node{}, "default", 0)
	count(&models.NodePending{}, "default", 1)
	enroll(d, "wrong", sn, securews.ErrCredential)
	enroll(d, "default", sn, nil)
	enroll(d, "default", sn, nil)
	count(&models.NodePending{}, "default", 0)
	count(&models.NodeClosure{}, "default", 1)
	other := create("other", "")
	enroll(other, "other", sn, nil)
	count(&models.Node{}, "other", 1)
	dup := create("default", "")
	enroll(dup, "default", sn, database.ErrResourceConflict)
	count(&models.NodePending{}, "default", 1)
	count(&models.Node{}, "default", 1)
	reset, err := s.ClientService.ResetDeviceSetup(ctx, u, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.NodeService.Link(ctx, u, "host", reset.ID, false); !errors.Is(err, database.ErrResourceConflict) {
		t.Fatalf("reset target could be changed: %v", err)
	}
	enroll(reset, "default", "machine-wrong", database.ErrResourceConflict)
	enroll(reset, "default", sn, nil)
	count(&models.Node{}, "default", 1)
	if err = s.ClientService.DeleteDevice(ctx, u, d.ID); err != nil {
		t.Fatal(err)
	}
	enroll(dup, "default", sn, database.ErrResourceConflict)
	replacement := create("default", sn)
	enroll(replacement, "default", sn, nil)
	count(&models.NodeClosure{}, "default", 1)
	now := s.Now()
	s.Now = func() time.Time { return now.Add(24 * time.Hour) }
	enroll(dup, "default", "machine-expired", securews.ErrCredential)
	count(&models.Node{}, "default", 1)
}
