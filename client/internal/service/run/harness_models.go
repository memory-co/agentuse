package run

import (
	"context"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/memory-co/agentuse/client/internal/service/harness"
	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
)

type harnessProbe struct {
	revision       string
	catalog        *agentuse.RuntimeModels
	catalogPending bool
	pendingUsage   *agentuse.HarnessUsage
}

// Refresh new installations immediately and existing ones every 30 minutes.
// The session owns this worker; neither startup nor heartbeats wait for a CLI.
func (d *endpointConnection) watchHarnessProbes(ctx context.Context, synced <-chan struct{}) {
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	d.refreshHarnessProbes(ctx, true)
	for {
		select {
		case <-ctx.Done():
			return
		case <-synced:
			d.refreshHarnessProbes(ctx, false)
		case <-ticker.C:
			d.refreshHarnessProbes(ctx, true)
		}
	}
}

func (d *endpointConnection) refreshHarnessProbes(ctx context.Context, all bool) {
	d.mu.Lock()
	var due []harness.Adapter
	active := make(map[string]*harnessProbe, len(d.harnesses))
	for _, h := range d.harnesses {
		a, ok := d.builtins[h.Name]
		if !ok {
			a = d.adapters[h.Name]
		}
		if !slices.Contains(a.Manifest.Commands, "models") && !slices.Contains(a.Manifest.Commands, "usage") {
			continue
		}
		probe := d.harnessProbes[h.Name]
		changed := probe == nil || probe.revision != a.Revision
		if changed {
			probe = &harnessProbe{revision: a.Revision}
		}
		active[h.Name] = probe
		if changed || all {
			due = append(due, a)
		}
	}
	d.harnessProbes = active
	d.mu.Unlock()

	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, a := range due {
		if ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			// Independent queries share one schedule and one heartbeat. A
			// failed query leaves the other result and the last snapshot intact.
			catalog, _ := a.Models(ctx)
			usage, _ := a.Usage(ctx)
			d.mu.Lock()
			defer d.mu.Unlock()
			probe := active[a.Name]
			if catalog != nil && !reflect.DeepEqual(probe.catalog, catalog) {
				probe.catalog, probe.catalogPending = catalog, true
			}
			if usage != nil {
				probe.pendingUsage = usage
			}
		})
	}
	wg.Wait()
}

// Send at most one installation's bounded updates per heartbeat. Reconnects
// probe all installations again, so a lost frame won't suppress later reports.
func (d *endpointConnection) attachProbeUpdatesLocked(m *protocol.Message) {
	for _, h := range d.harnesses {
		p := d.harnessProbes[h.Name]
		if p == nil || (h.Revision != "" && h.Revision != p.revision) || (!p.catalogPending && p.pendingUsage == nil) {
			continue
		}
		if p.catalogPending {
			m.ModelUpdates = map[string]agentuse.RuntimeModels{h.Name: *p.catalog}
			p.catalogPending = false
		}
		if p.pendingUsage != nil {
			m.UsageUpdates = map[string]agentuse.HarnessUsage{h.Name: *p.pendingUsage}
			p.pendingUsage = nil
		}
		return
	}
}
