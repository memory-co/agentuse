// Package kube implements the wire conventions used by kubectl. It has no
// database, authentication or domain dependencies.
package kube

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	openapi "github.com/google/gnostic-models/openapiv2"
	"google.golang.org/protobuf/proto"
)

const Group = "agentuse.net"
const Version = Group + "/v1"
const Prefix = "/apis/" + Version
const Core = "/api/v1/namespaces"

type Map = map[string]any
type Resource struct {
	Plural, Kind, Short, Verbs string
	Columns                    []string
}

func (r Resource) Version() string {
	if r.Kind == "Namespace" {
		return "v1"
	}
	return Version
}
func (r Resource) Has(verb string) bool { return strings.Contains(" "+r.Verbs+" ", " "+verb+" ") }

var Resources = []Resource{
	{"namespaces", "Namespace", "ns", "get list create update patch", []string{"DisplayName", "Role"}},
	{"agents", "Agent", "ag", "get list create update patch delete", []string{"DisplayName", "Access", "Version"}},
	{"provideradapters", "ProviderAdapter", "aupa", "get list", []string{"DisplayName", "Version", "Available"}},
	{"channels", "Channel", "auch", "get list create update delete", []string{"Platform", "Enabled", "State"}},
	{"providers", "Provider", "aup", "get list create update delete", []string{"Type", "Account", "State"}},
	{"nodes", "Node", "aun", "get list create update patch delete", []string{"Type", "Provider", "Phase"}},
	{"devices", "Device", "dev", "get list create update patch delete", []string{"DisplayName", "Hostname", "Status", "Access", "SN"}},
	{"pages", "Page", "pg", "get list create update patch delete", []string{"Title", "Version", "Published"}},
	{"assets", "Asset", "ast", "get list update patch delete", []string{"DisplayName", "Type", "Version"}},
	{"items", "Item", "it", "get list create update patch delete", []string{"Title", "Status", "Version"}},
	{"conversations", "Conversation", "conv", "get list delete", []string{"Title", "Mode", "Status"}},
	{"runs", "Run", "run", "get list", []string{"Agent", "Device", "Status"}},
	{"models", "Model", "mdl", "get list", []string{"Model", "Harness", "Runs"}},
	{"harnesses", "Harness", "hs", "get list", []string{"DisplayName", "Type"}},
	{"deviceports", "DevicePort", "dp", "get list update patch", []string{"Device", "Port", "Enabled"}},
}

// Discovery advertises a subresource separately from the parent resource.
// Nested operations accepting another identifier remain documented in the application API.
var subresources = []struct{ path, kind, verbs string }{
	{"providers/inventory", "ProviderInventory", "get"},
	{"providers/verify", "Provider", "create"},
	{"providers/discover", "ProviderInventory", "create"},
	{"providers/import", "ProviderImport", "create"},
	{"nodes/access", "Node", "get update"},
	{"nodes/connections", "Node", "get create"},
	{"nodes/ancestors", "Node", "get"},
	{"nodes/status", "Node", "get"},
	{"nodes/containers", "Node", "get"},
	{"nodes/components", "Node", "get"},
	{"nodes/events", "Node", "get"},
	{"nodes/ports", "Node", "get"},
	{"nodes/logs", "Node", "get"},
	{"nodes/harnesses", "Node", "get"},
	{"nodes/start", "Node", "create"},
	{"nodes/stop", "Node", "create"},
	{"nodes/restart", "Node", "create"},
	{"nodes/renew", "Node", "create"},
	{"pages/render", "PageRender", "create get"},
	{"items/category", "ResourceCategory", "update"},
	{"agents/category", "ResourceCategory", "update"},
	{"assets/category", "ResourceCategory", "update"},
	{"nodes/category", "ResourceCategory", "update"},
	{"devices/category", "ResourceCategory", "update"},
	{"pages/category", "ResourceCategory", "update"},
	{"agents/access", "ResourceAccess", "get update"},
	{"devices/access", "ResourceAccess", "get update"},
	{"assets/access", "ResourceAccess", "get update"},
	{"pages/access", "ResourceAccess", "get update"},
	{"deviceports/access", "ResourceAccess", "get update"},
	{"devices/status", "Device", "get"},
	{"devices/reset", "Device", "create"},
	{"devices/upgrade", "Device", "create"},
	{"devices/harnesses", "Device", "get"},
	{"devices/ports", "DevicePort", "get create"},
	{"agents/versions", "Agent", "get create"},
	{"agents/runs", "Run", "get"},
	{"items/updates", "Item", "get create"},
	{"runs/log", "Run", "get"},
	{"runs/events", "Run", "get"},
	{"runs/cancel", "Run", "create"},
}

func Lookup(plural string) (Resource, bool) {
	for _, d := range Resources {
		if d.Plural == plural {
			return d, true
		}
	}
	return Resource{}, false
}
func Discovery(path string) any {
	gv := Map{"groupVersion": Version, "version": "v1"}
	group := Map{"apiVersion": "v1", "kind": "APIGroup", "name": Group, "versions": []any{gv}, "preferredVersion": gv}
	switch path {
	case "/version":
		return Map{"major": "1", "minor": "33", "gitVersion": "v1.33.0-agentuse", "platform": "agentuse"}
	case "/api":
		return Map{"apiVersion": "v1", "kind": "APIVersions", "versions": []string{"v1"}, "serverAddressByClientCIDRs": []any{}}
	case "/apis":
		return Map{"apiVersion": "v1", "kind": "APIGroupList", "groups": []any{group}}
	case "/apis/" + Group:
		return group
	case "/api/v1", Prefix:
		version := Version
		if path == "/api/v1" {
			version = "v1"
		}
		list := []Map{}
		for _, d := range Resources {
			if d.Version() != version {
				continue
			}
			list = append(list, Map{"name": d.Plural, "singularName": strings.ToLower(d.Kind), "namespaced": version != "v1", "kind": d.Kind, "verbs": strings.Fields(d.Verbs), "shortNames": []string{d.Short}})
		}
		if version == Version {
			for _, sub := range subresources {
				list = append(list, Map{"name": sub.path, "singularName": "", "namespaced": true, "kind": sub.kind, "verbs": strings.Fields(sub.verbs)})
			}
		}
		return Map{"apiVersion": "v1", "kind": "APIResourceList", "groupVersion": version, "resources": list}
	}
	return nil
}

// kubectl uses the protobuf variant of Swagger 2 for local validation.
// The server is authoritative for the spec and rejects unknown fields.
var schemas = sync.OnceValues(func() ([]byte, error) {
	defs := Map{}
	for _, r := range Resources {
		group := Group
		if r.Version() == "v1" {
			group = ""
		}
		defs["net.agentuse.v1."+r.Kind] = Map{"type": "object", "x-kubernetes-group-version-kind": []Map{{"group": group, "version": "v1", "kind": r.Kind}},
			"properties": Map{"apiVersion": Map{"type": "string"}, "kind": Map{"type": "string"}, "metadata": Map{"type": "object", "additionalProperties": true}, "spec": Map{"type": "object", "additionalProperties": true}, "status": Map{"type": "object", "additionalProperties": true}}}
	}
	return json.Marshal(Map{"swagger": "2.0", "info": Map{"title": "AgentUse", "version": "v1"}, "paths": Map{}, "definitions": defs})
})
var binarySchema = sync.OnceValues(func() ([]byte, error) {
	data, err := schemas()
	if err != nil {
		return nil, err
	}
	doc, err := openapi.ParseDocument(data)
	if err != nil {
		return nil, err
	}
	return proto.Marshal(doc)
})

func OpenAPI(w http.ResponseWriter, r *http.Request) {
	data, err := schemas()
	content := "application/json"
	if strings.Contains(r.Header.Get("Accept"), "application/com.github.proto-openapi.spec.v2@v1.0+protobuf") {
		content = "application/octet-stream"
		data, err = binarySchema()
	}
	if err != nil {
		http.Error(w, "OpenAPI serialization failed", 500)
		return
	}
	w.Header().Set("Content-Type", content)
	w.Header().Set("Vary", "Accept")
	w.Write(data)
}
