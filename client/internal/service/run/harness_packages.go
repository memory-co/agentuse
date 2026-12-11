package run

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/client/internal/fileutil"
	"github.com/memory-co/agentuse/client/internal/service/harness"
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
		if !fileutil.Segment(p.Name) || d.cfg.Harness.Disabled(p.Name) ||
			(len(p.Platforms) != 0 && !slices.Contains(p.Platforms, runtime.GOOS)) {
			continue
		}
		adapter := previous[p.Name]
		var err error
		if adapter.Revision != p.Revision {
			adapter, err = d.cfg.Harness.ManagedAdapter(p)
		}
		if err != nil {
			var reply protocol.Message
			reply, err = harnessRequest(ctx, channel, "download", p.VersionID)
			if err == nil {
				adapter, err = d.cfg.Harness.Install(p, reply.HarnessArchive)
			}
		}
		if err != nil {
			d.log.Printf("install harness %s %s: %v", p.Name, p.Version, err)
		} else {
			err = harness.AvailableAdapter(adapter)
		}
		if err != nil {
			if old := previous[p.Name]; old.Path != "" && harness.AvailableAdapter(old) == nil {
				adapters[p.Name] = old
			}
			continue
		}
		adapters[p.Name] = adapter
	}
	report := make([]protocol.Harness, 0, len(adapters))
	for _, a := range adapters {
		report = append(report, protocol.Harness{Name: a.Name, Version: a.Version, Revision: a.Revision})
	}
	sort.Slice(report, func(i, j int) bool { return report[i].Name < report[j].Name })
	d.mu.Lock()
	d.adapters = adapters
	d.harnesses = report
	d.mu.Unlock()
	return nil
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

func (d *endpointConnection) resolveHarness(name, revision string) (harness.Adapter, error) {
	d.mu.Lock()
	managed, selected := d.managedHarnesses, d.adapters[name]
	d.mu.Unlock()
	if !managed {
		return d.cfg.Harness.Resolve(name)
	}
	if revision != "" && revision != selected.Revision {
		return d.cfg.Harness.ResolveRevision(name, revision)
	}
	if selected.Path == "" {
		return harness.Adapter{}, fmt.Errorf("harness %s has no usable Server-managed version", name)
	}
	return selected, nil
}
