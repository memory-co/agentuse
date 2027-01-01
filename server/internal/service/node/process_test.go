package node

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Re-exec this test binary as the managed child. It reports readiness on its
// own pipe and exits when instructed by the test, without contacting a vendor.
func TestMain(m *testing.M) {
	if len(os.Args) == 6 && os.Args[1] == "server" && os.Args[2] == "test-worker" && os.Args[3] == "run" && os.Args[4] == "--id" {
		if os.Getenv("AGENTUSE_SECURITY_KEY") != "" {
			os.Exit(2)
		}
		_, _ = io.WriteString(os.Stdout, os.Args[5])
		_, _ = io.ReadFull(os.Stdin, make([]byte, 1))
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func TestProcessSupervision(t *testing.T) {
	t.Setenv("AGENTUSE_SECURITY_KEY", "private-test-key")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var s Service
	defer s.processes.close()
	ctx := t.Context()
	n := models.Node{ID: "uid", Status: models.NodeStatus{Generation: 1, Process: &models.ProcessRef{Kind: "test-worker", ID: "a", Name: "first"}}}
	ready := make(chan io.Writer, 1)
	exit := make(chan struct{}, 4)
	program := func(ctx context.Context, n models.Node, out io.Reader, in io.Writer, mark func(string)) error {
		var id [1]byte
		if _, err := io.ReadFull(out, id[:]); err != nil || string(id[:]) != n.Status.Process.ID {
			t.Error("unexpected handshake", err)
			return io.ErrUnexpectedEOF
		}
		mark("connected")
		ready <- in
		_, err := io.Copy(io.Discard, out)
		return err
	}
	ensure := func(want bool, expected string) {
		t.Helper()
		phase, _ := s.processes.ensure(ctx, n, want, exe, program, func() { exit <- struct{}{} })
		if phase != expected {
			t.Fatalf("got %s, want %s", phase, expected)
		}
	}
	started := func() io.Writer {
		t.Helper()
		select {
		case w := <-ready:
			return w
		case <-time.After(5 * time.Second):
			t.Fatal("child did not start")
		}
		return nil
	}
	ensure(true, "Running")
	w := started()
	first := s.processes.info(n, true)
	ensure(true, "Running")
	if first.PID == 0 || first.State != "connected" || s.processes.info(n, true).PID != first.PID {
		t.Fatal("not a singleton", first)
	}
	if _, err := w.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exit:
	case <-time.After(5 * time.Second):
		t.Fatal("exit was not observed")
	}
	ensure(true, "Failed")
	if s.processes.info(n, true).PID != 0 {
		t.Fatal("dead child still shown as running")
	}
	value, _ := s.processes.entries.Load(n.ID)
	p := value.(*localProcess)
	p.mu.Lock()
	p.retry = time.Time{}
	p.mu.Unlock()
	ensure(true, "Running")
	started()
	if s.processes.info(n, true).Restarts != 1 {
		t.Fatal("crash not recovered")
	}
	n.Status.Generation++
	ensure(true, "Running")
	started()
	if s.processes.info(n, true).Restarts != 2 {
		t.Fatal("new generation did not replace child")
	}
	ensure(false, "Stopped")
	ensure(false, "Stopped")
	if info := s.processes.info(n, true); info.PID != 0 || info.State != "" || info.Restarts != 2 {
		t.Fatal(info)
	}
	if logs := s.processes.logs(n.ID); !strings.Contains(logs, "process failed") || !strings.Contains(logs, "stopped") {
		t.Fatal(logs)
	}
	ensure(true, "Running")
	started()
	s.processes.close()
	if s.processes.info(n, true).PID != 0 {
		t.Fatal("orphaned process on shutdown")
	}
}

func TestProcessInvalidConfiguration(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var s Service
	defer s.processes.close()
	n := models.Node{ID: "uid", Status: models.NodeStatus{Generation: 1, Process: &models.ProcessRef{Kind: "test-worker", ID: "a"}}}
	exited := make(chan struct{}, 2)
	run := func() string {
		program := func(ctx context.Context, n models.Node, out io.Reader, in io.Writer, mark func(string)) error {
			if n.Status.Generation == 1 {
				return ErrProcessConfiguration
			}
			_, err := io.Copy(io.Discard, out)
			return err
		}
		phase, _ := s.processes.ensure(t.Context(), n, true, exe, program, func() { exited <- struct{}{} })
		return phase
	}
	if run() != "Running" {
		t.Fatal("child did not launch")
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("child not reaped")
	}
	if run() != "Failed" || run() != "Failed" || s.ProcessState(n) != "invalid" || s.processes.info(n, true).Restarts != 0 {
		t.Fatal("retried invalid configuration")
	}
	n.Status.Generation++
	if run() != "Running" || s.ProcessState(n) == "invalid" || s.processes.info(n, true).PID == 0 {
		t.Fatal("new configuration did not clear failure")
	}
}
