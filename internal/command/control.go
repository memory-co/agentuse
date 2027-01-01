package command

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"
)

func ControlSocket(name string) string {
	home, _ := os.UserHomeDir()
	path := filepath.Join(home, ".agentuse", name+".sock")
	if len(path) < 100 {
		return path
	}
	return fmt.Sprintf("/tmp/agentuse-%d-%x/%s.sock", os.Getuid(), sha256.Sum256([]byte(path)), name)
}

func SendControl(name, action string, output io.Writer) error {
	c, err := net.DialTimeout("unix", ControlSocket(name), time.Second)
	if err != nil {
		return fmt.Errorf("%s is not running: %w", name, err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err = fmt.Fprintln(c, action); err != nil {
		return err
	}
	_, err = io.Copy(output, io.LimitReader(c, 4096))
	return err
}
