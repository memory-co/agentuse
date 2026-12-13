package run

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/client/internal/service/harness"
	"github.com/memory-co/agentuse/internal/adapterarchive"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
)

func (d *endpointConnection) syncHarnesses(ctx context.Context) error {
	ctx, stop := context.WithTimeout(ctx, time.Minute)
	defer stop()
	channel, identity, err := securews.Authenticate(ctx, d.cfg.Server, d.cfg.Credentials)
	if err != nil {
		return err
	}
	defer channel.Close()
	if !identity.ManagedHarnesses || identity.DeviceID != d.cfg.DeviceID ||
		workspace.OrDefault(identity.WorkspaceID) != workspace.OrDefault(d.cfg.WorkspaceID) {
		return fmt.Errorf("Server does not provide a catalog for this device")
	}
	list, err := harnessRequest(ctx, channel, "list", "")
	if err != nil {
		return err
	}
	d.mu.Lock()
	previous := d.adapters
	d.mu.Unlock()
	adapters := make(map[string]harness.Adapter, len(list.HarnessPackages))
	for _, p := range list.HarnessPackages {
		if p.HarnessID == "" || adapterarchive.BuiltinName(p.Name) || d.cfg.Harness.Disabled(p.Name) ||
			(len(p.Platforms) != 0 && !slices.Contains(p.Platforms, runtime.GOOS)) {
			continue
		}
		key := d.packageKey(p.HarnessID)
		adapter := previous[p.Name]
		var err error
		if adapter.Revision != p.Revision || adapter.PackageKey != key {
			adapter, err = d.cfg.Harness.ManagedAdapter(p, key)
		}
		if err != nil {
			var reply protocol.Message
			reply, err = harnessRequest(ctx, channel, "download", p.VersionID)
			if err == nil {
				adapter, err = d.cfg.Harness.Install(p, reply.HarnessArchive, key)
			}
		}
		if err != nil {
			d.log.Printf("install harness %s %s: %v", p.Name, p.Version, err)
		} else {
			err = harness.AvailableAdapter(adapter)
		}
		if err != nil {
			if old := previous[p.Name]; old.PackageKey == key && harness.AvailableAdapter(old) == nil {
				adapters[p.Name] = old
			}
			continue
		}
		adapters[p.Name] = adapter
	}
	d.mu.Lock()
	d.adapters = adapters
	d.harnesses = harnessReport(d.builtins, adapters)
	d.mu.Unlock()
	return nil
}

func harnessReport(builtins, custom map[string]harness.Adapter) []protocol.Harness {
	report := make([]protocol.Harness, 0, len(builtins)+len(custom))
	for _, a := range builtins {
		if harness.AvailableAdapter(a) == nil {
			report = append(report, protocol.Harness{Name: a.Name})
		}
	}
	for _, a := range custom {
		report = append(report, protocol.Harness{Name: a.Name, Version: a.Version, Revision: a.Revision})
	}
	sort.Slice(report, func(i, j int) bool { return report[i].Name < report[j].Name })
	return report
}

func (d *endpointConnection) packageKey(id string) string {
	if id == "" {
		return ""
	}
	return harness.RemotePackageKey(securews.ServerID(d.cfg.Credentials.CA), workspace.OrDefault(d.cfg.WorkspaceID), id)
}

func harnessRequest(ctx context.Context, channel *securews.Channel, op, id string) (protocol.Message, error) {
	request := protocol.Message{Type: protocol.TypeHarnessPackage, ID: "harness:" + uuid.NewString(), Operation: op, HarnessVersionID: id}
	if err := channel.Write(ctx, request); err != nil {
		return protocol.Message{}, err
	}
	var reply protocol.Message
	if err := channel.Read(ctx, &reply); err != nil {
		return reply, err
	}
	if reply.Type != request.Type || reply.ID != request.ID || reply.Operation != op || reply.Status != protocol.AckOK {
		return reply, fmt.Errorf("harness %s request failed: %s", op, reply.Error)
	}
	return reply, nil
}

func (d *endpointConnection) resolveHarness(name, revision, key string) (harness.Adapter, error) {
	d.mu.Lock()
	builtin, selected := d.builtins[name], d.adapters[name]
	d.mu.Unlock()
	if key == "" && builtin.Path != "" {
		return builtin, harness.AvailableAdapter(builtin)
	}
	if key == "" || revision == "" {
		return harness.Adapter{}, fmt.Errorf("harness %s has no registered package for this delivery", name)
	}
	if selected.PackageKey == key && selected.Revision == revision {
		return selected, nil
	}
	return d.cfg.Harness.ResolveRevision(name, revision, key)
}

// Only query the current endpoint's installed adapters. No paths or arguments
// are taken from the request, and native CLI diagnostics stay on the device.
func (d *endpointConnection) queryModels(ctx context.Context, req protocol.Message) protocol.Message {
	reply := protocol.Message{Type: protocol.TypeHarnessModels, ID: req.ID, ModelHarness: req.ModelHarness, Status: protocol.AckError}
	d.mu.Lock()
	a, ok := d.builtins[req.ModelHarness]
	if !ok {
		a, ok = d.adapters[req.ModelHarness]
	}
	d.mu.Unlock()
	if ok {
		if models, err := a.Models(ctx); err == nil {
			reply.Status, reply.ModelList = protocol.AckOK, models
		}
	}
	return reply
}
