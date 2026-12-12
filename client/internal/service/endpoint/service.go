package endpoint

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/memory-co/agentuse/internal/workspace"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/memory-co/agentuse/client/internal/fileutil"
	"gopkg.in/yaml.v3"
)

const LocalID = "local"
const ModeLocal = "local"
const ModeServer = "server"

type Endpoint struct {
	DisableDevicePorts bool   `yaml:"disable_device_ports,omitempty" json:"-"`
	WorkspaceID        string `yaml:"workspace_id,omitempty" json:"workspace_id,omitempty"`
	CredentialsFile    string `yaml:"credentials_file,omitempty" json:"-"`
	Mode               string `yaml:"-" json:"mode"`
	Name               string `yaml:"name" json:"name"`
	ServerURL          string `yaml:"server_url" json:"server_url"`
	Enabled            bool   `yaml:"enabled" json:"enabled"`
	DeviceID           string `yaml:"device_id" json:"device_id"`
	DeviceKey          string `yaml:"device_key,omitempty" json:"-"`
}

func (e Endpoint) ID() string {
	if e.IsLocal() {
		return LocalID
	}
	server, id, _ := NormalizeEndpoint(e.ServerURL)
	if workspace.OrDefault(e.WorkspaceID) == workspace.DefaultID {
		return id
	}
	return fmt.Sprintf("ws-%x", sha256.Sum256([]byte(server+"\x00"+e.WorkspaceID)))
}
func (e Endpoint) IsLocal() bool { return e.Mode == ModeLocal }
func Local() Endpoint            { return Endpoint{Name: "本地调试", Enabled: true, Mode: ModeLocal} }
func DefaultPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".agentuse", "endpoints.yaml")
}

type View struct {
	WorkspaceID string `json:"workspace_id,omitempty"`
	ID          string `json:"endpoint_id"`
	Name        string `json:"name"`
	ServerURL   string `json:"server_url"`
	Enabled     bool   `json:"enabled"`
	Mode        string `json:"mode"`
}

func (s Service) Views() ([]View, error) {
	items, e := s.List()
	if e != nil {
		return nil, e
	}
	out := make([]View, 0, len(items))
	for _, ep := range items {
		out = append(out, View{WorkspaceID: ep.WorkspaceID, ID: ep.ID(), Name: ep.Name, ServerURL: ep.ServerURL, Enabled: ep.Enabled, Mode: ep.Mode})
	}
	return out, nil
}
func (s Service) List() ([]Endpoint, error) {
	items, e := s.Registrations()
	if e != nil {
		return nil, e
	}
	return append([]Endpoint{Local()}, items...), nil
}
func (s Service) GetByID(id string) (Endpoint, error) {
	items, e := s.List()
	if e != nil {
		return Endpoint{}, e
	}
	for _, ep := range items {
		if ep.ID() == id {
			return ep, nil
		}
	}
	return Endpoint{}, os.ErrNotExist
}

type Service struct {
	Path     string
	snapshot *[]Endpoint
}

// Snapshot loads registrations once for a running client. File writes apply next startup.
func (s Service) Snapshot() (*Service, error) {
	items, err := s.Registrations()
	if err != nil {
		return nil, err
	}
	s.snapshot = &items
	return &s, nil
}

var endpointMu sync.Mutex

func (s Service) Registrations() ([]Endpoint, error) { return s.registrations(false) }
func (s Service) registrations(allowLegacy bool) ([]Endpoint, error) {
	if s.snapshot != nil {
		return append([]Endpoint{}, (*s.snapshot)...), nil
	}
	b, e := os.ReadFile(s.Path)
	if errors.Is(e, os.ErrNotExist) {
		return []Endpoint{}, nil
	}
	if e != nil {
		return nil, e
	}
	var file struct {
		Endpoints []Endpoint `yaml:"endpoints"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if e = dec.Decode(&file); e != nil {
		return nil, fmt.Errorf("%s: %w", s.Path, e)
	}
	seen := map[string]bool{}
	for i, v := range file.Endpoints {
		url, _, e := NormalizeEndpoint(v.ServerURL)
		if e != nil {
			return nil, e
		}
		id := v.ID()
		if seen[id] || v.DeviceID == "" || (!allowLegacy && v.DeviceKey != "") || (v.CredentialsFile == "" && !(allowLegacy && v.DeviceKey != "")) {
			return nil, fmt.Errorf("duplicate or legacy endpoint; reset the device and register again using its installation code")
		}
		seen[id] = true
		file.Endpoints[i].ServerURL = url
		file.Endpoints[i].Mode = ModeServer
	}
	return file.Endpoints, nil
}
func (s Service) Save(v Endpoint) error {
	if v.IsLocal() || v.ServerURL == LocalID {
		return fmt.Errorf("local is built in and cannot be saved as a registration")
	}
	endpointMu.Lock()
	defer endpointMu.Unlock()
	unlock, err := fileutil.Lock(s.Path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	u, _, e := NormalizeEndpoint(v.ServerURL)
	if e != nil {
		return e
	}
	v.ServerURL = u
	id := v.ID()
	if v.DeviceID == "" || v.CredentialsFile == "" || v.DeviceKey != "" {
		return fmt.Errorf("device identity required")
	}
	items, e := s.registrations(true)
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	found := false
	for i, x := range items {
		if x.ID() == id {
			// Re-registering credentials must not undo a local opt-out.
			if x.DisableDevicePorts {
				v.DisableDevicePorts = true
			}
			items[i] = v
			found = true
		}
	}
	if !found {
		items = append(items, v)
	}
	return fileutil.WriteYAML(s.Path, struct {
		Endpoints []Endpoint `yaml:"endpoints"`
	}{items})
}

func (s Service) Get(server string) (Endpoint, error) {
	if server == LocalID {
		return Local(), nil
	}
	id, e := registrationID(server)
	if e != nil {
		return Endpoint{}, e
	}
	items, e := s.Registrations()
	if e != nil {
		return Endpoint{}, e
	}
	for _, v := range items {
		if v.ID() == id {
			return v, nil
		}
	}
	return Endpoint{}, os.ErrNotExist
}
func (s Service) Remove(server string) error {
	if server == LocalID {
		return fmt.Errorf("local is built in and cannot be removed")
	}
	endpointMu.Lock()
	defer endpointMu.Unlock()
	unlock, e := fileutil.Lock(s.Path + ".lock")
	if e != nil {
		return e
	}
	defer unlock()
	id, e := registrationID(server)
	if e != nil {
		return e
	}
	items, e := s.Registrations()
	if e != nil {
		return e
	}
	out := []Endpoint{}
	for _, v := range items {
		if v.ID() != id {
			out = append(out, v)
		}
	}
	return fileutil.WriteYAML(s.Path, struct {
		Endpoints []Endpoint `yaml:"endpoints"`
	}{out})
}

func registrationID(server string) (string, error) {
	if strings.HasPrefix(server, "ws-") && len(server) == 67 {
		return server, nil
	}
	if strings.HasPrefix(server, "http---") || strings.HasPrefix(server, "https---") {
		return server, nil
	}
	_, id, err := NormalizeEndpoint(server)
	return id, err
}
