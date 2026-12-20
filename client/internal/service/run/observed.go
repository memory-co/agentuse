package run

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
	psnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

// Inspection accepts a PID or hexadecimal container ID only. Never execute a
// supplied command or copy command arguments and environment secrets to Server.
func inspectWorkload(ctx context.Context, cmd rt.Command) (rt.Report, error) {
	sp, port := cmd.Spec, cmd.InspectPort
	if !sp.ValidObservation() || port < 0 || port > 65535 {
		return rt.Report{}, errors.New("invalid workload")
	}
	if sp.Type == rt.TypeProcess {
		return inspectPID(ctx, sp.PID, port)
	}
	if !slices.Contains(nodeDrivers(), sp.Provider) {
		return rt.Report{}, errors.New("container runtime disabled")
	}
	// Filter on the client, keeping credentials and the rest of inspect data local.
	var buf boundedOutput
	inspect := exec.CommandContext(ctx, sp.Provider, "inspect", "--type", "container", "--format", `{{.Id}} {{.State.Running}} {{.State.StartedAt}} {{json .NetworkSettings.Ports}}`, sp.ContainerID)
	inspect.Stdout = &buf
	if err := inspect.Run(); err != nil {
		// A daemon error or lost permission does not prove the container disappeared.
		list, e := runEngine(sp.Provider)(ctx, "ps", "-a", "--no-trunc", "--filter", "id="+sp.ContainerID, "--format", "{{.ID}}")
		if e == nil && list == "" {
			return rt.Report{Phase: "Stopped"}, nil
		}
		return rt.Report{}, errors.New("cannot inspect container")
	}
	return containerObservation(sp, strings.TrimSpace(buf.buf.String()), port)
}

func containerObservation(sp rt.Spec, value string, port int) (rt.Report, error) {
	parts := strings.SplitN(value, " ", 4)
	if len(parts) != 4 || len(parts[0]) != 64 || !strings.HasPrefix(parts[0], sp.ContainerID) {
		return rt.Report{}, errors.New("invalid container inspection")
	}
	if parts[1] == "false" {
		return rt.Report{Phase: "Stopped"}, nil
	}
	if parts[1] != "true" || parts[2] == "" {
		return rt.Report{}, errors.New("unknown container state")
	}
	report := rt.Report{Phase: "Running", ExternalID: parts[0], StartedAt: parts[2]}
	if port == 0 {
		return report, nil
	}
	var ports map[string][]struct{ HostIP, HostPort string }
	if json.Unmarshal([]byte(parts[3]), &ports) == nil {
		for key, bindings := range ports {
			if !strings.HasSuffix(key, "/tcp") {
				continue
			}
			for _, b := range bindings {
				if b.HostPort == strconv.Itoa(port) && (b.HostIP == "127.0.0.1" || b.HostIP == "0.0.0.0" || b.HostIP == "") {
					return report, nil
				}
			}
		}
	}
	return rt.Report{}, errors.New("port is not published by this container")
}

func inspectPID(ctx context.Context, pid int32, port int) (rt.Report, error) {
	p, err := process.NewProcessWithContext(ctx, pid)
	if errors.Is(err, process.ErrorProcessNotRunning) || errors.Is(err, os.ErrNotExist) {
		return rt.Report{Phase: "Stopped"}, nil
	}
	if err != nil {
		return rt.Report{}, errors.New("cannot inspect process")
	}
	start, err := p.CreateTimeWithContext(ctx)
	if err != nil || start <= 0 {
		return rt.Report{}, errors.New("cannot verify process start time")
	}
	if os.Geteuid() >= 0 {
		ids, err := p.UidsWithContext(ctx)
		if err != nil || len(ids) == 0 || int(ids[0]) != os.Geteuid() {
			return rt.Report{}, errors.New("process must belong to the Client user")
		}
	}
	states, _ := p.StatusWithContext(ctx)
	if slices.Contains(states, process.Zombie) {
		return rt.Report{Phase: "Stopped"}, nil
	}
	if port != 0 {
		sockets, err := psnet.ConnectionsPidWithContext(ctx, "tcp", pid)
		if err != nil || !slices.ContainsFunc(sockets, func(c psnet.ConnectionStat) bool {
			return c.Pid == pid && c.Status == "LISTEN" && int(c.Laddr.Port) == port && (c.Laddr.IP == "127.0.0.1" || c.Laddr.IP == "0.0.0.0" || c.Laddr.IP == "::")
		}) {
			return rt.Report{}, errors.New("port does not belong to the reported PID")
		}
	}
	name, _ := p.NameWithContext(ctx)
	cwd, _ := p.CwdWithContext(ctx)
	return rt.Report{Phase: "Running", StartedAt: strconv.FormatInt(start, 10), Command: name, Cwd: cwd}, nil
}
