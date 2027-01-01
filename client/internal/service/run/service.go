package run

import (
	"cmp"
	"context"
	"errors"
	"log"
	"net/http"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/memory-co/agentuse/client/internal/service/endpoint"
	"github.com/memory-co/agentuse/client/internal/service/harness"
	"github.com/memory-co/agentuse/client/internal/service/session"
	"github.com/memory-co/agentuse/client/internal/service/setting"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

type endpointWorker struct {
	run    *endpointConnection
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// Service owns all endpoint connections. Metadata and execution capacity are
// shared across workers; one connection's failure does not stop other endpoints.
type Service struct {
	metrics             *sdk.DeviceMetrics // immutable snapshot guarded by localMu
	network             deviceNetwork
	Upgrade             func(context.Context, string, func() error) error
	upgradeInProgress   atomic.Bool
	upgradeGate         sync.RWMutex
	ipcClosed           bool
	contextAdapters     sync.Map
	ipcMu               sync.Mutex
	ipcServer           *http.Server
	ipcAddress          string
	FailOnEndpointError bool
	Path                string
	fileMu              sync.Mutex
	Sessions            *session.Service
	Settings            *setting.Service
	mu                  sync.Mutex
	workers             map[string]*endpointWorker
	slots               chan struct{}
	Endpoints           *endpoint.Service
	Harness             *harness.Service
	localMu             sync.Mutex
	localRuns           map[string]*localExecution
	localCtx            context.Context
	localCancel         context.CancelFunc
	localWG             sync.WaitGroup
	log                 *log.Logger
}

type Dependencies struct {
	Endpoints *endpoint.Service
	Settings  *setting.Service
	Sessions  *session.Service
	Harness   *harness.Service
}

func New(d Dependencies) *Service {
	if d.Endpoints == nil {
		d.Endpoints = &endpoint.Service{}
	}
	m := &Service{Path: d.Endpoints.Path, Endpoints: d.Endpoints, Settings: d.Settings, Sessions: d.Sessions, Harness: d.Harness, workers: map[string]*endpointWorker{}, slots: make(chan struct{}, min(8, max(2, runtime.NumCPU()))), log: log.Default()}
	m.localCtx, m.localCancel = context.WithCancel(context.Background())
	m.localRuns = map[string]*localExecution{}
	m.Sessions.Protected = m.pendingConversation
	return m
}
func (s *Service) Snapshot() any {
	s.mu.Lock()
	defer s.mu.Unlock()
	eps := []map[string]any{}
	running := s.localActiveCount()
	localCount := 0
	s.localMu.Lock()
	for _, active := range s.localRuns {
		if active.session.EndpointID == endpoint.LocalID {
			localCount++
		}
	}
	s.localMu.Unlock()
	eps = append(eps, map[string]any{"endpoint_id": endpoint.LocalID, "state": endpoint.LocalID, "active_sessions": localCount})
	for id, w := range s.workers {
		online := false
		if w.run != nil {
			w.run.mu.Lock()
			online = w.run.conn != nil
			w.run.mu.Unlock()
		}
		n := 0
		s.localMu.Lock()
		for _, active := range s.localRuns {
			if active.session.EndpointID == id {
				n++
			}
		}
		s.localMu.Unlock()
		state := "offline"
		if online {
			state = "online"
		}
		if w.err != nil {
			state = "error"
		}
		eps = append(eps, map[string]any{"endpoint_id": id, "state": state, "active_sessions": n})
	}
	return map[string]any{"endpoints": eps, "active_sessions": running}
}
func (s *Service) Harnesses() any {
	items, err := (harness.Service{Root: s.Harness.Root}).Probe()
	if err != nil {
		items, _ = s.Harness.Probe()
	}
	s.mu.Lock()
	workers := make([]*endpointConnection, 0, len(s.workers))
	for _, worker := range s.workers {
		if worker.run != nil {
			workers = append(workers, worker.run)
		}
	}
	s.mu.Unlock()
	for _, worker := range workers {
		worker.mu.Lock()
		for _, adapter := range worker.adapters {
			items = append(items, harness.HarnessInfo{Name: adapter.Name, Path: adapter.Path,
				Version: adapter.Version, Revision: adapter.Revision, Found: true,
				Server: worker.cfg.Server, WorkspaceID: worker.cfg.WorkspaceID})
		}
		worker.mu.Unlock()
	}
	slices.SortFunc(items, func(a, b harness.HarnessInfo) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Server, b.Server), cmp.Compare(a.WorkspaceID, b.WorkspaceID))
	})
	return items
}

func (s *Service) Run(ctx context.Context) error {
	defer s.Close()
	if _, err := s.ensureContextIPC(); err != nil {
		return err
	}
	defer func() {
		s.mu.Lock()
		all := []*endpointWorker{}
		for _, w := range s.workers {
			w.cancel()
			all = append(all, w)
		}
		s.mu.Unlock()
		for _, w := range all {
			<-w.done
		}
	}()

	endpoints, err := s.Endpoints.List()
	if err != nil {
		return err
	}
	settings := s.Settings.Get()
	if slices.ContainsFunc(endpoints, func(p endpoint.Profile) bool {
		return !p.IsLocal() && p.Name != "self" && p.DeviceID != "" && settings.Selects(p.Name)
	}) {
		s.startDeviceNetwork(publicIPClient)
	} else {
		s.startDeviceNetwork(nil)
	}
	failures := make(chan error, len(endpoints))
	s.mu.Lock()
	for _, ep := range endpoints {
		if ep.IsLocal() || ep.DeviceID == "" || !settings.Selects(ep.Name) {
			continue
		}
		id := ep.ID()
		wctx, cancel := context.WithCancel(ctx)
		worker := &endpointWorker{cancel: cancel, done: make(chan struct{})}
		s.workers[id] = worker
		go func() {
			defer close(worker.done)
			credentials, err := ep.Credentials()
			if err == nil {
				cfg := Config{ProfileName: ep.Name, DisableDevicePorts: slices.Contains(settings.DisableDevicePorts, ep.Name), Credentials: credentials, ConfigPath: s.Path, Server: ep.ServerURL, WorkspaceID: ep.WorkspaceID, DeviceID: ep.DeviceID, EndpointID: id, Settings: settings, RunService: s, Slots: s.slots, Sessions: s.Sessions, Harness: s.Harness}
				var connection *endpointConnection
				connection, err = newConnection(cfg, nil)
				if err == nil {
					s.mu.Lock()
					worker.run = connection
					s.mu.Unlock()
					err = connection.Run(wctx)
				}
			}
			if err != nil && !errors.Is(err, context.Canceled) {
				s.mu.Lock()
				worker.err = err
				s.mu.Unlock()
				s.log.Printf("endpoint %s: %v", id, err)
				failures <- err
			}
		}()
	}
	workerCount := len(s.workers)
	s.mu.Unlock()
	if workerCount > 0 {
		s.localWG.Go(s.sampleDeviceMetrics)
	}
	cleanup := time.NewTicker(time.Minute)
	defer cleanup.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-failures:
			if s.FailOnEndpointError && workerCount == 1 {
				return err
			}
		case <-cleanup.C:
			if q := settings.Session.Quota; q != nil {
				if _, err := s.Sessions.ReclaimToLimit(ctx, q.MaxBytes); err != nil {
					s.log.Printf("quota: %v", err)
				}
			}
		}
	}
}
