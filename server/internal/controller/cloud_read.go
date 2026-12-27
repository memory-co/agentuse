package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/memory-co/agentuse/infractl"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/controller/kube"
	"github.com/memory-co/agentuse/server/internal/database"
)

type runtimeSpec struct {
	Device  string `json:"device"`
	Harness string `json:"harness"`
	Model   string `json:"model,omitempty"`
}
type assetPin struct {
	Name    string `json:"name"`
	Version int64  `json:"version"`
}

func (s *Server) resourceID(ctx context.Context, plural, name string) (string, error) {
	if name == "" {
		return "", nil
	}
	switch plural {
	case "devices", "items":
		id, err := s.service.Database.ResourceID(ctx, plural, name)
		if id != "" || err != nil {
			return id, err
		}
	}
	if plural == "devices" {
		return kube.DeviceID(name), nil
	}
	return kube.ID(name), nil
}
func (s *Server) resourceRows(r *http.Request, d kube.Resource, name string) ([]kube.Object, error) {
	ctx, u := r.Context(), currentUser(r)
	if name == "" && r.Method == "GET" {
		var err error
		ctx, err = listContext(r, strings.TrimSuffix(d.Plural, "s"))
		if err != nil {
			return nil, err
		}
	}
	ns := workspace.ID(ctx)
	rows := []kube.Object{}
	add := func(id string, created int64, spec kube.Map, status any, cells ...any) *kube.Object {
		o := kube.New(d, ns, id, created, spec, status, cells...)
		rows = append(rows, o)
		return &rows[len(rows)-1]
	}
	id, err := s.resourceID(ctx, d.Plural, name)
	if err != nil {
		return nil, err
	}
	filters := func(dst any) error {
		if raw := r.URL.Query().Get("filters"); raw != "" {
			return json.Unmarshal([]byte(raw), dst)
		}
		return nil
	}
	switch d.Plural {
	case "provideradapters":
		for _, a := range infractl.Adapters() {
			if name != "" && name != a.Name {
				continue
			}
			raw, err := json.Marshal(a.Manifest)
			if err != nil {
				return nil, err
			}
			var spec kube.Map
			if err = json.Unmarshal(raw, &spec); err != nil {
				return nil, err
			}
			ok := len(a.Missing) == 0
			add(a.Name, 0, spec, kube.Map{"available": ok, "missing": a.Missing}, a.DisplayName, a.Version, ok)
		}
		return rows, nil
	case "channels":
		list, err := s.service.ChannelService.List(ctx, u, name)
		if err != nil {
			return nil, err
		}
		for _, v := range list {
			rows = append(rows, channelResource(v))
		}
		return rows, nil
	case "providers":
		if name != "" {
			v, e := s.service.ProviderService.Get(ctx, name)
			if e != nil {
				return nil, e
			}
			return []kube.Object{providerResource(v, u.IsAdmin())}, nil
		}
		list, e := s.service.ProviderService.List(ctx)
		if e != nil {
			return nil, e
		}
		for _, v := range list {
			rows = append(rows, providerResource(v, u.IsAdmin()))
		}
		return rows, nil
	case "nodes":
		rows, err = s.nodeRows(r.WithContext(ctx), d, name)
		if err != nil {
			return nil, err
		}
	case "namespaces":
		ns = ""
		spaces, err := s.service.WorkspaceService.List(ctx, u.ID)
		if err != nil {
			return nil, err
		}
		for _, v := range spaces {
			if name != "" && name != v.ID {
				continue
			}
			add(v.ID, v.CreatedAt, kube.Map{"displayName": v.Name, "itemName": v.ItemName, "itemCode": v.ItemCode, "itemIcon": v.ItemIcon, "navigation": v.Navigation}, kube.Map{"role": v.Role, "phase": "Active", "routes": v.Routes}, v.Name, v.Role).Managed = v.Role == sdk.RoleAdmin
		}
	case "agents":
		var list []sdk.Agent
		if id != "" {
			a, e := s.service.AgentService.GetAgent(ctx, u, id)
			if e != nil {
				return nil, e
			}
			list = []sdk.Agent{a}
		} else {
			var f sdk.AgentFilterGroups
			if err = filters(&f); err != nil {
				return nil, err
			}
			list, err = s.service.AgentService.ListAgents(ctx, u, f)
			if err != nil {
				return nil, err
			}
		}
		ids := []string{}
		for _, a := range list {
			if a.Manager == nil {
				continue
			}
			ids = append(ids, a.Manager.DeviceID)
			for _, v := range a.Executors {
				ids = append(ids, v.DeviceID)
			}
		}
		devices, e := s.service.Database.ResourceNames(ctx, "devices", ids)
		if e != nil {
			return nil, e
		}
		runtime := func(v sdk.AgentRuntime) runtimeSpec {
			device := kube.DeviceName(v.DeviceID)
			if rec, ok := devices[v.DeviceID]; ok {
				device = rec.Name
			}
			return runtimeSpec{device, v.Harness, v.Model}
		}
		for _, v := range list {
			spec := kube.Map{"category": v.Category, "displayName": v.Name, "description": v.Description}
			if v.Avatar != "" {
				spec["avatar"] = v.Avatar
			}
			if v.Manager != nil {
				spec["manager"] = runtime(*v.Manager)
				execs := []runtimeSpec{}
				for _, e := range v.Executors {
					execs = append(execs, runtime(e))
				}
				pins := []assetPin{}
				for _, a := range v.Assets {
					pins = append(pins, assetPin{kube.Name(a.AssetID), a.AssetVersion})
				}
				spec["executors"], spec["assets"], spec["instructions"] = execs, pins, v.Instructions
			}
			o := add(v.ID, v.CreatedAt, spec, kube.Map{"owner": v.UserID, "access_role": v.AccessRole, "namespace_role": v.NamespaceRole, "shared": v.Shared, "version": v.Version, "currentVersionId": v.CurrentVersionID, "updatedAt": v.UpdatedAt}, v.Name, v.AccessRole, v.Version)
			o.Managed = u.IsAdmin() || v.UserID == u.ID
			o.Editable = v.AccessRole == "editor"
		}
	case "devices":
		var f sdk.DeviceFilterGroups
		if err = filters(&f); err != nil {
			return nil, err
		}
		list, err := s.service.ClientService.VisibleDevices(ctx, u, id, f)
		if err != nil {
			return nil, err
		}
		s.addDeviceUpgrades(r, list)
		for _, v := range list {
			scopes := map[string]string{}
			for _, h := range v.Harnesses {
				scopes[h.Harness] = h.Scope
			}
			o := add(v.ID, v.CreatedAt, kube.Map{"category": v.Category, "displayName": v.Name, "harnesses": scopes}, v, v.Name, v.Hostname, v.Status, v.AccessRole, v.SN)
			o.Meta.Name = kube.DeviceName(v.ID)
			o.Managed = u.IsAdmin() || v.UserID == u.ID
			o.Editable = v.AccessRole == "editor"
			delete(o.Status, "name")
		}
	case "pages":
		var f sdk.PageFilterGroups
		if err = filters(&f); err != nil {
			return nil, err
		}
		list, e := s.service.PageService.List(ctx, u, id, f)
		if e != nil {
			return nil, e
		}
		for _, p := range list {
			spec := kube.Map{"category": p.Category, "title": p.Title, "publish": p.Version == p.Published}
			manage := p.Owner == u.ID || u.IsAdmin()
			if manage || p.AccessRole == "editor" {
				src, e := s.service.PageService.Source(ctx, u, p.Name, p.Version, true)
				if e != nil {
					return nil, e
				}
				spec["source"], spec["assets"] = src.Source, src.Assets
			}
			o := add(p.Name, p.CreatedAt, spec, p, p.Title, p.Version, p.Published)
			o.Managed, o.Editable = manage, p.AccessRole == "editor"
		}
	case "assets":
		var f sdk.AssetFilterGroups
		if err = filters(&f); err != nil {
			return nil, err
		}
		var list []sdk.Asset
		if id != "" {
			a, e := s.service.AssetService.Get(ctx, u, id)
			if e != nil {
				return nil, e
			}
			list = []sdk.Asset{a}
		} else {
			list, err = s.service.AssetService.List(ctx, u, f)
			if err != nil {
				return nil, err
			}
		}
		for _, v := range list {
			o := add(v.ID, v.CreatedAt, kube.Map{"category": v.Category, "displayName": v.Name, "description": v.Description, "type": v.Kind}, v, v.Name, v.Kind, v.CurrentVersion)
			o.Managed = v.ConversationID == "" && v.Code != "agentuse" && (u.IsAdmin() || v.Owner == u.ID)
			delete(o.Status, "name")
			delete(o.Status, "description")
			delete(o.Status, "kind")
		}
	case "conversations":
		var list []sdk.Conversation
		if id != "" {
			c, e := s.service.ConversationService.GetConversation(ctx, u, id)
			if e != nil {
				return nil, e
			}
			list = []sdk.Conversation{c}
		} else {
			if parent := r.URL.Query().Get("parent_conversation_id"); parent != "" {
				list, err = s.service.ConversationService.ListChildren(ctx, u, parent, -1)
			} else {
				list, err = s.service.ConversationService.ListConversations(ctx, u, -1)
			}
			if err != nil {
				return nil, err
			}
		}
		for _, v := range list {
			add(v.ID, v.CreatedAt, kube.Map{"title": v.Title, "mode": v.Mode}, v, v.Title, v.Mode, v.Status)
		}
	case "items":
		var list []sdk.ItemDetail
		if id != "" {
			num, e := itemID(id)
			if e != nil {
				return nil, e
			}
			detail, e := s.service.ItemService.Get(ctx, u, nil, num)
			if e != nil {
				return nil, e
			}
			list = []sdk.ItemDetail{detail}
		} else {
			list, err = s.service.ItemService.CurrentItems(ctx)
			if err != nil {
				return nil, err
			}
		}
		for _, v := range list {
			a := v.Item
			o := add(strconv.FormatInt(a.ID, 10), a.CreatedAt, kube.Map{"category": a.Category, "title": a.Title, "body": v.Body.Body, "conversation": a.ConversationID}, a, a.Title, a.Status, a.Version)
			o.Managed = a.Owner == u.ID || u.IsAdmin()
		}
	case "runs":
		list, e := s.service.RunService.NamespaceRuns(ctx, id)
		if e != nil {
			return nil, e
		}
		for _, v := range list {
			add(v.ID, v.CreatedAt, nil, v, v.AgentID, kube.DeviceName(v.DeviceID), v.Status)
		}
	case "models":
		list, e := s.service.Catalog.Models(ctx, u)
		if e != nil {
			return nil, e
		}
		for _, v := range list {
			add(fmt.Sprintf("%s/%s", v.Harness, v.Model), 0, nil, v, v.Model, v.Harness, v.Runs)
		}
	case "harnesses":
		list, e := s.service.ClientService.ListHarnesses(ctx, u)
		if e != nil {
			return nil, e
		}
		for _, v := range list {
			add(v.Name, v.CreatedAt, nil, v, v.Name, v.Kind)
		}
	case "deviceports":
		if r.Header.Get(actAsHeader) != "" {
			return nil, database.ErrNotFound
		}
		list, e := s.service.IngressService.NamespacePorts(ctx, u)
		if e != nil {
			return nil, e
		}
		for _, v := range list {
			if s.cfg.Proxy != nil {
				s.cfg.Proxy.DescribePort(ns, &v)
			}
			o := add(v.ID, v.CreatedAt, kube.Map{"device": kube.DeviceName(v.DeviceID), "port": v.Port, "ttlMinutes": v.TTLMinutes, "enabled": v.Enabled}, v, kube.DeviceName(v.DeviceID), v.Port, v.Enabled)
			o.Managed = v.AccessRole == "owner"
		}
	}
	if d.Plural == "nodes" || d.Plural == "agents" || d.Plural == "devices" || d.Plural == "assets" || d.Plural == "pages" || d.Plural == "deviceports" {
		ids := make([]string, 0, len(rows))
		for i := range rows {
			if rows[i].Managed {
				ids = append(ids, rows[i].Meta.UID)
			}
		}
		grants, e := s.service.PermissionService.ListMany(ctx, s.service.DB, d.Plural, ids)
		if e != nil {
			return nil, e
		}
		for i := range rows {
			if rows[i].Managed {
				rows[i].Spec["access"] = grants[rows[i].Meta.UID]
			}
		}
	}
	if d.Has("patch") {
		ids := make([]string, len(rows))
		for i, o := range rows {
			ids[i] = o.Meta.UID
		}
		records, e := s.service.Database.ResourceNames(ctx, d.Plural, ids)
		if e != nil {
			return nil, e
		}
		for i := range rows {
			o := &rows[i]
			if rec, ok := records[o.Meta.UID]; ok {
				o.Meta.Name = rec.Name
				o.RevisionID = rec.Revision
				if err = json.Unmarshal([]byte(rec.Labels), &o.Meta.Labels); err != nil {
					return nil, err
				}
				if o.Managed {
					if err = json.Unmarshal([]byte(rec.Annotations), &o.Meta.Annotations); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	out := rows[:0]
	for _, o := range rows {
		if name != "" && name != o.Meta.Name && name != o.Meta.UID && !(d.Plural == "devices" && name == kube.DeviceName(o.Meta.UID)) {
			continue
		}
		o.Revision()
		out = append(out, o)
	}
	return out, nil
}
