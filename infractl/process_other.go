//go:build !unix

package infractl

import "os/exec"

func isolate(cmd *exec.Cmd) {}
