package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	jsonpatch "github.com/evanphx/json-patch/v5"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/controller/kube"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/notification"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

func decodeSpec(spec kube.Map, v any) error {
	b, e := json.Marshal(spec)
	if e != nil {
		return e
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
func domainVisibility(v string) (string, error) {
	switch v {
	case "private", "":
		return "private", nil
	case "namespace":
		return "workspace", nil
	}
	return "", errors.New("visibility must be private or namespace")
}

func mergeResource(r *http.Request, current kube.Object) (kube.Object, error) {
	var obj kube.Object
	raw, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err != nil {
		return obj, err
	}
	if r.Method == "POST" && r.URL.Path == kube.Core && strings.HasPrefix(r.Header.Get("Content-Type"), "application/vnd.kubernetes.protobuf") {
		return kube.DecodeNamespace(raw)
	}
	if r.Method == "PATCH" {
		base, err := json.Marshal(current)
		if err != nil {
			return obj, err
		}
		content, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		switch content {
		case "application/strategic-merge-patch+json":
			// Namespace has no merge-keyed lists in AgentUse.
			if current.Kind != "Namespace" || bytes.Contains(raw, []byte(`"$patch"`)) {
				return obj, errors.New("use JSON Merge Patch")
			}
			fallthrough
		case "application/merge-patch+json":
			raw, err = jsonpatch.MergePatch(base, raw)
		case "application/json-patch+json":
			patch, e := jsonpatch.DecodePatch(raw)
			if e != nil {
				return obj, e
			}
			opts := jsonpatch.NewApplyOptions()
			opts.AccumulatedCopySizeLimit = 1 << 20
			opts.SupportNegativeIndices = false
			raw, err = patch.ApplyWithOptions(base, opts)
		default:
			return obj, errors.New("use JSON Merge Patch or JSON Patch")
		}
		if err != nil {
			return obj, err
		}
	}
	if !json.Valid(raw) {
		return obj, errors.New("invalid resource JSON")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&obj); err != nil {
		return obj, err
	}
	if current.Meta.UID != "" {
		if current.Meta.Name != obj.Meta.Name || obj.Meta.UID != "" && obj.Meta.UID != current.Meta.UID {
			return obj, errors.New("resource identity is immutable")
		}
		if (r.Method == "PUT" || obj.Meta.Version != "") && obj.Meta.Version != current.Meta.Version {
			return obj, database.ErrResourceConflict
		}
	} else if obj.Meta.Version != "" || obj.Meta.UID != "" {
		return obj, errors.New("new resources cannot set uid or resourceVersion")
	}
	return obj, nil
}

func (s *Server) writeResource(w http.ResponseWriter, r *http.Request, d kube.Resource, name string) {
	ctx, u := r.Context(), currentUser(r)
	verb := map[string]string{"POST": "create", "PATCH": "patch", "PUT": "update", "DELETE": "delete"}[r.Method]
	if verb == "" || !d.Has(verb) || (name == "") != (verb == "create") {
		kube.Error(w, 405, "unsupported resource operation")
		return
	}
	if d.Kind == "Namespace" && verb == "create" && !u.IsAdmin() {
		kube.Error(w, 403, "instance administrator required")
		return
	}
	var current kube.Object
	if name != "" {
		rows, e := s.resourceRows(r, d, name)
		if e != nil {
			resourceError(w, e)
			return
		}
		if len(rows) != 1 {
			kube.Error(w, 404, "resource not found")
			return
		}
		current = rows[0]
		if verb == "delete" {
			var options struct {
				Preconditions struct {
					UID     string `json:"uid"`
					Version string `json:"resourceVersion"`
				} `json:"preconditions"`
				DryRun []string `json:"dryRun"`
			}
			raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
			if err != nil || len(raw) > 0 && json.Unmarshal(raw, &options) != nil || len(options.DryRun) > 0 {
				kube.Error(w, 400, "invalid or unsupported delete options")
				return
			}
			id := current.Meta.UID
			pre := options.Preconditions
			if (pre.UID != "" && pre.UID != id) || (pre.Version != "" && pre.Version != current.Meta.Version) {
				resourceError(w, database.ErrResourceConflict)
				return
			}
			switch d.Plural {
			case "agents":
				err = s.service.AgentService.DeleteAgent(ctx, u, id)
			case "devices":
				err = s.service.DeviceService.DeleteDevice(ctx, u, id)
				if err == nil && s.cfg.Proxy != nil {
					s.cfg.Proxy.DropDevice(workspace.ID(ctx), id, true)
				}
			case "pages":
				_, err = s.service.PageService.Change(ctx, u, id, sdk.PageRevision{}, true)
			case "assets":
				err = s.service.AssetService.Delete(ctx, u, id)
			case "items":
				n, _ := issueID(id)
				err = s.service.ItemService.Delete(ctx, u, n, false)
			case "conversations":
				err = s.service.ConversationService.DeleteConversation(ctx, u, id)
			default:
				kube.Error(w, 405, "delete unavailable")
				return
			}
			if err != nil {
				resourceError(w, err)
				return
			}
			writeJSON(w, 200, kube.Map{"apiVersion": "v1", "kind": "Status", "status": "Success", "code": 200})
			return
		}
		if !current.Managed && !current.Editable {
			kube.Error(w, 403, "resource management required")
			return
		}
	}
	o, err := mergeResource(r, current)
	if err != nil {
		resourceError(w, err)
		return
	}
	if o.Kind != d.Kind || o.APIVersion != d.Version() {
		kube.Error(w, 422, "apiVersion or kind does not match endpoint")
		return
	}
	if o.Meta.Namespace != "" && (d.Kind == "Namespace" || o.Meta.Namespace != workspace.ID(ctx)) {
		kube.Error(w, 422, "metadata.namespace does not match endpoint")
		return
	}
	create := name == ""
	if create {
		name = o.Meta.Name
		if !kube.ValidName(name) || strings.HasPrefix(name, "x-") || reservedAction(d.Plural, name) ||
			(d.Kind == "Namespace" && (name == "api" || name == "apis" || name == "openapi" || name == "download" || name == "version")) ||
			(d.Plural == "devices" && strings.HasPrefix(name, "dev-")) || (d.Plural == "items" && isNumber(name)) {
			kube.Error(w, 422, "invalid or reserved metadata.name")
			return
		}
	}
	labels, _ := json.Marshal(o.Meta.Labels)
	annotations, _ := json.Marshal(o.Meta.Annotations)
	if len(labels)+len(annotations) > 262144 {
		kube.Error(w, 422, "metadata is too large")
		return
	}
	meta := &database.ResourceWrite{Name: o.Meta.Name, Previous: current.RevisionID, Labels: string(labels), Annotations: string(annotations)}
	if err = s.saveWithAccess(r, d, o, current, meta); err != nil {
		resourceError(w, err)
		return
	}
	rows, err := s.resourceRows(r, d, name)
	if err != nil {
		resourceError(w, err)
		return
	}
	if len(rows) != 1 {
		kube.Error(w, 500, "resource not available after write")
		return
	}
	status := 200
	if create {
		status = 201
	}
	writeJSON(w, status, rows[0])
}
func isNumber(v string) bool { _, err := strconv.ParseUint(v, 10, 64); return err == nil }

// The live object can contain typed runtime specs. A merge patch decodes
// the same fields into maps, so compare JSON values independent of key order.
func sameJSON(a, b any) bool {
	left, errA := json.Marshal(a)
	right, errB := json.Marshal(b)
	return errA == nil && errB == nil && jsonpatch.Equal(left, right)
}

// Access is part of the resource write but independent of configuration versions.
// ACL-only changes must also work while the pinned device is unavailable.
func (s *Server) saveWithAccess(r *http.Request, d kube.Resource, o, old kube.Object, meta *database.ResourceWrite) error {
	if d.Plural != permission.Agent && d.Plural != permission.Device && d.Plural != permission.Asset {
		return s.saveResource(r, o, old, meta)
	}
	raw, hasAccess := o.Spec["access"]
	_, legacy := o.Spec["visibility"]
	if old.Meta.UID != "" && !old.Managed {
		// kubectl apply automatically attaches its own copy of the manifest.
		// Never allow it to replace the owner's private last-applied config.
		delete(o.Meta.Annotations, "kubectl.kubernetes.io/last-applied-configuration")
		if legacy || hasAccess || len(o.Meta.Annotations) > 0 {
			return permission.ErrForbidden
		}
		meta.KeepAnnotations = true
		meta.Annotations = "null"
	}
	// Merge patches start from the full live object. A legacy client changing
	// visibility can carry the old grants through the merge, but not edit both.
	if legacy && hasAccess && old.Meta.UID != "" && sameJSON(raw, old.Spec["access"]) {
		delete(o.Spec, "access")
		hasAccess = false
	}
	if hasAccess {
		if raw == nil || legacy {
			return permission.ErrInvalid
		}
		var spec sdk.ResourceAccess
		if err := decodeSpec(kube.Map{"access": raw}, &spec); err != nil {
			return err
		}
		meta.Access = spec.Access
		delete(o.Spec, "access")
	}
	if old.Meta.UID != "" && hasAccess {
		unchanged := sameJSON(raw, old.Spec["access"])
		delete(old.Spec, "access")
		if sameJSON(old.Spec, o.Spec) {
			return s.service.PermissionService.SetAccess(r.Context(), currentUser(r), d.Plural, old.Meta.UID, meta.Access, meta)
		}
		if unchanged {
			meta.Access = nil
		}
	}
	if d.Plural == permission.Asset {
		return errors.New("only spec.access is writable on existing assets")
	}
	return s.saveResource(r, o, old, meta)
}

func (s *Server) saveResource(r *http.Request, o, old kube.Object, meta *database.ResourceWrite) error {
	ctx, u := r.Context(), currentUser(r)
	id := old.Meta.UID
	switch o.Kind {
	case "Page":
		var spec struct {
			Title, Visibility, Source string
			Publish                   bool
			Assets                    []sdk.AssetRef
		}
		if err := decodeSpec(o.Spec, &spec); err != nil {
			return err
		}
		vis, err := domainVisibility(spec.Visibility)
		if err != nil {
			return err
		}

		base, _ := old.Status["version"].(float64)
		_, err = s.service.PageService.Save(ctx, u, sdk.PageInput{Name: o.Meta.Name, Title: spec.Title, Source: spec.Source, Visibility: vis, Publish: spec.Publish, Assets: spec.Assets, BaseVersion: int64(base)}, meta)
		return err
	case "Namespace":
		var spec struct{ DisplayName, ItemCode, ItemName, ItemIcon string }
		if err := decodeSpec(o.Spec, &spec); err != nil && o.Spec != nil {
			return err
		}
		if spec.DisplayName == "" {
			spec.DisplayName = o.Meta.Name
		}
		definition := sdk.UpdateItemDefinitionRequest{ItemCode: spec.ItemCode, ItemName: spec.ItemName, ItemIcon: spec.ItemIcon}
		if id != "" {
			if spec.DisplayName != old.Spec["displayName"] {
				return errors.New("namespace display name is immutable")
			}
			if _, err := s.service.WorkspaceService.UpdateNamespace(workspace.WithID(ctx, id), u.ID, definition, meta); err != nil {
				return err
			}
			s.service.BrowserChanges.Publish(notification.Change{WorkspaceID: id, Resource: "workspaces", ID: id})
			return nil
		}
		_, err := s.service.WorkspaceService.CreateNamed(ctx, u.ID, o.Meta.Name, spec.DisplayName, definition, meta)
		return err
	case "Agent":
		var spec struct {
			DisplayName, Description, Instructions, Visibility string
			Manager                                            runtimeSpec
			Executors                                          []runtimeSpec
			Assets                                             []assetPin
		}
		if err := decodeSpec(o.Spec, &spec); err != nil {
			return err
		}
		if spec.DisplayName == "" {
			spec.DisplayName = o.Meta.Name
		}
		vis, err := domainVisibility(spec.Visibility)
		if err != nil {
			return err
		}
		if id != "" && spec.Visibility == "" {
			vis = ""
		}
		runtime := func(v runtimeSpec) (sdk.AgentRuntime, error) {
			device, e := s.resourceID(ctx, "devices", v.Device)
			return sdk.AgentRuntime{DeviceID: device, Harness: v.Harness, Model: v.Model}, e
		}
		config := sdk.AgentConfig{Name: spec.DisplayName, Description: spec.Description, Instructions: spec.Instructions}
		if config.Manager, err = runtime(spec.Manager); err != nil {
			return err
		}
		for _, v := range spec.Executors {
			x, e := runtime(v)
			if e != nil {
				return e
			}
			config.Executors = append(config.Executors, x)
		}
		for _, v := range spec.Assets {
			asset, e := s.resourceID(ctx, "assets", v.Name)
			if e != nil {
				return e
			}
			config.Assets = append(config.Assets, sdk.AssetRef{AssetID: asset, AssetVersion: v.Version})
		}
		if id == "" {
			if meta.Access != nil {
				vis = ""
			}
			_, err = s.service.AgentService.CreateConfiguredAgentResource(ctx, u.ID, sdk.CreateAgentRequest{ID: o.Meta.Name, AgentConfig: config, Visibility: sdk.AgentVisibility(vis), Access: meta.Access}, meta)
		} else {
			_, err = s.service.AgentService.PublishAgentVersionResource(ctx, u, id, old.Status["currentVersionId"].(string), config, meta, sdk.AgentVisibility(vis))
		}
		return err
	case "Device":
		var spec struct {
			DisplayName, Visibility string
			Harnesses               map[string]bool
		}
		if err := decodeSpec(o.Spec, &spec); err != nil {
			return err
		}
		vis, err := domainVisibility(spec.Visibility)
		if err != nil {
			return err
		}
		if id != "" && spec.Visibility == "" {
			vis = ""
		}
		if spec.DisplayName == "" {
			spec.DisplayName = o.Meta.Name
		}
		if len(spec.DisplayName) > 255 {
			return errors.New("device name too long")
		}
		if id == "" {
			if len(spec.Harnesses) > 0 {
				return errors.New("enable harnesses after device registration")
			}
			if meta.Access != nil {
				vis = ""
			}
			_, err = s.service.DeviceService.CreateDeviceResource(ctx, u.ID, sdk.CreateDeviceRequest{Name: spec.DisplayName, Visibility: sdk.DeviceVisibility(vis), Access: meta.Access}, meta)
			return err
		}
		prev, _ := old.Spec["harnesses"].(map[string]bool)
		for key, v := range prev {
			if next, ok := spec.Harnesses[key]; ok && v == next {
				delete(spec.Harnesses, key)
			}
		}
		return s.service.DeviceService.UpdateDeviceResource(ctx, u, id, spec.DisplayName, sdk.DeviceVisibility(vis), spec.Harnesses, meta)
	case "Item":
		var spec struct{ Title, Body, Conversation string }
		if err := decodeSpec(o.Spec, &spec); err != nil {
			return err
		}
		if id == "" {
			_, err := s.service.ItemService.CreateResource(ctx, u, sdk.CreateIssueRequest{Title: spec.Title, Body: spec.Body, ConversationID: spec.Conversation}, meta)
			return err
		}
		if spec.Conversation != old.Spec["conversation"] {
			return errors.New("use the conversation subresource for binding")
		}
		n, err := issueID(id)
		if err != nil {
			return err
		}
		_, err = s.service.ItemService.EditResource(ctx, u, nil, n, sdk.IssueBodyRequest{BaseVersion: int64(old.Status["version"].(float64)), Body: spec.Body}, spec.Title, meta)
		return err
	}
	return fmt.Errorf("unsupported kind %s", o.Kind)
}
