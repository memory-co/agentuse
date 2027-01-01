package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/memory-co/agentuse/internal/command"
)

// Use a private socket instead of signalling a PID from a possibly stale file.
func supervise(parent context.Context, name, description string, run role) (bool, error) {
	path := command.ControlSocket(name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return false, err
	}
	dir, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return false, err
	}
	if !dir.IsDir() || int(dir.Sys().(*syscall.Stat_t).Uid) != os.Getuid() || dir.Mode().Perm()&0022 != 0 {
		return false, fmt.Errorf("unsafe control directory %s", filepath.Dir(path))
	}
	lock, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return false, err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return false, fmt.Errorf("%s already running: %w", name, err)
	}
	if info, e := os.Lstat(path); e == nil && info.Mode()&os.ModeSocket != 0 {
		if err = os.Remove(path); err != nil {
			return false, err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return false, err
	}
	defer ln.Close()
	if err = os.Chmod(path, 0600); err != nil {
		return false, err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var restart atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, e := ln.Accept()
			if e != nil {
				return
			}
			c.SetDeadline(time.Now().Add(time.Second))
			var action string
			fmt.Fscan(bufio.NewReader(io.LimitReader(c, 32)), &action)
			switch action {
			case "status":
				fmt.Fprintln(c, description)
			case "stop", "restart":
				restart.Store(action == "restart")
				cancel()
				fmt.Fprintln(c, action, "requested")
				c.Close()
				return
			}
			c.Close()
		}
	}()
	err = run(ctx)
	ln.Close()
	<-done
	return restart.Load(), err
}

func control(name, action string) error {
	return command.SendControl(name, action, os.Stdout)
}

// The proxy has its own executable, protocol and lifetime. Start only the
// installed sibling, never a potentially untrusted binary from the task PATH.
func proxy(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println("agentuse client proxy start [agentuse-proxy options] | status | stop")
		return nil
	}
	switch args[0] {
	case "status", "stop":
		return control("proxy", args[0])
	case "start":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		ctx, stop := command.SignalContext()
		defer stop()
		_, err = supervise(ctx, "proxy", "agentuse-proxy running", func(ctx context.Context) error {
			cmd := exec.CommandContext(ctx, filepath.Join(filepath.Dir(exe), "agentuse-proxy"), args[1:]...)
			cmd.Stdout, cmd.Stderr, cmd.Stdin = os.Stdout, os.Stderr, os.Stdin
			cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
			cmd.WaitDelay = 5 * time.Second
			err := cmd.Run()
			if ctx.Err() != nil {
				return nil
			}
			return err
		})
		return err
	default:
		return command.UsageErr("agentuse client proxy start | status | stop")
	}
}
