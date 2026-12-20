//go:build unix

package infractl

import (
	"os/exec"
	"syscall"
)

// Cancel the vendor CLI as well as its Python parent.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
