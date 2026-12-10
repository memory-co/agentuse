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
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/memory-co/agentuse/internal/command"
	"github.com/memory-co/agentuse/internal/proxywire"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/version"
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
	server := fs.String("server", os.Getenv("AGENTUSE_SERVER"), "registered AgentUse Server URL")
	credential := fs.String("credentials", "", "path to the registered device's device.json")
	window := fs.Int("stream-window-mib", proxywire.DefaultWindowMiB, "maximum receive window per stream in MiB")
	limit := fs.Int("max-streams", proxywire.DefaultStreams, "maximum concurrent local connections")
	showVersion := fs.Bool("version", false, "print the binary version")
	targets := forwards{}
	fs.Var(targets, "forward", "NAME=PORT or NAME=LOOPBACK:PORT (repeatable)")
	if err := command.Parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected positional arguments; use --help for usage")
	}
	if *showVersion {
		fmt.Println(version.Version)
		return nil
	}
	u, err := url.Parse(*server)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return errors.New("a valid --server HTTP(S) URL is required")
	}
	if *credential == "" || len(targets) == 0 {
		return errors.New("--credentials and at least one --forward are required")
	}
	config, err := proxywire.Config(*window, *limit)
	if err != nil {
		return err
	}

	names := make([]string, 0, len(targets))
	for name := range targets {
		names = append(names, name)
	}
	slices.Sort(names)
	backoff := time.Second
	for ctx.Err() == nil {
		online, err := connect(ctx, *server, *credential, targets, names, config, *limit)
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

func connect(ctx context.Context, server, credential string, targets forwards, names []string, config *yamux.Config, limit int) (bool, error) {
	creds, err := securews.LoadCredentials(credential)
	if err != nil {
		return false, err
	}
	c, result, err := securews.AuthenticateEndpoint(ctx, server, creds, proxywire.Endpoint())
	if err != nil {
		return false, err
	}
	defer c.Close()
	register, cancel := context.WithTimeout(ctx, proxywire.DialTimeout)
	defer cancel()
	c.Limit = 8 << 10
	if err := c.Write(register, proxywire.Registration{Names: names}); err != nil {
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
	log.Printf("connected to %s as %s/%s, forwards: %s", server, result.WorkspaceID, result.DeviceID, strings.Join(names, ", "))
	slots := make(chan struct{}, limit)
	for {
		stream, err := tunnel.AcceptStream()
		if err != nil {
			return true, err
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				serveForward(ctx, stream, targets)
			}()
		default:
			stream.Close()
		}
	}
}

func serveForward(ctx context.Context, stream net.Conn, targets forwards) {
	defer stream.Close()
	deadline := time.Now().Add(proxywire.DialTimeout)
	_ = stream.SetDeadline(deadline)
	name, err := proxywire.ReadName(stream)
	if err != nil {
		return
	}
	address, ok := targets[name]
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
