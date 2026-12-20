package controller

import (
	"os"
	"path/filepath"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/controller/kube"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/node"
)

func TestProviderManualInventory(t *testing.T) {
	f := attachmentEnv(t, 1<<20, 2<<20)
	_, admin := f.e.user("cloud-admin", sdk.RoleAdmin)
	_, member := f.e.user("cloud-user", sdk.RoleUser)
	root := kube.Prefix + "/namespaces/default/providers"
	path := root + "/team"
	driver := fakeAWS(t)
	t.Setenv("AGENTUSE_PROVIDER_KEY", "")
	var adapters struct{ Items []kube.Object }
	if code := f.e.req(admin, "GET", kube.Prefix+"/namespaces/default/provideradapters", nil, &adapters).StatusCode; code != 200 || len(adapters.Items) < 3 {
		t.Fatal(code, adapters)
	}
	var adapter kube.Object
	if code := f.e.req(admin, "GET", kube.Prefix+"/namespaces/default/provideradapters/aws", nil, &adapter).StatusCode; code != 200 || adapter.Spec["protocolVersion"] != "infra.agentuse.net/v1" || adapter.Status["available"] != true {
		t.Fatal(code, adapter)
	}
	if code := f.e.code(admin, "DELETE", kube.Prefix+"/namespaces/default/provideradapters/aws", nil); code != 405 {
		t.Fatal(code)
	}
	body := kube.Object{APIVersion: "agentuse.net/v1", Kind: "Provider", Meta: kube.Metadata{Name: "team"},
		Spec: kube.Map{"type": "aws", "authType": "access_key", "credentials": kube.Map{"accessKey": "example-key", "secretKey": "example-secret"}}}
	var saved kube.Object
	if code := f.e.req(admin, "POST", root, body, &saved).StatusCode; code != 201 || saved.Spec["account"] != "12345" {
		t.Fatal(code, saved)
	}
	if code := f.e.code(member, "GET", path+"/inventory", nil); code != 403 {
		t.Fatal(code)
	}
	read := func() node.Inventory {
		t.Helper()
		var inv node.Inventory
		if code := f.e.req(admin, "GET", path+"/inventory", nil, &inv).StatusCode; code != 200 {
			t.Fatal(code)
		}
		return inv
	}
	if inv := read(); inv.FetchedAt != 0 || len(inv.Items) != 0 {
		t.Fatal(inv)
	}
	refresh := func() {
		t.Helper()
		if code := f.e.code(admin, "POST", path+"/discover", kube.Map{}); code != 200 {
			t.Fatal(code)
		}
	}
	refresh()
	var row models.Provider
	if err := f.e.st.Database.Connection().Take(&row).Error; err != nil || row.Inventory == nil {
		t.Fatal("missing snapshot", err)
	}
	if err := os.WriteFile(driver+".disabled", nil, 0600); err != nil {
		t.Fatal(err)
	}
	inv := read()
	if len(inv.Items) != 2 || len(inv.Scopes) != 2 || inv.FetchedAt == 0 {
		t.Fatal(inv)
	}
	if code := f.e.code(admin, "POST", path+"/import", kube.Map{"ids": []string{inv.Items[0].SN, inv.Items[1].SN}}); code != 200 {
		t.Fatal(code)
	}
	if code := f.e.code(admin, "POST", path+"/discover", kube.Map{}); code == 200 {
		t.Fatal("refresh should fail")
	}
	if now := read(); len(now.Items) != 2 || !now.Items[0].Imported || !now.Items[1].Imported || now.FetchedAt != inv.FetchedAt {
		t.Fatal(now)
	}
	if err := os.Remove(driver + ".disabled"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(driver+".partial", nil, 0600); err != nil {
		t.Fatal(err)
	}
	refresh()
	if now := read(); len(now.Items) != 1 || now.Items[0].ID != "c-1" || !now.Scopes[1].Failed || now.Scopes[1].FetchedAt != inv.Scopes[1].FetchedAt {
		t.Fatal(now)
	}
	if code := f.e.req(admin, "GET", path, nil, &saved).StatusCode; code != 200 {
		t.Fatal(code)
	}
	saved.Spec["credentials"] = kube.Map{"accessKey": "new", "secretKey": "replacement"}
	if code := f.e.code(admin, "PUT", path, saved); code != 200 {
		t.Fatal(code)
	}
	if now := read(); len(now.Items) != 0 || now.FetchedAt != 0 {
		t.Fatal(now)
	}
}

// Exercise the embedded adapter and its CLI boundary, including credential
// rotation and partial scans, without contacting AWS.
func fakeAWS(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	driver := filepath.Join(dir, "aws")
	if err := os.WriteFile(driver, []byte(`#!/bin/sh
[ ! -e "$0.disabled" ] || exit 1
case "$AWS_SECRET_ACCESS_KEY" in example-secret|replacement) ;; *) exit 1;; esac
case "$*" in
 *get-caller-identity*) echo '{"Account":"12345"}';;
 *describe-regions*) echo '{"Regions":[{"RegionName":"us-east-1"}]}';;
 *describe-instances*)
  if [ -e "$0.partial" ]; then echo '{"Reservations":[]}'
  elif [ -e "$0.two" ]; then echo '{"Reservations":[{"Instances":[{"InstanceId":"i-1","State":{"Name":"running"}},{"InstanceId":"i-2","State":{"Name":"stopped"}}]}]}'
  else echo '{"Reservations":[{"Instances":[{"InstanceId":"i-1","State":{"Name":"running"}}]}]}'; fi;;
 *list-clusters*) [ ! -e "$0.partial" ] || exit 1; echo '{"clusterArns":["cluster"]}';;
 *list-tasks*) echo '{"taskArns":["c-1"]}';;
 *describe-tasks*) echo '{"tasks":[{"taskArn":"c-1","lastStatus":"STOPPED"}]}';;
 *) exit 1;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return driver
}

func TestLocalDockerProvider(t *testing.T) {
	f := attachmentEnv(t, 1<<20, 2<<20)
	_, admin := f.e.user("local-admin", sdk.RoleAdmin)
	_, member := f.e.user("local-member", sdk.RoleUser)
	root := kube.Prefix + "/namespaces/default/providers"
	path := root + "/dev"
	dir := t.TempDir()
	driver := filepath.Join(dir, "docker")
	const id = "1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef"
	if err := os.WriteFile(driver, []byte(`#!/bin/sh
set -eu
test "$1" = "--host=unix:///var/run/docker.sock"
test -z "${DOCKER_HOST:-}"
echo "$2" >> "$0.calls"
case "$2" in
 info) if test -e "$0.changed"; then echo '"other"'; else echo '"engine"'; fi;;
 container) test "$3" = ls; echo '{"id":"`+id+`","state":"exited","name":"demo","image":"demo:1"}';;
 *) exit 1;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_HOST", "tcp://invalid")
	t.Setenv("AGENTUSE_PROVIDER_AMBIENT", "other/local/docker")
	body := kube.Object{APIVersion: "agentuse.net/v1", Kind: "Provider", Meta: kube.Metadata{Name: "dev"},
		Spec: kube.Map{"type": "local", "authType": "docker"}}
	if code := f.e.code(admin, "POST", root, body); code < 400 {
		t.Fatal("accepted wrong namespace", code)
	}
	t.Setenv("AGENTUSE_PROVIDER_AMBIENT", "default/local/docker")
	if code := f.e.code(member, "POST", root, body); code != 403 {
		t.Fatal(code)
	}
	for k, v := range (kube.Map{"options": kube.Map{"host": "tcp://invalid"}, "credentials": kube.Map{"key": "bad"}, "regions": []string{"other"}}) {
		body.Spec[k] = v
		if code := f.e.code(admin, "POST", root, body); code < 400 {
			t.Fatal("accepted invalid field", k)
		}
		delete(body.Spec, k)
	}
	if _, err := os.Stat(driver + ".calls"); !os.IsNotExist(err) {
		t.Fatal("Docker called without authorization")
	}
	var saved kube.Object
	if code := f.e.req(admin, "POST", root, body, &saved).StatusCode; code != 201 || saved.Spec["account"] != "engine" {
		t.Fatal(code, saved)
	}
	var row models.Provider
	if err := f.e.st.Database.Connection().Take(&row).Error; err != nil || row.Inventory != nil || len(row.Credentials) != 0 {
		t.Fatal("expected a credential-free provider without a snapshot", err)
	}
	if code := f.e.code(admin, "POST", path+"/discover", kube.Map{}); code != 200 {
		t.Fatal(code)
	}
	if err := os.WriteFile(driver+".changed", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if code := f.e.code(admin, "POST", path+"/discover", kube.Map{}); code < 400 {
		t.Fatal("accepted a different Docker engine")
	}
	t.Setenv("AGENTUSE_PROVIDER_AMBIENT", "")
	if code := f.e.code(admin, "POST", path+"/verify", kube.Map{}); code < 400 {
		t.Fatal("accepted revoked grant")
	}
	var inv node.Inventory
	if code := f.e.req(admin, "GET", path+"/inventory", nil, &inv).StatusCode; code != 200 || len(inv.Items) != 1 {
		t.Fatal(code, inv)
	}
	item := inv.Items[0]
	if item.SN != "docker-"+id || item.Region != "local" || item.Type != "container" || item.Phase != "Stopped" || item.Model != "demo:1" {
		t.Fatal(item)
	}
	if code := f.e.code(admin, "POST", path+"/import", kube.Map{"ids": []string{item.SN}}); code != 200 {
		t.Fatal(code)
	}
	var n models.Node
	if err := f.e.st.Database.Connection().Where("id=?", item.SN).Take(&n).Error; err != nil || n.Controllable || n.Provider != "local" || n.ProviderID == nil || *n.ProviderID != row.ID {
		t.Fatal("expected an observed local container", err)
	}
}
