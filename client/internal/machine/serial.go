package machine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/memory-co/agentuse/internal/protocol"
)

// A container can see the host's firmware, including the very same
// product_serial as every other container on that host. Check before probing.
func RunningInContainer() bool {
	if os.Getenv("AGENTUSE_CONTAINER") == "1" || os.Getenv("KUBERNETES_SERVICE_HOST") != "" ||
		os.Getenv("container") != "" || os.Getenv("CONTAINER_SANDBOX_MOUNT_POINT") != "" {
		return true
	}
	if runtime.GOOS != "linux" {
		return false
	}
	return LinuxContainer(func(path string) bool {
		_, err := os.Stat(path)
		return err == nil
	}, os.ReadFile)
}

func LinuxContainer(exists func(string) bool, read func(string) ([]byte, error)) bool {
	for _, path := range []string{"/.dockerenv", "/run/.containerenv", "/run/systemd/container", "/var/run/secrets/kubernetes.io/serviceaccount"} {
		if exists(path) {
			return true
		}
	}
	b, _ := read("/proc/self/cgroup")
	cgroups := string(b)
	for _, part := range []string{"/docker/", "/docker-", "/kubepods", "/libpod-", "/cri-containerd-", "/crio-", "/lxc/"} {
		if strings.Contains(cgroups, part) {
			return true
		}
	}
	return false
}

// Do not elevate privileges or substitute a disk ID or OS installation ID.
func MachineSerial(ctx context.Context) (serial, reason string) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "linux":
		return LinuxSerial(os.ReadFile)
	case "darwin":
		if data, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output(); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if _, v, ok := strings.Cut(line, `"IOPlatformSerialNumber" = `); ok {
					serial = protocol.SerialNumber(strings.Trim(v, ` "`))
					break
				}
			}
		}
		reason = "no usable IOPlatformSerialNumber from ioreg"
	case "windows":
		if data, err := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "(Get-CimInstance Win32_BIOS).SerialNumber").Output(); err == nil {
			serial = protocol.SerialNumber(string(data))
		}
		reason = "no usable Win32_BIOS.SerialNumber from PowerShell"
	default:
		reason = "unsupported firmware interface"
	}
	if serial != "" {
		return serial, ""
	}
	return "", reason
}

func LinuxSerial(read func(string) ([]byte, error)) (serial, reason string) {
	reason = "DMI and device tree serial files unavailable"
	for _, path := range []string{"/sys/class/dmi/id/product_serial", "/sys/firmware/devicetree/base/serial-number", "/proc/device-tree/serial-number"} {
		b, err := read(path)
		switch {
		case errors.Is(err, os.ErrPermission):
			reason = "permission denied reading " + path
		case err == nil:
			if sn := protocol.SerialNumber(strings.Trim(string(b), " \t\r\n\x00")); sn != "" {
				return sn, ""
			}
			reason = "empty, invalid or placeholder serial in " + path
		}
	}
	return "", reason
}

// A deployment can supply the actual machine serial when firmware is
// inaccessible to the unprivileged Client. Never override a usable reading.
func DeviceSerial(detected, configured string) string {
	if detected != "" {
		return detected
	}
	return protocol.SerialNumber(configured)
}
