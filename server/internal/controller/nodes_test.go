package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"net/url"
	"os"
	"testing"
	"time"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/controller/kube"
)

func TestNodeCategoryBeforeEnrollment(t *testing.T) {
	f := attachmentEnv(t, 1<<20, 2<<20)
	_, admin := f.e.user("route-owner", sdk.RoleAdmin)
	_, other := f.e.user("other", sdk.RoleUser)
	routes := sdk.UpdateRoutes{Routes: []sdk.RouteDefinition{{Module: "node", Category: "lab", Name: "Lab", Path: "lab"}}}
	if got := f.e.code(admin, "PUT", routeEndpoint, routes); got != 200 {
		t.Fatal(got)
	}
	root := kube.Prefix + "/namespaces/default/nodes"
	body := `{"apiVersion":"agentuse.net/v1","kind":"Node","metadata":{"name":"lab-host"},"spec":{"type":"machine","provider":"manual","category":"lab"}}`
	var n kube.Object
	if got := f.e.req(f.token, "POST", root, body, &n).StatusCode; got != 201 || n.Spec["category"] != "lab" {
		t.Fatal(got, n.Spec)
	}
	check := func(want int) {
		t.Helper()
		var result struct{ Items []kube.Object }
		if got := f.e.req(f.token, "GET", root+"?category=lab", nil, &result).StatusCode; got != 200 || len(result.Items) != want {
			t.Fatal(got, result)
		}
	}
	check(1)
	path := root + "/lab-host/category"
	if got := f.e.code(other, "PUT", path, sdk.SetCategory{}); got != 404 {
		t.Fatal(got)
	}
	if got := f.e.code(f.token, "PUT", path, sdk.SetCategory{Category: "missing"}); got == 204 {
		t.Fatal("invalid category accepted")
	}
	if got := f.e.code(admin, "DELETE", routeEndpoint+"/node/lab", nil); got != 409 {
		t.Fatal(got)
	}
	d, err := f.e.st.ClientService.CreateConfiguredDevice(t.Context(), f.u.ID, sdk.CreateDeviceRequest{TargetNodeID: n.Meta.UID})
	if err != nil || d.Category != "lab" {
		t.Fatal(err, d.Category)
	}
	if got := f.e.code(f.token, "PUT", path, sdk.SetCategory{}); got != 204 {
		t.Fatal(got)
	}
	check(0)
	if got := f.e.code(admin, "DELETE", routeEndpoint+"/node/lab", nil); got != 204 {
		t.Fatal(got)
	}
}

func TestNodeAPI(t *testing.T) {
	f := attachmentEnv(t, 1<<20, 2<<20)
	root := kube.Prefix + "/namespaces/default/nodes"
	create := func(name, parent string) kube.Object {
		t.Helper()
		body := fmt.Sprintf(`{"apiVersion":"agentuse.net/v1","kind":"Node","metadata":{"name":"%s"},"spec":{"type":"machine","provider":"manual","parentRef":"%s"}}`, name, parent)
		var result kube.Map
		if code := f.e.req(f.token, "POST", root, body, &result).StatusCode; code != 201 {
			t.Fatalf("create %d %v", code, result)
		}
		var n kube.Object
		if f.e.req(f.token, "GET", root+"/"+name, nil, &n).StatusCode != 200 || n.Meta.UID == "" || n.Meta.Name != name {
			t.Fatal(n)
		}
		return n
	}
	n := create("worker-01", "")
	create("worker-02", "worker-01")
	create("worker-03", "worker-02")
	for query, want := range map[string]string{"?parentRef=worker-01": "worker-02", "?ancestorRef=worker-01&depth=2": "worker-03", "?ancestorRef=worker-01&maxDepth=1": "worker-02"} {
		var result struct{ Items []kube.Object }
		if f.e.req(f.token, "GET", root+query, nil, &result).StatusCode != 200 || len(result.Items) != 1 || result.Items[0].Meta.Name != want {
			t.Fatal(query, result)
		}
	}
	for filters, want := range map[string]int{
		`[[{"field":"type","value":"machine"},{"field":"provider","value":"manual"}]]`:           3,
		`[[{"field":"type","value":"container"}],[{"field":"management","value":"observed"}]]`:   4,
		`[[{"field":"status","value":"online"},{"field":"access","value":"private"}]]`:           1,
		`[[{"field":"user_id","value":"` + f.u.ID + `"},{"field":"provider","value":"manual"}]]`: 3,
		`[[{"field":"type","value":"container"}]]`:                                               0,
	} {
		var result struct{ Items []kube.Object }
		if code := f.e.req(f.token, "GET", root+"?filters="+url.QueryEscape(filters), nil, &result).StatusCode; code != 200 || len(result.Items) != want {
			t.Fatal(filters, code, result)
		}
	}
	if code := f.e.code(f.token, "GET", root+"?filters="+url.QueryEscape(`[[{"field":"type","value":"vm"}]]`), nil); code != 400 {
		t.Fatal(code)
	}
	path := root + "/worker-01"
	var ancestors []kube.Map
	if f.e.req(f.token, "GET", root+"/worker-03/ancestors", nil, &ancestors).StatusCode != 200 || len(ancestors) != 2 || ancestors[0]["uid"] != n.Meta.UID {
		t.Fatal(ancestors)
	}
	if got := f.e.code(f.token, "DELETE", path, nil); got != 409 {
		t.Fatal("restricted delete", got)
	}
	_, other := f.e.user("bob", sdk.RoleUser)
	if f.e.code(other, "GET", path, nil) != 404 {
		t.Fatal("private node exposed")
	}
	if code := f.e.code(f.token, "POST", path+"/connections", kube.Map{"deviceID": f.d.ID}); code != 409 {
		t.Fatal("rebound enrolled client", code)
	}
	pending, err := f.e.st.ClientService.CreateDevice(t.Context(), f.u.ID, "worker-client")
	if err != nil {
		t.Fatal(err)
	}
	if code := f.e.code(f.token, "POST", path+"/connections", kube.Map{"deviceID": pending.ID}); code != 204 {
		t.Fatal("attach", code)
	}
	var connections []kube.Map
	if f.e.req(f.token, "GET", path+"/connections", nil, &connections).StatusCode != 200 || len(connections) != 1 || connections[0]["deviceID"] != pending.ID {
		t.Fatal(connections)
	}
	var events []kube.Map
	if f.e.req(f.token, "GET", path+"/events", nil, &events).StatusCode != 200 || len(events) != 2 || events[0]["actorType"] != "user" {
		t.Fatal(events)
	}
	if code := f.e.code(f.token, "DELETE", path+"/connections/"+pending.ID, nil); code != 204 {
		t.Fatal("detach", code)
	}
	var patched kube.Map
	if code := f.e.req(f.token, "PATCH", path, `{"spec":{"ports":[{"name":"web","containerPort":80}]}}`, &patched, "Content-Type", "application/merge-patch+json").StatusCode; code != 200 {
		t.Fatal("patch", code, patched)
	}
	if got := f.e.code(f.token, "POST", path+"/start", nil); got < 400 {
		t.Fatal("observed node started")
	}
}
func TestProviderImport(t *testing.T) {
	f := attachmentEnv(t, 1<<20, 2<<20)
	_, admin := f.e.user("cloud-admin", sdk.RoleAdmin)
	_, member := f.e.user("cloud-user", sdk.RoleUser)
	root := kube.Prefix + "/namespaces/default/"
	path := root + "providers/test"
	driver := t.TempDir() + "/driver"
	if err := os.WriteFile(driver, []byte(`#!/bin/sh
input=$(cat)
case "$input" in
 *'"secretKey":"example-secret"'*) ;;
 *) exit 1;;
esac
case "$input" in
 *'"action":"verify"'*) echo '{"account":"12345"}';;
 *) echo '[{"id":"i-1","name":"web","scope":"us-east-1","phase":"Running"},{"id":"i-2","name":"db","scope":"us-east-1","phase":"Stopped"}]';;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENTUSE_NODE_CLOUD_DRIVER", driver)
	t.Setenv("AGENTUSE_PROVIDER_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	body := kube.Object{APIVersion: "agentuse.net/v1", Kind: "Provider", Meta: kube.Metadata{Name: "test"}, Spec: kube.Map{"type": "aws", "account": "12345", "authType": "access_key", "regions": []string{"us-east-1"}, "credentials": kube.Map{"accessKey": "example-key", "secretKey": "example-secret"}}}
	if code := f.e.code(member, "POST", root+"providers", body); code != 403 {
		t.Fatal(code)
	}
	var saved kube.Object
	if code := f.e.req(admin, "POST", root+"providers", body, &saved).StatusCode; code != 201 || saved.Spec["credentials"] != nil || saved.Meta.Version == "" {
		t.Fatal(code, saved)
	}
	var row models.Provider
	if err := f.e.st.Database.Connection().Take(&row).Error; err != nil || len(row.Credentials) == 0 || bytes.Contains(row.Credentials, []byte("example-secret")) {
		t.Fatal("credential storage", err)
	}
	saved.Spec["credentials"] = kube.Map{"accessKey": "new", "secretKey": "invalid"}
	if code := f.e.code(admin, "PUT", path, saved); code != 400 {
		t.Fatal("failed rotation", code)
	}
	delete(saved.Spec, "credentials")
	if code := f.e.code(admin, "PUT", path, saved); code != 200 {
		t.Fatal("edit", code)
	}
	if code := f.e.code(admin, "PUT", path, saved); code != 409 {
		t.Fatal("stale update", code)
	}
	if code := f.e.code(admin, "POST", path+"/verify", nil); code != 200 {
		t.Fatal("verify", code)
	}
	var list struct{ Items []kube.Object }
	if code := f.e.req(member, "GET", root+"providers", nil, &list).StatusCode; code != 200 || len(list.Items) != 1 || list.Items[0].Spec["credentials"] != nil {
		t.Fatal(code, list)
	}
	if code := f.e.code(admin, "POST", path+"/discover", kube.Map{"type": "machine", "region": "us-west-2"}); code != 403 {
		t.Fatal("region", code)
	}
	in := kube.Map{"type": "machine", "region": "us-east-1"}
	if code := f.e.code(member, "POST", path+"/discover", in); code != 403 {
		t.Fatal(code)
	}
	var rows struct {
		Items []struct {
			SN       string
			Imported bool
		}
	}
	if code := f.e.req(admin, "POST", path+"/discover", in, &rows).StatusCode; code != 200 || len(rows.Items) != 2 || rows.Items[0].Imported {
		t.Fatal(code, rows)
	}
	var count int64
	if err := f.e.st.Database.Connection().Model(&models.Node{}).Where("provider=?", "aws").Count(&count).Error; err != nil || count != 0 {
		t.Fatal("discovery wrote nodes", err, count)
	}
	in["ids"] = []string{rows.Items[0].SN, "missing"}
	if code := f.e.code(admin, "POST", path+"/import", in); code != 400 {
		t.Fatal(code)
	}
	in["ids"] = []string{rows.Items[0].SN}
	for _, key := range []string{"added", "updated", "skipped"} {
		if key == "skipped" {
			body.Meta.Name = "another"
			if code := f.e.code(admin, "POST", root+"providers", body); code != 201 {
				t.Fatal(code)
			}
			path = root + "providers/another"
			if code := f.e.code(admin, "POST", path+"/discover", in); code != 200 {
				t.Fatal(code)
			}
		}
		var reply kube.Map
		if code := f.e.req(admin, "POST", path+"/import", in, &reply).StatusCode; code != 200 || reply[key] != float64(1) {
			t.Fatal(code, reply)
		}
	}
	if code := f.e.code(admin, "DELETE", root+"providers/test", nil); code != 409 {
		t.Fatal("in use", code)
	}
	if code := f.e.code(admin, "DELETE", path, nil); code != 204 {
		t.Fatal(code)
	}
	var result struct{ Items []kube.Object }
	if f.e.req(admin, "GET", root+"nodes?filters="+url.QueryEscape(`[[{"field":"provider","value":"aws"}]]`), nil, &result).StatusCode != 200 || len(result.Items) != 1 || result.Items[0].Spec["type"] != "machine" || result.Items[0].Status["phase"] != "Running" {
		t.Fatal(result)
	}
}
func TestNodeTransport(t *testing.T) {
	f := attachmentEnv(t, 1<<20, 2<<20)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	channel, _, err := securews.Authenticate(ctx, f.e.ts.URL, f.credentials)
	if err != nil {
		t.Fatal(err)
	}
	defer channel.WS.CloseNow()
	send := func(m protocol.Message) {
		t.Helper()
		if err := channel.Write(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	read := func() protocol.Message {
		t.Helper()
		var m protocol.Message
		if err := channel.Read(ctx, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	send(protocol.Message{Type: protocol.TypeHeartbeat, ID: "h:first", SN: "node-serial", NodeDrivers: []string{"docker"}})
	if ack := read(); ack.Status != protocol.AckOK {
		t.Fatal(ack)
	}
	root := kube.Prefix + "/namespaces/default/nodes"
	post := func(name string, spec kube.Map) {
		t.Helper()
		var result kube.Map
		if code := f.e.req(f.token, "POST", root, kube.Map{"apiVersion": kube.Version, "kind": "Node", "metadata": kube.Map{"name": name}, "spec": spec}, &result).StatusCode; code != 201 {
			t.Fatal(code, result)
		}
	}
	var host kube.Object
	if code := f.e.req(f.token, "GET", root+"/laptop", nil, &host).StatusCode; code != 200 || host.Status["sn"] != f.d.SN || host.Meta.UID != f.d.SN {
		t.Fatal(code, host.Status)
	}
	post("child", kube.Map{"type": "container", "provider": "docker", "management": "managed", "parentRef": "laptop", "containers": []kube.Map{{"name": "app", "image": "busybox"}}})
	m := read()
	var cmd rt.Command
	if m.Type != protocol.TypeNode || json.Unmarshal(m.NodePayload, &cmd) != nil || cmd.Action != "start" || cmd.Revision != 1 {
		t.Fatal(m, cmd)
	}
	send(protocol.Message{Type: protocol.TypeNodeResult, ID: m.ID, NodePayload: json.RawMessage(`{"phase":"Running"}`)})
	for ctx.Err() == nil {
		var status kube.Map
		if f.e.req(f.token, "GET", root+"/child/status", nil, &status).StatusCode != 200 {
			t.Fatal(status)
		}
		if status["phase"] == "Running" {
			return
		}
		time.Sleep(time.Millisecond * 20)
	}
	t.Fatal(ctx.Err())
}
