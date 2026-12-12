package proxy

import (
	"context"
	"testing"

	"github.com/memory-co/agentuse/internal/proxywire"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

func TestPortGrantRevocation(t *testing.T) {
	s, err := New(t.Context(), Config{WindowMiB: 4, MaxStreams: 16}, &service.Service{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	key := deviceKey{"default", "device", true}
	ports := []sdk.DevicePort{{ID: "app", DeviceID: "device", Port: 7788, Enabled: true}}
	s.tunnels[key] = &deviceTunnel{owner: "owner", targets: map[string]*tunnelTarget{proxywire.PortName(7788): {}}}
	apply := func(grants ...sdk.AccessGrant) {
		t.Helper()
		if err := s.applyPortsLocked(key, "owner", ports, map[string][]sdk.AccessGrant{"app": grants}); err != nil {
			t.Fatal(err)
		}
	}
	viewers := sdk.AccessGrant{Subject: sdk.AccessSubject{Kind: permission.Namespace}, Role: permission.Viewer}
	apply(viewers, sdk.AccessGrant{Subject: sdk.AccessSubject{Kind: permission.Person, Name: "bob"}, Role: permission.Use})
	authorize := func(user string) context.Context {
		ctx, cancel := context.WithCancel(s.previews["app"].ctx)
		s.grants[tokenKey(user)] = authorization{preview: "app", user: user, ctx: ctx, cancel: cancel}
		s.tickets[tokenKey(user)] = authorization{preview: "app", user: user}
		return ctx
	}
	bob, owner := authorize("bob"), authorize("owner")
	apply(viewers)
	if bob.Err() == nil || owner.Err() != nil || len(s.grants) != 1 || len(s.tickets) != 1 || s.grants[tokenKey("owner")].user != "owner" || s.tickets[tokenKey("owner")].user != "owner" {
		t.Fatal("downgrade must cancel only the affected user's streams, grants and tickets")
	}
	rows := s.List("default", "bob")
	if len(rows) != 1 || !rows[0].Online || rows[0].Preview.URL != "" || rows[0].Preview.AccessRole != permission.Viewer || s.previews["app"].allows("bob") {
		t.Fatal("viewers must see online status without gaining preview access")
	}
	port := ports[0]
	port.AccessRole = permission.Viewer
	s.DescribePort("default", &port)
	if !port.Online || port.URL != "" {
		t.Fatal(port)
	}
	apply(sdk.AccessGrant{Subject: sdk.AccessSubject{Kind: permission.Namespace}, Role: permission.Use})
	bob = authorize("bob")
	s.RevokeMember("default", "bob")
	if bob.Err() == nil || owner.Err() != nil || len(s.grants) != 1 || len(s.tickets) != 1 {
		t.Fatal("namespace membership revocation must cancel the former member's sessions")
	}
}
