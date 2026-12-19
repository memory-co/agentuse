package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
)

func (g group) args(role, name string) []string {
	return []string{"run", "-d", "--name", g.prefix + "-" + role + "-" + name, "--label", g.owner(), "--label", "agentuse.role=" + role, "--label", "agentuse.member=" + name, "--label", fmt.Sprintf("agentuse.revision=%d", g.cmd.Revision)}
}

func (g group) bindings(ctx context.Context, id string) (map[string]int, error) {
	result := map[string]int{}
	for _, c := range g.cmd.Spec.Members() {
		for _, p := range c.Ports {
			raw, err := g.run(ctx, "port", id, fmt.Sprintf("%d/%s", p.Port, strings.ToLower(p.Protocol)))
			host, port, e := net.SplitHostPort(raw)
			n, bad := strconv.Atoi(port)
			if err != nil || e != nil || bad != nil || host != "127.0.0.1" || n < 1 || n > 65535 {
				return nil, errors.New("missing private port binding")
			}
			result[p.Name] = n
		}
	}
	return result, nil
}

func (g group) inspect(ctx context.Context, id, name string) (rt.Member, error) {
	raw, err := g.run(ctx, "inspect", "--format", "{{json .}}", id)
	if err != nil {
		return rt.Member{}, err
	}
	var row struct {
		Image        string
		RestartCount int
		State        struct {
			Status   string
			Running  bool
			ExitCode int
		}
	}
	if err = json.Unmarshal([]byte(raw), &row); err != nil {
		return rt.Member{}, errors.New("invalid container state")
	}
	return rt.Member{Name: name, ContainerID: id, ImageDigest: row.Image, State: row.State.Status, Ready: row.State.Running, ExitCode: row.State.ExitCode, RestartCount: row.RestartCount}, nil
}

// Reconnects and retries must not repeat successful init commands.
func (g group) restore(ctx context.Context) (rt.Report, error) {
	var result rt.Report
	raw, err := g.run(ctx, "ps", "-aq", "--filter", "label="+g.owner(), "--filter", "label=agentuse.role=sandbox", "--filter", fmt.Sprintf("label=agentuse.revision=%d", g.cmd.Revision))
	if err != nil || raw == "" {
		return result, err
	}
	if len(strings.Fields(raw)) != 1 {
		return result, errors.New("ambiguous network holder")
	}
	result.Ports, err = g.bindings(ctx, raw)
	if err != nil {
		return result, err
	}
	result.ExternalID = raw
	for i, c := range g.cmd.Spec.Members() {
		id, err := g.member(ctx, c.Name)
		if err != nil {
			return result, err
		}
		member, err := g.inspect(ctx, id, c.Name)
		if err != nil {
			return result, err
		}
		if i < len(g.cmd.Spec.Init) && c.RestartPolicy == "" {
			if member.State != "exited" || member.ExitCode != 0 {
				return result, errors.New("init not complete")
			}
		} else if !member.Ready {
			return result, errors.New("member not running")
		}
		result.Members = append(result.Members, member)
	}
	result.Phase = "Running"
	return result, nil
}

func (g group) start(ctx context.Context) (rt.Report, error) {
	var out rt.Report
	sp := g.cmd.Spec
	for _, v := range sp.Volumes {
		name := g.prefix + "-" + v.Name
		if _, err := g.run(ctx, "volume", "create", "--label", g.owner(), name); err != nil {
			return out, err
		}
		label, err := g.run(ctx, "volume", "inspect", "--format", `{{index .Labels "agentuse.node"}}`, name)
		if err != nil || label != g.prefix {
			return out, errors.New("volume ownership conflict")
		}
	}
	args := g.args("sandbox", "_network")
	for _, c := range sp.Members() {
		for _, p := range c.Ports {
			args = append(args, "-p", fmt.Sprintf("127.0.0.1::%d/%s", p.Port, strings.ToLower(p.Protocol)))
		}
	}
	id, err := g.run(ctx, append(args, "registry.k8s.io/pause:3.10")...)
	if err != nil {
		return out, err
	}
	out.ExternalID = id
	out.Ports, err = g.bindings(ctx, id)
	if err != nil {
		return out, err
	}
	for i, c := range sp.Members() {
		init := i < len(sp.Init)
		role := "app"
		if init {
			role = "init"
		}
		args := append(g.args(role, c.Name), "--network", "container:"+id)
		policy := sp.RestartPolicy
		if init {
			policy = c.RestartPolicy
		}
		if policy == "Always" {
			args = append(args, "--restart", "always")
		} else if policy == "OnFailure" {
			args = append(args, "--restart", "on-failure")
		}
		if c.WorkingDir != "" {
			args = append(args, "--workdir", c.WorkingDir)
		}
		args = append(args, "--env", "AGENTUSE_NODE_SN="+g.cmd.NodeID, "--label", "agentuse.sn="+g.cmd.NodeID)
		for _, e := range c.Env {
			args = append(args, "--env", e.Name+"="+e.Value)
		}
		for _, v := range c.Mounts {
			m := "type=volume,src=" + g.prefix + "-" + v.Name + ",dst=" + v.Path + ",volume-nocopy"
			if v.ReadOnly {
				m += ",readonly"
			}
			args = append(args, "--mount", m)
		}
		if c.Resources != nil {
			if cpu := c.Resources.Limits["cpu"]; cpu != "" {
				if strings.HasSuffix(cpu, "m") {
					n, _ := strconv.ParseFloat(strings.TrimSuffix(cpu, "m"), 64)
					cpu = strconv.FormatFloat(n/1000, 'f', -1, 64)
				}
				args = append(args, "--cpus", cpu)
			}
			if mem := c.Resources.Limits["memory"]; mem != "" {
				args = append(args, "--memory", strings.TrimSuffix(mem, "i"))
			}
		}
		if len(c.Command) > 0 {
			args = append(args, "--entrypoint", c.Command[0])
		}
		args = append(args, c.Image)
		if len(c.Command) > 1 {
			args = append(args, c.Command[1:]...)
		}
		args = append(args, c.Args...)
		memberID, err := g.run(ctx, args...)
		if err != nil {
			return out, err
		}
		if init && policy == "" {
			code, err := g.run(ctx, "wait", memberID)
			if err != nil || code != "0" {
				return out, fmt.Errorf("init %s failed", c.Name)
			}
		} else {
			for _, p := range []*rt.Probe{c.Startup, c.Readiness, c.Liveness} {
				if p != nil && !g.waitProbe(ctx, memberID, c, p, out.Ports) {
					return out, fmt.Errorf("%s probe failed", c.Name)
				}
			}
		}
		m, err := g.inspect(ctx, memberID, c.Name)
		if err != nil {
			return out, err
		}
		if !m.Ready && (!init || policy != "") && (m.ExitCode != 0 || policy != "Never") {
			return out, fmt.Errorf("%s exited", c.Name)
		}
		out.Members = append(out.Members, m)
	}
	out.Phase = "Succeeded"
	for _, m := range out.Members[len(sp.Init):] {
		if m.Ready {
			out.Phase = "Running"
		}
	}
	return out, nil
}

func (g group) waitProbe(ctx context.Context, id string, c rt.Container, p *rt.Probe, ports map[string]int) bool {
	attempts := p.Failures
	if attempts == 0 {
		attempts = 3
	}
	delay := p.Delay
	for range attempts {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(time.Second * time.Duration(delay)):
		}
		call, cancel := context.WithTimeout(ctx, time.Second*time.Duration(max(p.Timeout, 1)))
		ok := g.probe(call, id, c, p, ports)
		cancel()
		if ok {
			return true
		}
		delay = p.Period
		if delay == 0 {
			delay = 10
		}
	}
	return false
}

func (g group) probe(ctx context.Context, id string, c rt.Container, p *rt.Probe, ports map[string]int) bool {
	if p.Exec != nil {
		_, err := g.run(ctx, append([]string{"exec", id}, p.Exec.Command...)...)
		return err == nil
	}
	var num int
	if p.HTTP != nil {
		num = c.PortNumber(p.HTTP.Port)
	} else {
		num = c.PortNumber(p.TCP.Port)
	}
	for _, port := range c.Ports {
		if port.Port != num || port.Protocol != "TCP" || ports[port.Name] == 0 {
			continue
		}
		addr := fmt.Sprintf("127.0.0.1:%d", ports[port.Name])
		if p.HTTP == nil {
			conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
			if err != nil {
				return false
			}
			_ = conn.Close()
			return true
		}
		req, err := http.NewRequestWithContext(ctx, "GET", "http://"+addr+"/"+strings.TrimLeft(p.HTTP.Path, "/"), nil)
		if err != nil {
			return false
		}
		client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := client.Do(req)
		if err != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode >= 200 && res.StatusCode < 400
	}
	return false
}
