package node

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/access"
	rt "github.com/memory-co/agentuse/internal/noderuntime"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/operation"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

type fakeRuntime struct {
	calls   []rt.Command
	offline bool
}

func (d *fakeRuntime) ExecuteNode(_ context.Context, id string, c rt.Command) (rt.Report, error) {
	if d.offline || id != "device" {
		return rt.Report{}, ErrOffline
	}
	d.calls = append(d.calls, c)
	if c.Action == "start" || c.Action == "renew" {
		return rt.Report{Phase: "Running"}, nil
	}
	return rt.Report{Phase: "Stopped"}, nil
}

func (d *fakeRuntime) SetPendingCategory(*gorm.DB, string, string, string) error { return nil }

func (d *fakeRuntime) UnlinkNode(context.Context, *gorm.DB, string) error { return nil }

func (d *fakeRuntime) LinkNode(context.Context, *gorm.DB, string, string, string, bool) error {
	return nil
}

func TestManagedNode(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	clock := time.Now()
	now := func() time.Time { return clock }
	r := new(fakeRuntime)
	s := Service{DB: db, Clients: r, Driver: r, Now: now, Operations: &operation.Service{Now: now}, Permissions: &permission.Service{}}
	ctx, u := t.Context(), sdk.User{ID: "u"}
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(s.Save(ctx, u, "", rt.Spec{Type: "machine", Provider: "manual"}, &database.ResourceWrite{Name: "worker"}, ""))
	root, err := s.Get(ctx, u, "worker")
	check(err)
	check(db.Connection().Model(&root).Updates(map[string]any{"client_id": "device", "client_public_key_hash": "key", "client_status": "online", "schedulable": true}).Error)
	sp := rt.Spec{Type: "container", Provider: "docker", Management: "managed", ParentRef: "worker", DeletionPolicy: "cascade", Apps: []rt.Container{{Name: "app", Image: "alpine"}}}
	sp.Apps[0].Ports = []rt.Port{{Name: "web", Port: 8080}}
	if s.Save(ctx, u, "", sp, &database.ResourceWrite{Name: "task"}, "") == nil {
		t.Fatal("missing device opt-in")
	}
	check(db.Connection().Model(&root).Update("capabilities", models.JSON(`["node-docker"]`)).Error)
	check(s.Save(ctx, u, "", sp, &database.ResourceWrite{Name: "task"}, ""))
	task, err := s.Get(ctx, u, "task")
	check(err)
	check(s.process(ctx, task.ID))
	if len(r.calls) != 1 || r.calls[0].Revision != 1 || r.calls[0].ExpiresAt != clock.Unix()+7200 {
		t.Fatal(r.calls)
	}
	ttl := 1
	id, err := s.Action(ctx, u, "task", task.ID, "renew", "abc", &ttl)
	check(err)
	check(s.process(ctx, task.ID))
	again, err := s.Action(ctx, u, "task", task.ID, "renew", "abc", &ttl)
	check(err)
	if id != again || r.calls[1].Revision != 1 {
		t.Fatal("duplicate renewal or new runtime")
	}
	_, err = s.Action(ctx, u, "task", task.ID, "restart", "restart", nil)
	check(err)
	check(s.process(ctx, task.ID))
	task, err = s.Get(ctx, u, "task")
	check(err)
	statuses, err := s.Statuses(ctx, u, []models.Node{task})
	check(err)
	ports := statuses[task.ID]["ports"].([]models.NodePort)
	if len(ports) != 1 || ports[0].Name != "web" || ports[0].Protocol != "TCP" || !ports[0].Ready || ports[0].ContainerName != "app" {
		t.Fatal("declared ports", ports)
	}
	if task.Status.RuntimeRevision != 2 || r.calls[len(r.calls)-1].Revision != 2 || statuses[task.ID]["runtimeRevision"] != int64(2) {
		t.Fatal("revision mismatch", task.Status, r.calls, statuses)
	}
	clock = clock.Add(time.Minute)
	check(s.process(ctx, task.ID))
	task, err = s.Get(ctx, u, "task")
	check(err)
	if task.Phase != "Stopped" || task.ExpiresAt != nil {
		t.Fatal("expiry failed")
	}
	var expiry models.Operation
	check(db.Connection().Where("action=?", "expire").Take(&expiry).Error)
	if expiry.ActorType != "system" || expiry.Status != "succeeded" {
		t.Fatal(expiry)
	}
	r.offline = true
	_, err = s.Action(ctx, u, "task", task.ID, "start", "retry", nil)
	check(err)
	check(s.process(ctx, task.ID))
	clock = clock.Add(2 * time.Minute)
	check(s.process(ctx, task.ID))
	r.offline = false
	clock = clock.Add(20 * time.Second)
	check(s.process(ctx, task.ID))
	if last := r.calls[len(r.calls)-1]; last.Action != "stop" || last.Revision != 3 {
		t.Fatal("expired start replayed")
	}
	_, err = s.Action(ctx, u, "worker", root.ID, "delete", "remove", nil)
	check(err)
	check(s.process(ctx, root.ID))
	if _, err := s.Get(ctx, u, "worker"); err != nil {
		t.Fatal("parent removed before child")
	}
	check(s.process(ctx, task.ID))
	check(s.process(ctx, root.ID))
	if _, err := s.Get(ctx, u, "worker"); !errors.Is(err, database.ErrNotFound) {
		t.Fatal(err)
	}
	var count int64
	check(db.Connection().Model(&models.NodeClosure{}).Count(&count).Error)
	if count != 0 {
		t.Fatal("orphan paths")
	}
	check(db.Connection().Model(&models.NodePort{}).Count(&count).Error)
	if count != 0 {
		t.Fatal("orphan ports")
	}
}

type runTicket struct{ access.Principal }

func (r *runTicket) AccessForRequestIn(context.Context, *gorm.DB, string) (access.Principal, error) {
	return r.Principal, nil
}

func TestNodeAgentAttribution(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	u := sdk.User{ID: "alice"}
	ticket := &runTicket{access.Principal{RunID: "run", DeviceID: "device", DeviceUserID: u.ID, UserID: u.ID, Claims: access.Claims{WorkspaceID: "default", ConversationID: "child", AgentID: "assistant"}}}
	s := Service{DB: db, Now: time.Now, Operations: &operation.Service{Now: time.Now, Runs: ticket}, Permissions: &permission.Service{}}
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(s.Save(ctx, u, "", rt.Spec{Type: "machine", Provider: "manual"}, &database.ResourceWrite{Name: "worker"}, ""))
	host, err := s.Get(ctx, u, "worker")
	check(err)
	parent, manager := "root", "manager"
	check(db.Connection().Create(&models.Conversation{ID: "child", Namespace: "default", UserID: u.ID, Mode: "single", ParentConversationID: &parent, ParentAgentID: &manager}).Error)
	check(db.Connection().Model(&host).Updates(map[string]any{"client_id": "other", "client_public_key_hash": "key", "client_status": "online", "schedulable": true}).Error)
	check(db.Connection().Model(&host).Update("capabilities", models.JSON(`["node-docker"]`)).Error)
	ctx = access.WithCredential(ctx, "ticket")
	sp := rt.Spec{Type: "container", Provider: "docker", Management: "managed", ParentRef: "worker", Apps: []rt.Container{{Name: "app", Image: "alpine"}}}
	save := func() error { return s.Save(ctx, u, "", sp, &database.ResourceWrite{Name: "new"}, "key") }
	if save() == nil {
		t.Fatal("agent crossed devices")
	}
	ticket.DeviceID = "other"
	zero := 0
	sp.TTLMinutes = &zero
	if save() == nil {
		t.Fatal("agent opened permanent workload")
	}
	sp.TTLMinutes = nil
	check(save())
	n, err := s.Get(ctx, u, "new")
	check(err)
	var op models.Operation
	check(db.Connection().Where("resource_id=?", n.ID).Take(&op).Error)
	if op.ActorType != "agent" || op.RunID != "run" || op.ExecutorConversationID != "child" || op.CoordinatorConversationID != "root" {
		t.Fatal(op)
	}
	ticket.Claims.ConversationID = "unrelated"
	check(db.Connection().Create(&models.Conversation{ID: "unrelated", Namespace: "default", UserID: u.ID, Mode: "single"}).Error)
	if _, err := s.Action(ctx, u, "new", n.ID, "stop", "stop-other", nil); !errors.Is(err, permission.ErrForbidden) {
		t.Fatal("unrelated conversation", err)
	}
}
