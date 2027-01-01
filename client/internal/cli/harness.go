package cli

import (
	"context"
	"os"
	"os/exec"

	"github.com/memory-co/agentuse/client/internal/service/endpoint"
	"github.com/memory-co/agentuse/client/internal/service/harness"
	"github.com/memory-co/agentuse/internal/command"
)

const harnessUsage = `agentuse harness
  list [-json] | install ZIP | models NAME
  init | send | status | cancel | reply | usage NAME [ARGS...]
  context [--path PATH] [--run RUN] COMMAND
`

func Harness(args []string) int {
	if len(args) > 0 && args[0] == "context" {
		return command.ExitCode(contextCommand(args[1:], os.Getenv("AGENTUSE_CONTEXT") != "" && !(len(args) > 1 && args[1] == "enter")))
	}
	commands := []command.Command{
		{Name: "list", Run: runHarnesses},
		{Name: "install", Run: func(args []string) error {
			if len(args) != 1 {
				return command.UsageErr("agentuse harness install ZIP")
			}
			return runHarnesses([]string{"--install", args[0]})
		}},
	}
	for _, verb := range []string{"models", "init", "send", "status", "cancel", "reply", "usage"} {
		commands = append(commands, command.Command{Name: verb, Run: func(args []string) error {
			if len(args) == 0 || args[0] == "--help" {
				return command.UsageErr("agentuse harness %s NAME [ARGS...]", verb)
			}
			s := harness.Service{Root: harness.HarnessRoot(harness.Config{ConfigPath: endpoint.DefaultPath()})}
			a, err := s.Resolve(args[0])
			if err != nil {
				return err
			}
			ctx, stop := command.SignalContext()
			defer stop()
			return runAdapter(ctx, a, verb, args[1:])
		}})
	}
	return command.Dispatch("agentuse harness", harnessUsage, args, commands)
}

func runAdapter(ctx context.Context, a harness.Adapter, verb string, args []string) error {
	if verb == "models" && len(args) == 0 {
		result, err := a.Models(ctx)
		if err != nil {
			return err
		}
		return command.PrintJSON(os.Stdout, result)
	}
	cmd := exec.CommandContext(ctx, a.Path, append([]string{verb}, args...)...)
	cmd.Env = append(os.Environ(), a.Env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
