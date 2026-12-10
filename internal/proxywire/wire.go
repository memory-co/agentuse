// Package proxywire defines the dedicated device proxy transport.
package proxywire

import (
	"errors"
	"io"
	"net"
	"regexp"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/memory-co/agentuse/internal/securews"
)

const (
	Path             = "/data"
	Protocol         = "agentuse-proxy/1"
	DefaultWindowMiB = 4
	DefaultStreams   = 16
	MaxForwards      = 32
	DialTimeout      = 8 * time.Second
)

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

func Endpoint() securews.Endpoint {
	return securews.Endpoint{Path: Path, Protocol: Protocol, RequireEncryption: true}
}

func ValidName(name string) bool { return namePattern.MatchString(name) }

type Registration struct {
	Names []string `json:"names"`
}

type Registered struct {
	OK bool `json:"ok"`
}

func Config(windowMiB, streams int) (*yamux.Config, error) {
	if windowMiB < 1 || windowMiB > 16 {
		return nil, errors.New("stream window must be between 1 and 16 MiB")
	}
	if streams < 1 || streams > 64 {
		return nil, errors.New("concurrent stream limit must be between 1 and 64")
	}
	cfg := yamux.DefaultConfig()
	cfg.MaxStreamWindowSize = uint32(windowMiB) << 20
	cfg.AcceptBacklog = streams
	cfg.StreamOpenTimeout = DialTimeout
	cfg.StreamCloseTimeout = 10 * time.Second
	cfg.KeepAliveInterval = 20 * time.Second
	return cfg, nil
}

func WriteName(conn net.Conn, name string) error {
	if !ValidName(name) {
		return errors.New("invalid forward name")
	}
	_, err := conn.Write(append([]byte{byte(len(name))}, name...))
	return err
}

func ReadName(conn net.Conn) (string, error) {
	var size [1]byte
	if _, err := io.ReadFull(conn, size[:]); err != nil {
		return "", err
	}
	if size[0] == 0 || size[0] > 32 {
		return "", errors.New("invalid forward name length")
	}
	var name [32]byte
	_, err := io.ReadFull(conn, name[:size[0]])
	if err != nil {
		return "", err
	}
	value := string(name[:size[0]])
	if !ValidName(value) {
		return "", errors.New("invalid forward name")
	}
	return value, nil
}

func WriteDialResult(conn net.Conn, connected bool) error {
	var result byte
	if connected {
		result = 1
	}
	_, err := conn.Write([]byte{result})
	return err
}

func ReadDialResult(conn net.Conn) error {
	var result [1]byte
	if _, err := io.ReadFull(conn, result[:]); err != nil {
		return err
	}
	if result[0] != 1 {
		return errors.New("device could not connect to the selected port")
	}
	return nil
}
