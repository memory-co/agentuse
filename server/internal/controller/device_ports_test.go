package controller

import (
	"context"
	"testing"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	deviceproxy "github.com/memory-co/agentuse/server/internal/proxy"
)

func TestDevicePortAccess(t *testing.T) {
	e := newEnv(t, Config{})
	owner, token := e.user("owner", agentuse.RoleUser)
	_, admin := e.user("admin", agentuse.RoleAdmin)
	device, err := e.st.ClientService.CreateDevice(context.Background(), owner.ID, "desktop")
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/workspaces/default/devices/" + device.ID + "/ports"
	var list agentuse.DevicePorts
	if e.req(token, "GET", path, nil, &list).StatusCode != 200 || list.Available || list.Ports == nil {
		t.Fatal("unconfigured proxy must be unavailable")
	}
	if code := e.code(token, "POST", path, agentuse.DevicePortRequest{Port: 3000}); code != 404 {
		t.Fatal("accepted port without proxy", code)
	}
	proxy, err := deviceproxy.New(t.Context(), deviceproxy.Config{Domain: "preview.example.net", PublicURL: "https://app.example.test", WindowMiB: 4, MaxStreams: 16}, e.st, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.srv.cfg.Proxy = proxy
	req := agentuse.DevicePortRequest{Port: 3000}
	if code := e.req(token, "POST", path, req, nil, "Origin", "https://wrong.example.test").StatusCode; code != 403 {
		t.Fatal("foreign origin accepted", code)
	}
	if code := e.req(admin, "POST", path, req, nil, actAsHeader, owner.ID).StatusCode; code != 403 {
		t.Fatal("impersonation accepted", code)
	}
	if code := e.code(token, "POST", path, `{"port":3000,"host":"other.example.test"}`); code != 400 {
		t.Fatal("destination override accepted", code)
	}
	if code := e.req(token, "POST", path, req, nil, "Origin", "https://app.example.test").StatusCode; code != 404 {
		t.Fatal("unbound registration exposed a port", code)
	}
	enrollDevice(t, e.st, device.SetupToken, "")
	var added agentuse.DevicePort
	if code := e.req(token, "POST", path, req, &added, "Origin", "https://app.example.test").StatusCode; code != 201 || added.Online || !added.Enabled {
		t.Fatal("create failed", code)
	}
	if code := e.code(admin, "DELETE", path+"/"+added.ID, nil); code != 404 {
		t.Fatal("non-owner deleted a port", code)
	}
}
