package machine

import (
	"strings"
	"testing"
)

func TestEnrollmentSerial(t *testing.T) {
	t.Setenv("AGENTUSE_CONTAINER", "1")
	t.Setenv("AGENTUSE_NODE_SN", "")
	t.Setenv("AGENTUSE_DEVICE_SN", "host-firmware")
	dir := t.TempDir()
	first, err := Enrollment(t.Context(), dir, "a")
	if err != nil || !first.Container || !strings.HasPrefix(first.SN, "container-") || strings.Contains(first.SN, "host-firmware") {
		t.Fatal(first, err)
	}
	again, err := Enrollment(t.Context(), dir, "b")
	if err != nil || first.SN != again.SN || again.Namespace != "b" {
		t.Fatal(again, err)
	}
	other, err := Enrollment(t.Context(), t.TempDir(), "a")
	if err != nil || first.SN == other.SN {
		t.Fatal(other, err)
	}
	t.Setenv("AGENTUSE_NODE_SN", "docker-workload")
	bound, err := Enrollment(t.Context(), dir, "a")
	if err != nil || bound.SN != "docker-workload" {
		t.Fatal(bound, err)
	}
	t.Setenv("AGENTUSE_NODE_SN", "machine-host")
	if _, err = Enrollment(t.Context(), dir, "a"); err == nil {
		t.Fatal("container accepted host identity")
	}
}
