// Package service assembles the five client services. Business logic lives in
// endpoint, setting, session, run and harness; this package owns startup wiring.
package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/memory-co/agentuse/client/internal/service/endpoint"
	"github.com/memory-co/agentuse/client/internal/service/harness"
	"github.com/memory-co/agentuse/client/internal/service/run"
	"github.com/memory-co/agentuse/client/internal/service/session"
	"github.com/memory-co/agentuse/client/internal/service/setting"
)

func LoadConfigs(path string) ([]run.Config, error) {
	if _, e := os.Stat(path); e != nil {
		return nil, e
	}
	registered, e := (endpoint.Service{Path: path}).Registrations()
	if e != nil {
		return nil, e
	}
	settings, e := setting.NewWithProfiles(filepath.Join(filepath.Dir(path), "setting.yaml"), path)
	if e != nil {
		return nil, e
	}
	out := []run.Config{}
	for _, ep := range registered {
		out = append(out, run.Config{ProfileName: ep.Name, ConfigPath: path, Server: ep.ServerURL, WorkspaceID: ep.WorkspaceID, DeviceID: ep.DeviceID, EndpointID: ep.ID(), Settings: settings.Get()})
	}
	return out, nil
}
func LoadConfig(path string) (run.Config, error) {
	all, e := LoadConfigs(path)
	if e != nil {
		return run.Config{}, e
	}
	wanted := os.Getenv("AGENTUSE_SERVER")
	if wanted != "" {
		return LoadConfigForServer(path, wanted)
	}
	for _, c := range all {
		if c.DeviceID != "" && c.Settings.Selects(c.ProfileName) {
			return c, nil
		}
	}
	if len(all) > 0 {
		return all[0], nil
	}
	return run.Config{}, fmt.Errorf("no registered profiles in %s", path)
}
func LoadConfigForServer(path, server string) (run.Config, error) {
	all, e := LoadConfigs(path)
	if e != nil {
		return run.Config{}, e
	}
	ep, e := (endpoint.Service{Path: path}).Get(server)
	if e != nil {
		return run.Config{}, e
	}
	for _, c := range all {
		if c.EndpointID == ep.ID() {
			return c, nil
		}
	}
	return run.Config{}, fmt.Errorf("server is not registered: %s", server)
}
func Register(ctx context.Context, server, pin, token, path string, expectedWorkspace ...string) (run.Config, error) {
	ep, e := (endpoint.Service{Path: path}).Register(ctx, server, pin, token, expectedWorkspace...)
	if e != nil {
		return run.Config{}, e
	}
	return LoadConfigForServer(path, ep.ID())
}

func New(path string, sessions *session.Service) (*run.Service, error) {
	settings, e := setting.NewWithProfiles(filepath.Join(filepath.Dir(path), "setting.yaml"), path)
	if e != nil {
		return nil, e
	}
	endpoints, e := (endpoint.Service{Path: path}).Snapshot()
	if e != nil {
		return nil, e
	}
	sessions.Settings = settings
	harnesses := &harness.Service{Root: harness.HarnessRoot(harness.Config{ConfigPath: path})}
	if e = harnesses.Freeze(nil); e != nil {
		return nil, e
	}
	return run.New(run.Dependencies{Endpoints: endpoints, Settings: settings, Sessions: sessions, Harness: harnesses}), nil
}
