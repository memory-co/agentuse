// agentuse-proxy exposes explicitly configured device-local HTTP ports.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/memory-co/agentuse/internal/clientprofile"
	"github.com/memory-co/agentuse/internal/command"
	"github.com/memory-co/agentuse/internal/proxywire"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/version"
	"github.com/memory-co/agentuse/internal/workspace"
)

type forwards map[string]string

func (f forwards) String() string { return fmt.Sprint(map[string]string(f)) }

func (f forwards) Set(value string) error {
	name, address, ok := strings.Cut(value, "=")
	if !ok || !proxywire.ValidName(name) || len(f) >= proxywire.MaxForwards {
		return errors.New("expected a unique NAME=PORT or NAME=LOOPBACK:PORT (up to 32 forwards)")
	}
	if _, exists := f[name]; exists {
		return fmt.Errorf("duplicate forward %q", name)
	}
	if port, err := strconv.ParseUint(address, 10, 16); err == nil && port != 0 {
		address = net.JoinHostPort("127.0.0.1", strconv.FormatUint(port, 10))
	}
	dst, err := netip.ParseAddrPort(address)
	if err != nil || dst.Port() == 0 || dst.Addr().Zone() != "" ||
		(dst.Addr().Unmap() != netip.AddrFrom4([4]byte{127, 0, 0, 1}) && dst.Addr() != netip.IPv6Loopback()) {
		return errors.New("forward target requires 127.0.0.1 or ::1 and a nonzero TCP port")
	}
	f[name] = netip.AddrPortFrom(dst.Addr().Unmap(), dst.Port()).String()
	return nil
}

func main() {
	ctx, stop := command.SignalContext()
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Print(err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	fs := command.NewFlags("agentuse-proxy")
	var defaults settings
	managed := fs.Bool("managed", false, "run under AgentUse Client until its stdin pipe closes")
	path := fs.String("config", "", "YAML proxy configuration; forwards reload automatically")
	fs.StringVar(&defaults.Profile, "profile", "", "registered Client profile name or YAML path")
	fs.StringVar(&defaults.Binding, "binding", "", "expected Client registration for managed ports")
	fs.IntVar(&defaults.WindowMiB, "stream-window-mib", proxywire.DefaultWindowMiB, "maximum receive window per stream in MiB")
	fs.IntVar(&defaults.MaxStreams, "max-streams", proxywire.DefaultStreams, "maximum concurrent local connections")
	showProtocol := fs.Bool("protocol", false, "print the supported proxy protocol")
	showVersion := fs.Bool("version", false, "print the binary version")
	defaults.Forwards = make(forwards)
	fs.Var(defaults.Forwards, "forward", "NAME=PORT or NAME=LOOPBACK:PORT (repeatable)")
	if err := command.Parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected positional arguments; use --help for usage")
	}
	if *showProtocol {
		fmt.Println(proxywire.Protocol)
		return nil
	}
	if *showVersion {
		fmt.Println(version.Version)
		return nil
	}
	if *managed {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			cancel()
		}()
	}
	loader := settingsLoader{path: *path, defaults: defaults, flags: fs}
	cfg, err := loader.load()
	if err != nil {
		return err
	}
	config, err := proxywire.Config(cfg.WindowMiB, cfg.MaxStreams)
	if err != nil {
		return err
	}
	source := newForwardSource(cfg.Forwards)
	if *path != "" {
		watch, cancel := context.WithCancel(ctx)
		defer cancel()
		go source.watch(watch, loader, cfg)
	}
	backoff := time.Second
	for ctx.Err() == nil {
		online, err := connect(ctx, cfg, source, config, *path != "", *managed)
		if ctx.Err() != nil {
			return nil
		}
		if online {
			backoff = time.Second
		}
		log.Printf("proxy connection ended: %v", err)
		timer := time.NewTimer(backoff + time.Duration(rand.Int64N(int64(backoff/4))))
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		backoff = min(backoff*2, 30*time.Second)
	}
	return nil
}

func connect(ctx context.Context, cfg settings, source *forwardSource, config *yamux.Config, reload, managed bool) (bool, error) {
	p, err := clientprofile.Read(cfg.Profile)
	if err != nil {
		return false, err
	}
	if managed && cfg.Binding != p.ID()+"/"+p.DeviceID {
		return false, errors.New("managed profile changed, restart Client")
	}
	creds, err := p.Credentials()
	if err != nil {
		return false, err
	}
	c, result, err := securews.AuthenticateEndpoint(ctx, p.ServerURL, creds, proxywire.Endpoint())
	if err != nil {
		return false, err
	}
	defer c.Close()
	if result.DeviceID != p.DeviceID || workspace.OrDefault(result.WorkspaceID) != p.WorkspaceID {
		return false, securews.ErrCredential
	}
	register, cancel := context.WithTimeout(ctx, proxywire.DialTimeout)
	defer cancel()
	c.Limit = 8 << 10
	targets := snapshot(nil, *source.current.Load(), 1)
	registration := targets.registration(reload)
	registration.Managed = managed
	if err := c.Write(register, registration); err != nil {
		return false, err
	}
	var response proxywire.Registered
	if err := c.Read(register, &response); err != nil {
		return false, err
	}
	if !response.OK {
		return false, errors.New("forward registration rejected")
	}
	tunnel, err := yamux.Server(c.Stream(), config)
	if err != nil {
		return false, err
	}
	defer tunnel.Close()
	stop := context.AfterFunc(ctx, func() { tunnel.Close() })
	defer stop()
	state := newConnectedForwards(targets, response.Reload)
	if reload && response.Reload {
		control, err := tunnel.OpenStream()
		if err != nil {
			return false, err
		}
		defer control.Close()
		go func() {
			if err := state.reload(ctx, tunnel.CloseChan(), source, control); err != nil {
				log.Printf("proxy configuration channel ended: %v", err)
				tunnel.Close()
			}
		}()
	} else if reload {
		log.Print("Server does not support hot reload; configuration changes will apply on reconnect")
	}
	log.Printf("connected to %s as %s/%s, forwards: %s", p.ServerURL, result.WorkspaceID, result.DeviceID, strings.Join(registration.Names, ", "))
	slots := make(chan struct{}, cfg.MaxStreams)
	for {
		stream, err := tunnel.AcceptStream()
		if err != nil {
			return true, err
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				serveForward(ctx, stream, state)
			}()
		default:
			stream.Close()
		}
	}
}

func serveForward(ctx context.Context, stream net.Conn, targets *connectedForwards) {
	defer stream.Close()
	deadline := time.Now().Add(proxywire.DialTimeout)
	_ = stream.SetDeadline(deadline)
	name, err := proxywire.ReadName(stream)
	if err != nil {
		return
	}
	address, ok := targets.lookup(stream, name)
	if !ok {
		_ = proxywire.WriteDialResult(stream, false)
		return
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	local, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		_ = proxywire.WriteDialResult(stream, false)
		return
	}
	defer local.Close()
	if proxywire.WriteDialResult(stream, true) != nil || stream.SetDeadline(time.Time{}) != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(local, stream)
		_ = local.Close()
		close(done)
	}()
	_, _ = io.Copy(stream, local)
	_ = stream.Close()
	_ = local.Close()
	<-done
}
