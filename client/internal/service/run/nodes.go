package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/internal/protocol"
)

func nodeDrivers() []string {
	var result []string
	for _, v := range strings.Split(os.Getenv("AGENTUSE_NODE_RUNTIMES"), ",") {
		v = strings.TrimSpace(v)
		if v == "docker" || v == "podman" {
			if _, err := exec.LookPath(v); err == nil {
				result = append(result, v)
			}
		}
	}
	return result
}

func (d *endpointConnection) nodeCommand(ctx context.Context, m protocol.Message) {
	reply := protocol.Message{Type: protocol.TypeNodeResult, ID: m.ID}
	var cmd rt.Command
	dec := json.NewDecoder(bytes.NewReader(m.NodePayload))
	dec.DisallowUnknownFields()
	if dec.Decode(&cmd) != nil || cmd.NodeID == "" {
		reply.Error = "invalid node command"
	} else if cmd.Action == "inspect" {
		call, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		report, err := inspectWorkload(call, cmd)
		if err != nil {
			reply.Error = err.Error()
		} else {
			reply.NodePayload, _ = json.Marshal(report)
		}
	} else if cmd.Spec.Validate() != nil || cmd.Spec.Management != "managed" || !slices.Contains(nodeDrivers(), cmd.Spec.Provider) {
		reply.Error = "invalid or disabled node runtime"
	} else {
		call, cancel := context.WithTimeout(ctx, 285*time.Second)
		defer cancel()
		key := fmt.Sprintf("au-%x", sha256.Sum256([]byte(d.cfg.Server+"\x00"+d.cfg.WorkspaceID+"\x00"+d.cfg.DeviceID+"\x00"+cmd.NodeID)))[:27]
		g := group{prefix: key, cmd: cmd, run: runEngine(cmd.Spec.Provider)}
		result, err := g.execute(call)
		if err != nil {
			reply.Error = err.Error()
		} else {
			reply.NodePayload, _ = json.Marshal(result)
			if len(reply.NodePayload) > 256<<10 {
				reply.NodePayload = nil
				reply.Error = "node output too large"
			}
		}
	}
	_ = d.send(ctx, reply)
}

type engine func(context.Context, ...string) (string, error)
type group struct {
	prefix string
	cmd    rt.Command
	run    engine
}

type boundedOutput struct{ buf bytes.Buffer }

func (w *boundedOutput) Write(b []byte) (int, error) {
	if w.buf.Len() < 128<<10 {
		w.buf.Write(b[:min(len(b), (128<<10)-w.buf.Len())])
	}
	return len(b), nil
}

func runEngine(name string) engine {
	return func(ctx context.Context, args ...string) (string, error) {
		var buf boundedOutput
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Stdout = &buf
		if args[0] == "logs" {
			cmd.Stderr = &buf
		}
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("%s %s failed", name, args[0])
		}
		return strings.TrimSpace(buf.buf.String()), nil
	}
}

// Serialize each group independently, including local lease expiry.
var groupLocks [64]sync.Mutex
var groupLeases sync.Map

type lease struct {
	revision int64
	timer    *time.Timer
	report   rt.Report
	stopped  bool
}

func (g group) lock() *sync.Mutex { return &groupLocks[sha256.Sum256([]byte(g.prefix))[0]%64] }

func (g group) execute(ctx context.Context) (rt.Report, error) {
	mu := g.lock()
	mu.Lock()
	defer mu.Unlock()
	var result rt.Report
	cmd := g.cmd
	old, _ := groupLeases.Load(g.prefix)
	l, _ := old.(*lease)
	if l != nil && cmd.Revision < l.revision {
		return result, errors.New("stale runtime revision")
	}
	if cmd.Action == "logs" {
		if cmd.Previous {
			return result, errors.New("previous logs unavailable")
		}
		for _, c := range cmd.Spec.Members() {
			if c.Name == cmd.Container {
				id, err := g.member(ctx, c.Name)
				if err != nil {
					return result, err
				}
				result.Logs, err = g.run(ctx, "logs", "--tail", "500", id)
				return result, err
			}
		}
		return result, errors.New("invalid member")
	}
	switch cmd.Action {
	case "delete", "stop":
		if err := g.cleanup(ctx); err != nil {
			return result, err
		}
		if l != nil && l.timer != nil {
			l.timer.Stop()
		}
		groupLeases.Store(g.prefix, &lease{revision: cmd.Revision, stopped: true})
		return rt.Report{Phase: "Stopped"}, nil
	case "start", "renew":
		if cmd.ExpiresAt != 0 && time.Now().Unix() >= cmd.ExpiresAt {
			return result, errors.New("node lease expired")
		}
		if l != nil && l.revision == cmd.Revision {
			if l.stopped {
				return result, errors.New("runtime already stopped")
			}
			result = l.report
		} else {
			var err error
			result, err = g.restore(ctx)
			if err != nil {
				return result, err
			}
			if result.Phase == "" {
				if cmd.Action == "renew" {
					return result, errors.New("runtime not found")
				}
				if err := g.cleanup(ctx); err != nil {
					return result, err
				}
				result, err = g.start(ctx)
				if err != nil {
					clean, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					defer cancel()
					if g.cleanup(clean) != nil {
						return result, errors.New("startup failed; cleanup unconfirmed")
					}
					return result, err
				}
			}
		}
	default:
		return result, errors.New("unknown node command")
	}
	if l != nil && l.timer != nil {
		l.timer.Stop()
	}
	l = &lease{revision: cmd.Revision, report: result}
	groupLeases.Store(g.prefix, l)
	if cmd.ExpiresAt != 0 {
		var expire func()
		expire = func() {
			mu.Lock()
			defer mu.Unlock()
			if current, _ := groupLeases.Load(g.prefix); current != l {
				return
			}
			clean, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			if g.cleanup(clean) != nil {
				l.timer = time.AfterFunc(15*time.Second, expire)
				return
			}
			l.stopped = true
		}
		l.timer = time.AfterFunc(time.Until(time.Unix(cmd.ExpiresAt, 0)), expire)
	}
	return result, nil
}

func (g group) owner() string { return "agentuse.node=" + g.prefix }

func (g group) member(ctx context.Context, name string) (string, error) {
	id, err := g.run(ctx, "ps", "-aq", "--filter", "label="+g.owner(), "--filter", "label=agentuse.member="+name, "--filter", fmt.Sprintf("label=agentuse.revision=%d", g.cmd.Revision))
	if err != nil || len(strings.Fields(id)) != 1 {
		return "", errors.New("node member unavailable")
	}
	return id, nil
}

func (g group) cleanup(ctx context.Context) error {
	ids, err := g.run(ctx, "ps", "-aq", "--filter", "label="+g.owner())
	if err != nil {
		return err
	}
	grace := 30
	if g.cmd.Spec.Grace != nil {
		grace = *g.cmd.Spec.Grace
	}
	// Stop apps before their sidecars and shared network holder.
	for _, kind := range []string{"app", "init", "sandbox"} {
		for _, id := range strings.Fields(ids) {
			role, err := g.run(ctx, "inspect", "--format", `{{index .Config.Labels "agentuse.role"}}`, id)
			if err != nil {
				continue
			}
			if role != kind {
				continue
			}
			_, _ = g.run(ctx, "stop", "-t", fmt.Sprint(grace), id)
			if _, err = g.run(ctx, "rm", "-fv", id); err != nil {
				return err
			}
		}
	}
	left, err := g.run(ctx, "ps", "-aq", "--filter", "label="+g.owner())
	if err != nil || left != "" {
		return errors.New("node cleanup unconfirmed")
	}
	volumes, err := g.run(ctx, "volume", "ls", "-q", "--filter", "label="+g.owner())
	if err != nil {
		return err
	}
	for _, v := range strings.Fields(volumes) {
		if _, err = g.run(ctx, "volume", "rm", v); err != nil {
			return err
		}
	}
	return nil
}
