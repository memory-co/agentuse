// Package server exposes the control-plane role to the unified executable.
package server

import (
	"context"

	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/server/internal/cli"
)

func Main(args []string) int { return cli.Main(args) }
func Start(ctx context.Context, args []string, allowUpgrade bool, self securews.Enrollment, profiles string, ready chan<- struct{}, infra bool) error {
	return cli.Start(ctx, args, allowUpgrade, self, profiles, ready, infra)
}
