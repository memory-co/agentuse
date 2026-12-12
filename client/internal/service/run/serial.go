package run

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/memory-co/agentuse/internal/protocol"
)

// Do not elevate privileges or substitute a disk ID or OS installation ID.
func machineSerial(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "linux":
		return linuxSerial(os.ReadFile)
	case "darwin":
		if data, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output(); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if _, v, ok := strings.Cut(line, `"IOPlatformSerialNumber" = `); ok {
					return protocol.SerialNumber(strings.Trim(v, ` "`))
				}
			}
		}
	case "windows":
		if data, err := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "(Get-CimInstance Win32_BIOS).SerialNumber").Output(); err == nil {
			return protocol.SerialNumber(string(data))
		}
	}
	return ""
}

func linuxSerial(read func(string) ([]byte, error)) string {
	for _, path := range []string{"/sys/class/dmi/id/product_serial", "/sys/firmware/devicetree/base/serial-number"} {
		if b, err := read(path); err == nil {
			if sn := protocol.SerialNumber(strings.Trim(string(b), " \t\r\n\x00")); sn != "" {
				return sn
			}
		}
	}
	return ""
}
