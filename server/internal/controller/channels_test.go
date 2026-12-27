package controller

import (
	"encoding/json"
	"strings"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/controller/kube"
)

func TestChannelResources(t *testing.T) {
	f := attachmentEnv(t, 1<<20, 2<<20)
	_, admin := f.e.user("channel-admin", sdk.RoleAdmin)
	_, member := f.e.user("channel-user", sdk.RoleUser)
	root := kube.Prefix + "/namespaces/default/channels"
	path := root + "/support"
	body := kube.Object{APIVersion: kube.Version, Kind: "Channel", Meta: kube.Metadata{Name: "support", Annotations: map[string]string{"last-applied": "hidden-key"}},
		Spec: kube.Map{"platform": "feishu", "config": kube.Map{"appId": "cli_a"}, "credentials": kube.Map{"appSecret": "hidden-key"},
			"syncRules": []kube.Map{{"action": "include", "field": "chat_name", "operator": "starts_with", "value": "研发"}}}}
	if code := f.e.code(member, "POST", root, body); code != 403 {
		t.Fatal(code)
	}
	var saved kube.Object
	if code := f.e.req(admin, "POST", root, body, &saved).StatusCode; code != 201 || saved.Status["state"] != "disabled" {
		t.Fatal(code, saved)
	}
	for _, p := range []string{path, root} {
		if code := f.e.code(member, "GET", p, nil); code != 403 {
			t.Fatal(code)
		}
		var resp kube.Map
		if code := f.e.req(admin, "GET", p, nil, &resp).StatusCode; code != 200 {
			t.Fatal(code)
		}
		data, _ := json.Marshal(resp)
		if strings.Contains(string(data), "hidden-key") || strings.Contains(string(data), "credentials") {
			t.Fatal("secret exposed")
		}
	}
	saved.Spec["syncRules"] = []kube.Map{{"action": "include", "field": "chat_type", "operator": "eq", "value": "group"}}
	if code := f.e.code(admin, "PUT", path, saved); code != 200 {
		t.Fatal(code)
	}
	if code := f.e.code(admin, "PUT", path, saved); code != 409 {
		t.Fatal("stale update", code)
	}
	if code := f.e.code(member, "DELETE", path, nil); code != 403 {
		t.Fatal(code)
	}
	if code := f.e.code(admin, "DELETE", path, kube.Map{"preconditions": kube.Map{"uid": "wrong"}}); code != 409 {
		t.Fatal(code)
	}
	if code := f.e.code(admin, "DELETE", path, nil); code != 204 {
		t.Fatal(code)
	}
}
