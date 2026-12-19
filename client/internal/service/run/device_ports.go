package run

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/memory-co/agentuse/client/internal/fileutil"
	"github.com/memory-co/agentuse/internal/proxywire"
)

// Only a locally installed companion can be started. No host, command,
// credentials or executable path is accepted from a device_ports frame.
func (d *endpointConnection) proxyExecutable() string {
	if d.cfg.DisableDevicePorts || d.cfg.ProfileName == "" {
		return ""
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	path := filepath.Join(filepath.Dir(exe), "agentuse-proxy")
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
		return ""
	}
	return path
}

// One process per endpoint. Run the supervisor off the control loop, and
// never propagate a failed proxy start or restart to the execution service.
func (d *endpointConnection) superviseProxy(ctx context.Context, updates <-chan []uint16) {
	var dir string
	var desired []uint16
	var cmd *exec.Cmd
	var exited chan error
	var retry <-chan time.Time
	var started time.Time
	backoff := time.Second
	stop := func() {
		if cmd != nil {
			_ = cmd.Process.Kill()
			<-exited
			cmd, exited = nil, nil
		}
		if dir != "" {
			_ = os.RemoveAll(dir)
			dir = ""
		}
	}
	defer stop()
	failed := func(err error) {
		d.log.Printf("device %s: agentuse-proxy stopped (%v), retrying in %s", d.cfg.DeviceID, err, backoff)
		retry = time.After(backoff)
		backoff = min(30*time.Second, backoff*2)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case desired = <-updates:
			if len(desired) == 0 {
				stop()
				retry, backoff = nil, time.Second
				continue
			}
			if retry != nil {
				continue
			}
		case err := <-exited:
			cmd, exited = nil, nil
			if ctx.Err() != nil {
				return
			}
			if time.Since(started) > time.Minute {
				backoff = time.Second
			}
			failed(err)
			continue
		case <-retry:
			retry = nil
		}
		if dir == "" {
			var err error
			dir, err = os.MkdirTemp(d.cfg.ConfigPath, ".proxy-*")
			if err != nil {
				failed(err)
				continue
			}
		}
		config := filepath.Join(dir, "ports.json")
		forwards := make(map[string]string, len(desired))
		for _, port := range desired {
			forwards[proxywire.PortName(int(port))] = strconv.Itoa(int(port))
		}
		if err := fileutil.WriteJSON(config, map[string]any{"forwards": forwards}); err != nil {
			stop()
			failed(err)
			continue
		}
		// The existing proxy reloads atomically replaced files.
		if cmd != nil {
			continue
		}
		next := exec.CommandContext(ctx, d.proxyPath, "--managed", "--config", config, "--profile", filepath.Join(d.cfg.ConfigPath, d.cfg.ProfileName+".yaml"), "--binding", d.cfg.EndpointID+"/"+d.cfg.DeviceID)
		next.Stderr = os.Stderr
		// Proxy watches EOF so it exits even if Client itself is killed.
		pipe, err := next.StdinPipe()
		if err != nil {
			failed(err)
			continue
		}
		if err = next.Start(); err != nil {
			_ = pipe.Close()
			failed(err)
			continue
		}
		cmd, started = next, time.Now()
		done := make(chan error, 1)
		exited = done
		go func() { done <- next.Wait() }()
	}
}
