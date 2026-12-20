package node

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/operation"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"github.com/memory-co/agentuse/server/internal/service/provider"
)

func TestManagedCloudNode(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	check(os.WriteFile(filepath.Join(dir, "gcloud"), []byte(`#!/bin/sh
set -eu
case "$*" in
 *"projects describe project"*) echo '{"projectId":"project"}';;
 *"run services list"*) if [ -f "$0.state" ]; then cat "$0.state"; else echo '[]'; fi;;
 *"run deploy "*)
  labels=${*##*--labels=agentuse=}
  key=${labels%,revision=*}
  rev=${labels##*revision=}
  printf '[{"metadata":{"name":"%s","labels":{"agentuse":"%s","revision":"%s"}},"status":{"conditions":[{"type":"Ready","status":"True"}]}}]' "$key" "$key" "$rev" >"$0.state"
  echo "$rev" >>"$0.rollouts";;
 *"run services delete "*) rm "$0.state";;
 *) exit 1;;
esac
`), 0700))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("AGENTUSE_PROVIDER_AMBIENT", "default/gcp/project")
	db, err := database.Open(":memory:")
	check(err)
	defer db.Close()
	ctx, u := t.Context(), sdk.User{ID: "admin", Role: sdk.RoleAdmin}
	ops := &operation.Service{Now: time.Now}
	providers := &provider.Service{DB: db, Operations: ops, Now: time.Now}
	s := Service{DB: db, Providers: providers, Operations: ops, Now: time.Now, Clients: &fakeRuntime{}, Permissions: &permission.Service{}}
	input := provider.Input{Spec: provider.Spec{Type: "gcp", Account: "project", AuthType: "ambient", Config: provider.Config{Manage: true, Options: map[string]string{"serviceAccount": "app@example.com"}}}}
	_, err = providers.Save(ctx, u, "team", input, true, 0)
	check(err)
	sp := rt.Spec{Provider: "gcp", Region: "us-central1", Type: "container", ProviderRef: "team", Management: "managed", Apps: []rt.Container{{Name: "app", Image: "registry/web"}}}
	meta := &database.ResourceWrite{Name: "demo"}
	if s.Save(ctx, u, "", sp, meta, "") == nil {
		t.Fatal("Cloud Run needs a TCP port")
	}
	sp.Apps[0].Ports = []rt.Port{{Name: "http", Port: 8080}}
	check(s.Save(ctx, u, "", sp, meta, ""))
	node, err := s.Get(ctx, u, "demo")
	check(err)
	for _, action := range []string{"create", "renew", "restart", "stop", "delete"} {
		if action != "create" {
			_, err = s.Action(ctx, u, "demo", node.ID, action, action, nil)
			check(err)
		}
		check(s.process(ctx, node.ID))
		got, err := s.Get(ctx, u, "demo")
		if action == "delete" {
			if !errors.Is(err, database.ErrNotFound) {
				t.Fatal("not removed", err)
			}
			break
		}
		check(err)
		if action == "stop" {
			if got.Phase != "Stopped" {
				t.Fatal(got.Status)
			}
		} else if got.Phase != "Running" || got.Status.Report.ExternalID == "" {
			t.Fatal(action, got.Status)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "gcloud.rollouts"))
	check(err)
	if string(data) != "1\n2\n" {
		t.Fatalf("unexpected rollouts %q", data)
	}
}
