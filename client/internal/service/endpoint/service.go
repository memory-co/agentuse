package endpoint

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/memory-co/agentuse/client/internal/fileutil"
	"github.com/memory-co/agentuse/internal/workspace"
	"gopkg.in/yaml.v3"
)

const LocalID = "local"
const ModeLocal = "local"
const ModeServer = "server"

// A Profile names one Server + namespace registration. The derived endpoint
// ID remains stable when the profile is renamed or temporarily disabled.
type Profile struct {
	DisableDevicePorts bool   `yaml:"disable_device_ports,omitempty" json:"-"`
	WorkspaceID        string `yaml:"namespace,omitempty" json:"workspace_id,omitempty"`
	CredentialsFile    string `yaml:"credentials_file,omitempty" json:"-"`
	Mode               string `yaml:"-" json:"mode"`
	Name               string `yaml:"-" json:"name"`
	ServerURL          string `yaml:"server_url" json:"server_url"`
	Enabled            bool   `yaml:"enabled" json:"enabled"`
	DeviceID           string `yaml:"device_id" json:"device_id"`
	DeviceKey          string `yaml:"-" json:"-"`
}

func (e Profile) ID() string {
	if e.IsLocal() {
		return LocalID
	}
	server, id, _ := NormalizeEndpoint(e.ServerURL)
	if workspace.OrDefault(e.WorkspaceID) == workspace.DefaultID {
		return id
	}
	return fmt.Sprintf("ws-%x", sha256.Sum256([]byte(server+"\x00"+e.WorkspaceID)))
}
func (e Profile) IsLocal() bool { return e.Mode == ModeLocal }
func Local() Profile            { return Profile{Name: "本地调试", Enabled: true, Mode: ModeLocal} }
func DefaultPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".agentuse", "profiles")
}

// The basename is the profile name. Keep it portable across filesystems.
var profileName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,95}$`)
var reservedName = regexp.MustCompile(`^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\.|$)`)

func validName(name string) bool {
	return profileName.MatchString(name) && !strings.HasSuffix(name, ".") && name != LocalID && !reservedName.MatchString(name)
}

func defaultName(p Profile) string {
	_, host, _ := strings.Cut(p.ServerURL, "://")
	name := strings.ReplaceAll(host, ":", "-")
	if ns := workspace.OrDefault(p.WorkspaceID); ns != workspace.DefaultID {
		name += "-" + ns
	}
	if validName(name) {
		return name
	}
	return fmt.Sprintf("server-%x", sha256.Sum256([]byte(p.ID())))[:23]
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
func (s Service) List() ([]Profile, error) {
	items, e := s.Registrations()
	if e != nil {
		return nil, e
	}
	return append([]Profile{Local()}, items...), nil
}
func (s Service) GetByID(id string) (Profile, error) {
	items, e := s.List()
	if e != nil {
		return Profile{}, e
	}
	for _, ep := range items {
		if ep.ID() == id {
			return ep, nil
		}
	}
	return Profile{}, os.ErrNotExist
}

type Service struct {
	Path     string
	snapshot *[]Profile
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

func (s Service) Registrations() ([]Profile, error) {
	if s.snapshot != nil {
		return append([]Profile{}, (*s.snapshot)...), nil
	}
	if s.Path == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var profiles []Profile
	seen := map[string]string{}
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".yaml")
		if !ok {
			continue
		}
		if !validName(name) || !entry.Type().IsRegular() {
			return nil, fmt.Errorf("invalid profile file %q", entry.Name())
		}
		path, err := fileutil.SafePath(s.Path, entry.Name())
		if err != nil {
			return nil, err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var v Profile
		dec := yaml.NewDecoder(bytes.NewReader(b))
		dec.KnownFields(true)
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if dec.Decode(new(any)) != io.EOF {
			return nil, fmt.Errorf("%s: expected one YAML document", path)
		}
		v.Name, v.Mode = name, ModeServer
		v.ServerURL, _, err = NormalizeEndpoint(v.ServerURL)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if v.DeviceID == "" || v.CredentialsFile == "" {
			return nil, fmt.Errorf("%s: missing client credentials", path)
		}
		if prev := seen[v.ID()]; prev != "" {
			return nil, fmt.Errorf("profiles %q and %q have the same server and namespace", prev, name)
		}
		seen[v.ID()] = name
		profiles = append(profiles, v)
	}
	return profiles, nil
}

func (s Service) Save(v Profile) error {
	_, err := s.save(v, nil)
	return err
}

func (s Service) path(name string) string { return filepath.Join(s.Path, name+".yaml") }

func (s Service) update(fn func([]Profile) error) error {
	if s.snapshot != nil || s.Path == "" {
		return fmt.Errorf("profile directory is not writable")
	}
	endpointMu.Lock()
	defer endpointMu.Unlock()
	if err := os.MkdirAll(s.Path, 0700); err != nil {
		return err
	}
	unlock, err := fileutil.Lock(filepath.Join(s.Path, ".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	items, err := s.Registrations()
	if err != nil {
		return err
	}
	return fn(items)
}

func (s Service) save(v Profile, storeCredentials func() error) (Profile, error) {
	if v.IsLocal() || v.ServerURL == LocalID {
		return Profile{}, fmt.Errorf("local is built in and cannot be saved as a registration")
	}
	u, _, err := NormalizeEndpoint(v.ServerURL)
	if err != nil {
		return Profile{}, err
	}
	v.ServerURL = u
	if v.DeviceID == "" || v.CredentialsFile == "" || v.DeviceKey != "" {
		return Profile{}, fmt.Errorf("device identity required")
	}
	err = s.update(func(items []Profile) error {
		for _, prev := range items {
			if prev.ID() != v.ID() {
				continue
			}
			if v.Name != "" && v.Name != prev.Name {
				return fmt.Errorf("server and namespace already registered as %q, use profile rename", prev.Name)
			}
			v.Name = prev.Name
			if storeCredentials != nil {
				v.DisableDevicePorts = prev.DisableDevicePorts
				v.Enabled = prev.Enabled
			}
		}
		if v.Name == "" {
			v.Name = defaultName(v)
		}
		if !validName(v.Name) {
			return fmt.Errorf("invalid profile name %q", v.Name)
		}
		for _, prev := range items {
			if prev.ID() != v.ID() && prev.Name == v.Name {
				return fmt.Errorf("profile %q already exists", v.Name)
			}
		}
		if storeCredentials != nil {
			if err := storeCredentials(); err != nil {
				return err
			}
		}
		return fileutil.WriteYAML(s.path(v.Name), v)
	})
	return v, err
}

func (s Service) GetProfile(name string) (Profile, error) {
	items, err := s.Registrations()
	if err != nil {
		return Profile{}, err
	}
	for _, v := range items {
		if v.Name == name {
			return v, nil
		}
	}
	return Profile{}, fmt.Errorf("unknown profile %q", name)
}

func (s Service) ConfigureProfile(name, next string, enabled *bool) error {
	if !validName(next) {
		return fmt.Errorf("invalid profile name %q", next)
	}
	return s.update(func(items []Profile) error {
		var current *Profile
		for i, v := range items {
			if v.Name == name {
				current = &items[i]
			} else if v.Name == next {
				return fmt.Errorf("profile %q already exists", next)
			}
		}
		if current == nil {
			return fmt.Errorf("unknown profile %q", name)
		}
		if enabled != nil && current.Enabled != *enabled {
			current.Enabled = *enabled
			if err := fileutil.WriteYAML(s.path(name), current); err != nil {
				return err
			}
		}
		if name != next {
			return os.Rename(s.path(name), s.path(next))
		}
		return nil
	})
}

func (s Service) Get(server string) (Profile, error) {
	if server == LocalID {
		return Local(), nil
	}
	id, e := registrationID(server)
	if e != nil {
		return Profile{}, e
	}
	items, e := s.Registrations()
	if e != nil {
		return Profile{}, e
	}
	for _, v := range items {
		if v.ID() == id {
			return v, nil
		}
	}
	return Profile{}, os.ErrNotExist
}
func (s Service) Remove(server string) error {
	if server == LocalID {
		return fmt.Errorf("local is built in and cannot be removed")
	}
	id, err := registrationID(server)
	if err != nil {
		return err
	}
	return s.update(func(items []Profile) error {
		for _, v := range items {
			if v.ID() == id {
				return os.Remove(s.path(v.Name))
			}
		}
		return nil
	})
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
