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
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/memory-co/agentuse/internal/privatefile"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
	"gopkg.in/yaml.v3"
)

type document struct {
	Namespace string `yaml:"namespace"`
	Cluster   struct {
		Server string `yaml:"server"`
		CA     string `yaml:"certificate-authority-data,omitempty"`
	} `yaml:"cluster"`
	User struct {
		ID          string `yaml:"client-id"`
		Certificate string `yaml:"client-certificate-data"`
		Key         string `yaml:"client-key-data"`
	} `yaml:"user,omitempty"`
}

// Keep the secret out of JSON views and diagnostic formatting.
type Material struct{ CA, Certificate, PrivateKey string }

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

func (p Profile) IsLocal() bool { return p.Mode == LocalID }
func (p Profile) ID() string {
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
	return Material{CA: encode(c.CA), Certificate: encode(c.Certificate), PrivateKey: encode(c.PrivateKey)}
}

func (p Profile) MarshalYAML() (any, error) {
	var d document
	d.Namespace = workspace.OrDefault(p.WorkspaceID)
	d.Cluster.Server, d.Cluster.CA = p.ServerURL, p.Auth.CA
	d.User.ID, d.User.Certificate, d.User.Key = p.DeviceID, p.Auth.Certificate, p.Auth.PrivateKey
	return d, nil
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
		return Profile{}, errors.New("invalid profile YAML: expected namespace, cluster and optional user")
	}
	server, _, err := NormalizeEndpoint(d.Cluster.Server)
	if err != nil {
		return Profile{}, errors.New("invalid cluster.server")
	}
	if err = privatefile.Protect(path); err != nil {
		return Profile{}, err
	}
	p := Profile{
		Name: strings.TrimSuffix(filepath.Base(path), ".yaml"), Mode: "server",
		WorkspaceID: workspace.OrDefault(d.Namespace), ServerURL: server, DeviceID: d.User.ID,
		Auth: Material{CA: d.Cluster.CA, Certificate: d.User.Certificate, PrivateKey: d.User.Key},
	}
	// A file containing just the target can be enrolled later.
	if p.DeviceID == "" && p.Auth.Certificate == "" && p.Auth.PrivateKey == "" {
		return p, nil
	}
	if p.DeviceID == "" || p.Auth.CA == "" || p.Auth.Certificate == "" || p.Auth.PrivateKey == "" {
		return Profile{}, errors.New("incomplete client identity")
	}
	return p, nil
}

func (p Profile) Pin() (string, error) {
	if p.Auth.CA == "" {
		return "", nil
	}
	ca, err := base64.StdEncoding.DecodeString(p.Auth.CA)
	if err != nil {
		return "", errors.New("invalid certificate-authority-data")
	}
	return securews.ServerID(ca), nil
}

func (p Profile) Credentials() (*securews.Credentials, error) {
	if p.DeviceID == "" {
		return nil, securews.ErrCredential
	}
	decode := base64.StdEncoding.DecodeString
	ca, err := decode(p.Auth.CA)
	if err != nil {
		return nil, securews.ErrCredential
	}
	key, err := decode(p.Auth.PrivateKey)
	if err != nil {
		return nil, securews.ErrCredential
	}
	cert, err := decode(p.Auth.Certificate)
	if err != nil {
		return nil, securews.ErrCredential
	}
	c := &securews.Credentials{CA: ca, PrivateKey: key}
	peer, err := c.SetCertificate(cert, time.Now())
	if err != nil || peer.DeviceID != p.DeviceID {
		return nil, securews.ErrCredential
	}
	return c, nil
}
