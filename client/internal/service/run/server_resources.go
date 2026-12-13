package run

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/memory-co/agentuse/client/internal/fileutil"
	"github.com/memory-co/agentuse/client/internal/service/harness"
	"github.com/memory-co/agentuse/internal/adapterarchive"
	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
)

func (d *endpointConnection) resolveResources(ctx context.Context, p protocol.ConversationMessage) (Request, error) {
	root := filepath.Join(d.cfg.RunService.Sessions.Root, d.cfg.EndpointID, p.ConversationID, ".server", "agents")
	if !fileutil.Segment(p.AgentVersionID) {
		return Request{}, fileutil.ErrInvalid
	}
	path := filepath.Join(root, p.AgentVersionID+".json")
	client := agentuse.New(d.cfg.Server, d.ticket(p.Key())).WithWorkspace(d.cfg.WorkspaceID)
	client.HTTPClient = &http.Client{Timeout: time.Minute, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	var version agentuse.AgentVersion
	raw, err := os.ReadFile(path)
	if err == nil {
		if err = json.Unmarshal(raw, &version); err != nil {
			return Request{}, err
		}
	} else if os.IsNotExist(err) {
		v, e := client.GetAgentVersion(ctx, "", p.AgentID, p.AgentVersionID)
		if e != nil {
			return Request{}, e
		}
		version = *v
	} else {
		return Request{}, err
	}
	if version.ID != p.AgentVersionID || version.AgentID != p.AgentID || !fileutil.Segment(p.Harness) || len(version.Assets) > 64 {
		return Request{}, fmt.Errorf("Agent version identity mismatch")
	}
	matches := func(runtime agentuse.AgentRuntime) bool {
		return (d.cfg.DeviceID == "" || runtime.DeviceID == d.cfg.DeviceID) &&
			runtime.Harness == p.Harness && runtime.Model == p.Model
	}
	if !matches(version.Manager) && !slices.ContainsFunc(version.Executors, matches) {
		return Request{}, fmt.Errorf("assigned runtime is not in the fixed Agent version for this device")
	}
	if err = fileutil.WriteJSON(path, version); err != nil {
		return Request{}, err
	}
	key := d.packageKey(p.HarnessID)
	pinnedKey := key
	if adapterarchive.BuiltinName(p.Harness) {
		pinnedKey = harness.BuiltinPackageKey
	} else if key == "" {
		return Request{}, fmt.Errorf("harness %s has no registered package for this delivery", p.Harness)
	}
	request := Request{resourceToken: d.ticket(p.Key()), Harness: p.Harness, Model: p.Model, AgentInstructions: version.Instructions}
	// Existing sessions own their resource snapshot; metadata/API caches are only
	// needed when preparing a fresh address, not every subsequent send.
	sessions, err := d.cfg.RunService.Sessions.Sessions(ctx, d.cfg.EndpointID, p.ConversationID)
	if err != nil {
		return request, err
	}
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].LastUsedAt > sessions[j].LastUsedAt })
	for _, saved := range sessions {
		if p.ResumeSessionID != "" && saved.ID != p.ResumeSessionID {
			continue
		}
		if saved.AgentID == p.AgentID && saved.AgentVersionID == p.AgentVersionID && saved.Harness == p.Harness &&
			saved.HarnessPackageKey == pinnedKey &&
			(saved.Status == "idle" || saved.Status == "running") {
			if _, err := os.Stat(filepath.Join(d.sessionDir(saved), "events.jsonl")); err == nil {
				request.adapter, err = d.cfg.Harness.ResolveRevision(saved.Harness, saved.HarnessRevision, saved.HarnessPackageKey)
				request.sessionID = saved.ID
				return request, err
			}
		}
	}
	if p.ResumeSessionID != "" {
		return request, fmt.Errorf("cannot resume decision: original session is unavailable")
	}
	request.adapter, err = d.resolveHarness(p.Harness, p.HarnessRevision, key)
	if err != nil {
		return request, err
	}
	seen := map[string]bool{}
	for _, ref := range version.Assets {
		if !fileutil.Segment(ref.AssetID) || ref.AssetVersion < 1 || seen[ref.AssetID] {
			return request, fmt.Errorf("invalid fixed asset references")
		}
		seen[ref.AssetID] = true
		v, err := client.GetAssetVersion(ctx, "", ref.AssetID, ref.AssetVersion)
		if err != nil {
			return request, err
		}
		if v.AssetID != ref.AssetID || v.Version != ref.AssetVersion {
			return request, fmt.Errorf("asset version identity mismatch")
		}
		request.assets = append(request.assets, *v)
	}
	return request, nil
}
