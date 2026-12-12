// Package proxywire defines the dedicated device proxy transport.
package proxywire

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"regexp"
	"strconv"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
)

const (
	Path             = "/data"
	Protocol         = "agentuse-proxy/1"
	DefaultWindowMiB = 4
	DefaultStreams   = 16
	MaxForwards      = protocol.MaxDevicePorts
	DialTimeout      = 8 * time.Second
)

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

func Endpoint() securews.Endpoint {
	return securews.Endpoint{Path: Path, Protocol: Protocol, RequireEncryption: true}
}

func ValidName(name string) bool { return namePattern.MatchString(name) }

func PortName(port int) string { return "port-" + strconv.Itoa(port) }

type Registration struct {
	Managed   bool              `json:"managed,omitempty"`
	Names     []string          `json:"names"`
	Reload    bool              `json:"reload,omitempty"`
	Revisions map[string]uint64 `json:"revisions,omitempty"`
}

type Registered struct {
	OK     bool `json:"ok"`
	Reload bool `json:"reload,omitempty"`
}

// Reload messages use length-prefixed JSON on the dedicated yamux control stream.
const MaxControlFrame = 8 << 10

func WriteControl(w io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > MaxControlFrame {
		return errors.New("proxy control frame too large")
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(data)))
	_, err = w.Write(append(header[:], data...))
	return err
}

func ReadControl(r io.Reader, value any) error {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return err
	}
	size := binary.BigEndian.Uint32(header[:])
	if size == 0 || size > MaxControlFrame {
		return errors.New("invalid proxy control frame length")
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		return err
	}
	return json.Unmarshal(data, value)
}

func WriteRevision(w io.Writer, revision uint64) error {
	var data [8]byte
	binary.BigEndian.PutUint64(data[:], revision)
	_, err := w.Write(data[:])
	return err
}

func ReadRevision(r io.Reader) (uint64, error) {
	var data [8]byte
	_, err := io.ReadFull(r, data[:])
	return binary.BigEndian.Uint64(data[:]), err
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
