package node

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/shirou/gopsutil/v4/process"
)

// The node reconciliation loop is the sole writer of process lifetimes.
// The API reads bounded, sanitized diagnostics. Never retain child output.
type processSet struct {
	entries sync.Map // node UID -> *localProcess
}
type localProcess struct {
	mu         sync.Mutex
	generation int64
	cancel     context.CancelFunc
	done       chan struct{}
	pid        int
	started    time.Time
	retry      time.Time
	failures   int
	restarts   int
	state      string
	proc       *process.Process
	log        []string
}
type ProcessInfo struct {
	Kind       string   `json:"kind"`
	Name       string   `json:"name"`
	State      string   `json:"state,omitempty"`
	PID        int      `json:"pid,omitempty"`
	StartedAt  int64    `json:"startedAt,omitempty"`
	Restarts   int      `json:"restarts"`
	CPUPercent *float64 `json:"cpuPercent,omitempty"`
	RSSBytes   *uint64  `json:"rssBytes,omitempty"`
}

func (p *localProcess) note(message string) {
	if len(p.log) == 100 {
		p.log = p.log[1:]
	}
	p.log = append(p.log, time.Now().UTC().Format(time.RFC3339)+" "+message)
}
func (p *localProcess) mark(state string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if state != p.state {
		p.state = state
		p.note("state " + state)
	}
}
func (ps *processSet) logs(id string) string {
	v, ok := ps.entries.Load(id)
	if !ok {
		return ""
	}
	p := v.(*localProcess)
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.log, "\n")
}

// Reading the channel list must not advance the CPU sampling interval.
func (s *Service) ProcessState(n models.Node) string {
	return s.processes.info(n, false).State
}

func (ps *processSet) info(n models.Node, metrics bool) ProcessInfo {
	ref := n.Status.Process
	info := ProcessInfo{Kind: ref.Kind, Name: ref.Name}
	v, ok := ps.entries.Load(n.ID)
	if !ok {
		return info
	}
	p := v.(*localProcess)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.generation == n.Status.Generation {
		info.State = p.state
	}
	if !metrics {
		return info
	}
	info.Restarts = p.restarts
	if p.pid == 0 {
		return info
	}
	info.PID = p.pid
	info.StartedAt = p.started.Unix()
	if p.proc != nil {
		if cpu, err := p.proc.Percent(0); err == nil {
			info.CPUPercent = &cpu
		}
		if mem, err := p.proc.MemoryInfo(); err == nil && mem != nil {
			info.RSSBytes = &mem.RSS
		}
	}
	return info
}

func (ps *processSet) forget(id string) { ps.entries.Delete(id) }
func (ps *processSet) close() {
	ps.entries.Range(func(key, value any) bool {
		p := value.(*localProcess)
		p.stop()
		ps.entries.Delete(key)
		return true
	})
}
func (p *localProcess) stop() {
	if p.cancel != nil {
		p.cancel()
		<-p.done
		p.cancel = nil
	}
}

func (ps *processSet) ensure(ctx context.Context, n models.Node, want bool, exe string, program ProcessProgram, wake func()) (string, bool) {
	v, _ := ps.entries.LoadOrStore(n.ID, &localProcess{})
	p := v.(*localProcess)
	if !want || p.generation != n.Status.Generation {
		p.stop() // reap the previous child before starting its replacement
		p.mu.Lock()
		p.generation = n.Status.Generation
		p.state = ""
		p.retry = time.Time{}
		p.failures = 0
		p.mu.Unlock()
	}
	if !want {
		return "Stopped", false
	}
	if p.cancel != nil {
		select {
		case <-p.done:
			p.stop()
		default:
			return "Running", false
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state == "invalid" || time.Now().Before(p.retry) {
		return "Failed", false
	}
	restart := !p.started.IsZero() || n.Phase == "Running" || n.Phase == "Failed"
	if restart {
		p.restarts++
	}
	if program == nil || exe == "" || p.launch(ctx, n, exe, program, wake) != nil {
		p.failed()
		return "Failed", false
	}
	return "Running", restart
}

func (p *localProcess) failed() {
	p.failures = min(p.failures+1, 6)
	delay := time.Second << p.failures
	p.retry = time.Now().Add(delay)
	p.note("process failed, retry in " + delay.String())
}

func childEnvironment() []string {
	// In particular, keep the database DSN and Server keys out of the child.
	env := []string{}
	for _, key := range []string{"SYSTEMROOT", "SSL_CERT_FILE", "SSL_CERT_DIR", "HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy", "TZ"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	return env
}

func (p *localProcess) launch(parent context.Context, n models.Node, exe string, program ProcessProgram, wake func()) error {
	ctx, cancel := context.WithCancel(parent)
	ref := n.Status.Process
	cmd := exec.CommandContext(ctx, exe, "server", ref.Kind, "run", "--id", ref.ID)
	cmd.Env = childEnvironment()
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		in.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		cancel()
		in.Close()
		out.Close()
		return err
	}
	p.cancel = cancel
	p.done = make(chan struct{})
	p.pid = cmd.Process.Pid
	p.started = time.Now()
	p.proc, _ = process.NewProcess(int32(p.pid))
	if p.proc != nil {
		_, _ = p.proc.Percent(0)
	}
	p.note(fmt.Sprintf("started PID %d", p.pid))
	go func() {
		// The driver must finish consuming stdout before Wait closes the pipes.
		err := program(ctx, n, out, in, p.mark)
		stopped := ctx.Err() != nil
		cancel()
		_ = in.Close()
		_ = cmd.Wait()
		p.mu.Lock()
		p.pid = 0
		p.state = ""
		p.proc = nil
		if stopped {
			p.note("stopped")
		} else if errors.Is(err, ErrProcessConfiguration) {
			p.state = "invalid"
			p.note("invalid process configuration")
		} else {
			if time.Since(p.started) >= time.Minute {
				p.failures = 0
			}
			p.failed()
		}
		p.mu.Unlock()
		close(p.done)
		wake()
	}()
	return nil
}
