package cli

import (
	"errors"
	"os"

	"github.com/memory-co/agentuse/server/internal/service/channel"
)

// The child has no database handle or listening socket. Reserve stdout for
// framing and divert any third party SDK initialization output to stderr.
func runChannel(args []string) error {
	if len(args) != 3 || args[0] != "run" || args[1] != "--id" || args[2] == "" {
		return errors.New("expected channel run --id <id>")
	}
	pipe := os.Stdout
	os.Stdout = os.Stderr
	defer func() { os.Stdout = pipe }()
	return channel.RunWorker(args[2], os.Stdin, pipe)
}
