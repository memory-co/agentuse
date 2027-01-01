// Package clientprofile defines the private YAML shared by Client and Proxy.
// A file represents exactly one Server, namespace and enrollment.
package clientprofile

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/memory-co/agentuse/internal/privatefile"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
	"gopkg.in/yaml.v3"
)

type document struct {
	Server      string `yaml:"server"`
	Namespace   string `yaml:"namespace"`
	ID          string `yaml:"client-id,omitempty"`
	Fingerprint string `yaml:"server-fingerprint,omitempty"`
	Key         string `yaml:"client-key-data,omitempty"`
}

// Keep the secret out of JSON views and diagnostic formatting.
type Material struct{ Fingerprint, PrivateKey string }

func (Material) String() string   { return "[redacted]" }
func (Material) GoString() string { return "[redacted]" }

type Profile struct {
	Name        string   `json:"name"`
	Mode        string   `json:"mode"`
	WorkspaceID string   `json:"workspace_id,omitempty"`
	ServerURL   string   `json:"server_url"`
	DeviceID    string   `json:"device_id,omitempty"`
	Auth        Material `json:"-"`
}

const LocalID = "local"
const Self = "self"

func (p Profile) IsLocal() bool { return p.Mode == LocalID }
func (p Profile) ID() string {
	if p.Name == Self {
		return p.DeviceID
	}
	if p.IsLocal() {
		return LocalID
	}
	server, id, _ := NormalizeEndpoint(p.ServerURL)
	if workspace.OrDefault(p.WorkspaceID) == workspace.DefaultID {
		return id
	}
	return fmt.Sprintf("ws-%x", sha256.Sum256([]byte(server+"\x00"+p.WorkspaceID)))
}

func Encode(c *securews.Credentials) Material {
	encode := base64.StdEncoding.EncodeToString
	return Material{Fingerprint: c.ServerFingerprint, PrivateKey: encode(c.PrivateKey)}
}

func (p Profile) MarshalYAML() (any, error) {
	return document{
		Server: p.ServerURL, Namespace: workspace.OrDefault(p.WorkspaceID), ID: p.DeviceID,
		Fingerprint: p.Auth.Fingerprint, Key: p.Auth.PrivateKey,
	}, nil
}

func (p Profile) Write(path string) error {
	raw, err := yaml.Marshal(p)
	if err != nil {
		return err
	}
	return privatefile.Write(path, raw)
}

func Read(path string) (Profile, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return Profile{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return Profile{}, errors.New("expected a regular profile file up to 1 MiB")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Profile{}, err
	}
	var d document
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	// The decoder's diagnostics can include secret scalars.
	if dec.Decode(&d) != nil || dec.Decode(new(any)) != io.EOF {
		return Profile{}, errors.New("invalid profile YAML: expected top-level server, namespace and client credentials")
	}
	server, _, err := NormalizeEndpoint(d.Server)
	if err != nil {
		return Profile{}, errors.New("invalid profile server URL")
	}
	if err = privatefile.Protect(path); err != nil {
		return Profile{}, err
	}
	p := Profile{
		Name: strings.TrimSuffix(filepath.Base(path), ".yaml"), Mode: "server",
		WorkspaceID: workspace.OrDefault(d.Namespace), ServerURL: server, DeviceID: d.ID,
		Auth: Material{Fingerprint: d.Fingerprint, PrivateKey: d.Key},
	}
	// A file containing just the target can be enrolled later.
	if p.Name == Self {
		u, err := url.Parse(server)
		if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Path != "" || p.WorkspaceID != workspace.DefaultID || !strings.HasPrefix(p.DeviceID, "self-") {
			return Profile{}, errors.New("invalid local Server profile")
		}
	}
	if p.DeviceID == "" && p.Auth.PrivateKey == "" {
		return p, nil
	}
	if p.DeviceID == "" || p.Auth.Fingerprint == "" || p.Auth.PrivateKey == "" {
		return Profile{}, errors.New("incomplete client identity")
	}
	return p, nil
}

func (p Profile) Credentials() (*securews.Credentials, error) {
	if p.DeviceID == "" || p.Auth.Fingerprint == "" {
		return nil, securews.ErrCredential
	}
	key, err := base64.StdEncoding.DecodeString(p.Auth.PrivateKey)
	if err != nil || len(key) == 0 {
		return nil, securews.ErrCredential
	}
	return &securews.Credentials{ServerFingerprint: p.Auth.Fingerprint, PrivateKey: key}, nil
}
