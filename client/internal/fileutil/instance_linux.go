package fileutil

import (
	"errors"
	"net"
	"syscall"
)

// Bind a fixed abstract socket. All users in the host network namespace
// contend for the same name, without opening a TCP port or leaving a file.
func LockInstance(name string) (func(), error) {
	conn, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: "@" + name, Net: "unixgram"})
	if errors.Is(err, syscall.EADDRINUSE) {
		return nil, ErrInstanceRunning
	}
	if err != nil {
		return nil, err
	}
	return func() { _ = conn.Close() }, nil
}
