// Command agentuse runs the control plane, upstream client or both.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/memory-co/agentuse/client"
	infra "github.com/memory-co/agentuse/infractl/cli"
	"github.com/memory-co/agentuse/internal/command"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/server"
	"gopkg.in/yaml.v3"
)

const usage = `AgentUse
  start [--config PROFILES] [Server flags]
  status | stop | restart | config | upgrade | version
  server   enable | disable | status | login | user | database
  client   status | register | profile | ui | proxy | conversation | page
  harness  list | install | models | init | send | status | cancel | reply | usage | context
  infra    info | capabilities | verify | regions | list | get | apply | start | restart | stop | delete

Server: server.enabled in ~/.agentuse/setting.yaml.
Upstreams: registered profiles selected by profiles (default: all).
`

func main() { os.Exit(dispatch(os.Args[1:])) }

func dispatch(args []string) int {
	if len(args) == 0 {
		return command.Dispatch("agentuse", usage, args, nil)
	}
	group, rest := args[0], args[1:]
	if group == "server" && len(rest) == 1 && (rest[0] == "enable" || rest[0] == "disable") {
		return command.ExitCode(configure(group, rest[0] == "enable"))
	}
	switch group {
	case "--protocol":
		return client.Main(args)
	case "server":
		if len(rest) == 1 && rest[0] == "status" {
			return command.ExitCode(control("agentuse", "status"))
		}
		return server.Main(rest)
	case "upgrade":
		return server.Main(args)
	case "client":
		if len(rest) > 0 && rest[0] == "proxy" {
			return command.ExitCode(proxy(rest[1:]))
		}
		return client.Main(rest)
	case "harness":
		return client.Harness(rest)
	case "infra":
		return infra.Main(rest)
	case "status", "stop", "restart":
		if len(rest) > 0 {
			return command.ExitCode(command.UsageErr("agentuse %s", group))
		}
		return command.ExitCode(control("agentuse", group))
	case "config":
		return command.ExitCode(configure("", false))
	case "start":
		return command.ExitCode(start(rest))
	}
	return command.Dispatch("agentuse", usage, args, nil)
}

func profilesPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".agentuse", "profiles")
}
func configure(group string, enabled bool) error {
	s, err := client.Config(profilesPath())
	if err != nil {
		return err
	}
	v := s.Get()
	switch group {
	case "server":
		v.Server.Enabled = enabled
	default:
		return yaml.NewEncoder(os.Stdout).Encode(v)
	}
	if err = s.Save(v); err != nil {
		return err
	}
	fmt.Printf("%s.enabled=%t (%s), restart to apply\n", group, enabled, s.Path)
	return nil
}

type options struct {
	profiles   string
	serverArgs []string
}

func parse(args []string) (options, error) {
	opt := options{profiles: profilesPath()}
	for len(args) > 0 {
		key, val, inline := strings.Cut(args[0], "=")
		switch key {
		case "-config", "--config":
			if !inline {
				if len(args) < 2 {
					return opt, command.UsageErr("missing value for %s", key)
				}
				args = args[1:]
				val = args[0]
			}
			if val == "" || strings.HasPrefix(val, "-") {
				return opt, command.UsageErr("invalid value for %s", key)
			}
			opt.profiles = filepath.Clean(val)
		default:
			opt.serverArgs = append(opt.serverArgs, args[0])
		}
		args = args[1:]
	}
	return opt, nil
}
func start(args []string) error {
	opt, err := parse(args)
	if err != nil {
		return err
	}
	for _, arg := range opt.serverArgs {
		if arg == "--help" || arg == "-h" {
			fmt.Print(usage)
			return server.Start(context.Background(), []string{"--help"}, false, securews.Enrollment{}, "", nil, false)
		}
	}
	parent, stop := command.SignalContext()
	defer stop()
	for {
		s, err := client.Config(opt.profiles)
		if err != nil {
			return err
		}
		cfg := s.Get()
		srv := cfg.Server.Enabled
		n, err := client.ConnectedProfiles(opt.profiles, cfg)
		cli := n > 0
		if err != nil {
			return err
		}
		if !srv && len(opt.serverArgs) > 0 {
			return command.UsageErr("server.enabled is false, cannot use Server option %q", opt.serverArgs[0])
		}
		serverArgs := opt.serverArgs
		if cfg.Server.Listen != "" && os.Getenv("AGENTUSE_ADDR") == "" && srv {
			serverArgs = append([]string{"--addr=" + cfg.Server.Listen}, opt.serverArgs...)
		}
		self := srv && cfg.Selects("self")
		description := fmt.Sprintf("pid=%d server=%t self=%t upstreams=%d", os.Getpid(), srv, self, n)
		restart, err := supervise(parent, "agentuse", description, func(ctx context.Context) error {
			jobs := []role{}
			var ready chan struct{}
			if self {
				ready = make(chan struct{})
			}
			allowUpgrade := os.Getenv("AGENTUSE_CONTAINER") != "1"
			if srv {
				identity, err := client.Identity(ctx, opt.profiles)
				if err != nil {
					return err
				}
				jobs = append(jobs, func(ctx context.Context) error {
					return server.Start(ctx, serverArgs, allowUpgrade && !cli, identity, opt.profiles, ready, cfg.Infra.Enabled)
				})
			}
			if !srv || cli || self {
				jobs = append(jobs, func(ctx context.Context) error {
					if ready != nil {
						select {
						case <-ready:
						case <-ctx.Done():
							return ctx.Err()
						}
					}
					return client.Start(ctx, opt.profiles, allowUpgrade && !srv, !srv || cli)
				})
			}
			return runRoles(ctx, jobs...)
		})
		if err != nil || !restart || parent.Err() != nil {
			return err
		}
		// Never replay one-shot credential recovery switches on a restart.
		kept := opt.serverArgs[:0]
		for _, a := range opt.serverArgs {
			name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
			switch name {
			case "reset-admin-token", "reset-admin-password", "recover-server-security":
				continue
			}
			kept = append(kept, a)
		}
		opt.serverArgs = kept
	}
}

type role func(context.Context) error

func runRoles(parent context.Context, jobs ...role) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	done := make(chan error, len(jobs))
	for _, job := range jobs {
		go func() { done <- job(ctx) }()
	}
	var result error
	for range jobs {
		err := <-done
		cancel()
		if err != nil && !errors.Is(err, context.Canceled) {
			result = errors.Join(result, err)
		}
	}
	return result
}
