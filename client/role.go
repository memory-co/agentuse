// Package client exposes upstream connections and local execution.
package client

import (
	"context"
	"path/filepath"

	"github.com/memory-co/agentuse/client/internal/cli"
	"github.com/memory-co/agentuse/client/internal/machine"
	"github.com/memory-co/agentuse/client/internal/service/endpoint"
	"github.com/memory-co/agentuse/client/internal/service/setting"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
)

type Settings = setting.Settings

func Main(args []string) int    { return cli.Main(args) }
func Harness(args []string) int { return cli.Harness(args) }
func Start(ctx context.Context, profiles string, allowUpgrade, showUI bool) error {
	return cli.Start(ctx, []string{"--config", profiles}, allowUpgrade, showUI)
}
func Config(profiles string) (*setting.Service, error) {
	return setting.NewWithProfiles(filepath.Join(filepath.Dir(profiles), "setting.yaml"), profiles)
}
func Identity(ctx context.Context, profiles string) (securews.Enrollment, error) {
	return machine.Enrollment(ctx, profiles, workspace.DefaultID)
}

func ConnectedProfiles(path string, cfg Settings) (int, error) {
	items, err := (endpoint.Service{Path: path}).Registrations()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, ep := range items {
		if ep.Name != "self" && ep.DeviceID != "" && cfg.Selects(ep.Name) {
			n++
		}
	}
	return n, nil
}
