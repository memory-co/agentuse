package controller

import (
	"encoding/base64"
	"os"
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
	driver := t.TempDir() + "/driver"
	if err := os.WriteFile(driver, []byte(`#!/bin/sh
input=$(cat)
case "$input" in
 *'"action":"verify"'*) echo '{"account":"12345"}';;
 *'"action":"regions"'*) echo '["us-east-1"]';;
 *'"type":"machine"'*)
    if [ -e "$0.partial" ]; then echo '[]'; else echo '[{"id":"i-1","name":"web","scope":"us-east-1","phase":"Running"}]'; fi;;
 *)
    if [ -e "$0.partial" ]; then exit 1; fi
    echo '[{"id":"c-1","name":"api","scope":"us-east-1","phase":"Stopped"}]';;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENTUSE_NODE_CLOUD_DRIVER", driver)
	t.Setenv("AGENTUSE_PROVIDER_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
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
	if err := os.Rename(driver, driver+".disabled"); err != nil {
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
	if err := os.Rename(driver+".disabled", driver); err != nil {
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
