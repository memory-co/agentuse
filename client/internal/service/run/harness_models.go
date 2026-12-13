package run

import (
	"context"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/memory-co/agentuse/client/internal/service/harness"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
)

type modelProbe struct {
	revision string
	catalog  *agentuse.RuntimeModels
	pending  bool
}

// Refresh new installations immediately and existing ones every 30 minutes.
// The session owns this worker; neither startup nor heartbeats wait for a CLI.
func (d *endpointConnection) watchModels(ctx context.Context, synced <-chan struct{}) {
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	d.refreshModels(ctx, true)
	for {
		select {
		case <-ctx.Done():
			return
		case <-synced:
			d.refreshModels(ctx, false)
		case <-ticker.C:
			d.refreshModels(ctx, true)
		}
	}
}

func (d *endpointConnection) refreshModels(ctx context.Context, all bool) {
	d.mu.Lock()
	var due []harness.Adapter
	active := make(map[string]*modelProbe, len(d.harnesses))
	for _, h := range d.harnesses {
		a, ok := d.builtins[h.Name]
		if !ok {
			a = d.adapters[h.Name]
		}
		if !slices.Contains(a.Manifest.Commands, "models") {
			continue
		}
		probe := d.modelProbes[h.Name]
		changed := probe == nil || probe.revision != a.Revision
		if changed {
			probe = &modelProbe{revision: a.Revision}
		}
		active[h.Name] = probe
		if changed || all {
			due = append(due, a)
		}
	}
	d.modelProbes = active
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
			catalog, err := a.Models(ctx)
			if err != nil {
				return
			}
			d.mu.Lock()
			defer d.mu.Unlock()
			probe := active[a.Name]
			if !reflect.DeepEqual(probe.catalog, catalog) {
				probe.catalog, probe.pending = catalog, true
			}
		})
	}
	wg.Wait()
}

// Attach at most one bounded catalog per frame. A reconnect re-probes all
// adapters, so a lost frame cannot permanently suppress an update.
func (d *endpointConnection) modelUpdateLocked() map[string]agentuse.RuntimeModels {
	for _, h := range d.harnesses {
		p := d.modelProbes[h.Name]
		if p != nil && p.pending && (h.Revision == "" || h.Revision == p.revision) {
			p.pending = false
			return map[string]agentuse.RuntimeModels{h.Name: *p.catalog}
		}
	}
	return nil
}
