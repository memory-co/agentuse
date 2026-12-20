package run

import (
	"context"
	"net"
	"os"
	"runtime"
	"strings"
	"testing"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
)

func TestInspectProcessListener(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux socket ownership")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	cmd := rt.Command{Spec: rt.Spec{Type: rt.TypeProcess, PID: int32(os.Getpid()), Provider: "local"}, InspectPort: listener.Addr().(*net.TCPAddr).Port}
	r, err := inspectWorkload(context.Background(), cmd)
	if err != nil || r.StartedAt == "" || r.Phase != "Running" || r.Command == "" {
		t.Fatal(r, err)
	}
	listener.Close()
	if _, err := inspectWorkload(context.Background(), cmd); err == nil {
		t.Fatal("accepted a closed socket")
	}
	cmd.Spec.PID = 2147483647
	r, err = inspectWorkload(context.Background(), cmd)
	if err != nil || r.Phase != "Stopped" {
		t.Fatal("missing process", r, err)
	}
}

func TestContainerPublishedTCPPort(t *testing.T) {
	id := strings.Repeat("a", 64)
	sp := rt.Spec{Type: rt.TypeContainer, Provider: "docker", ContainerID: id[:12]}
	value := id + ` true 2026-01-01T00:00:00Z {"80/tcp":[{"HostIp":"127.0.0.1","HostPort":"7788"}],"80/udp":[{"HostIp":"","HostPort":"7789"}],"90/tcp":[{"HostIp":"192.0.2.1","HostPort":"7790"}]}`
	r, err := containerObservation(sp, value, 7788)
	if err != nil || r.ExternalID != id || r.Phase != "Running" {
		t.Fatal(r, err)
	}
	for _, port := range []int{80, 7789, 7790} {
		if _, err := containerObservation(sp, value, port); err == nil {
			t.Fatalf("accepted port %d", port)
		}
	}
	if r, err := containerObservation(sp, id+" false - null", 0); err != nil || r.Phase != "Stopped" {
		t.Fatal(r, err)
	}
	if _, err := containerObservation(sp, "b"+value[1:], 0); err == nil {
		t.Fatal("accepted a different container")
	}
}
