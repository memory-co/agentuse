package endpoint

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/memory-co/agentuse/client/internal/fileutil"
	"github.com/memory-co/agentuse/internal/clientprofile"
	"github.com/memory-co/agentuse/internal/workspace"
)

const LocalID = clientprofile.LocalID

type Profile = clientprofile.Profile
type Material = clientprofile.Material

func Local() Profile { return Profile{Name: "本地调试", Mode: LocalID} }
func DefaultPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".agentuse", "profiles")
}

func defaultName(p Profile) string {
	_, host, _ := strings.Cut(p.ServerURL, "://")
	name := strings.ReplaceAll(host, ":", "-")
	if ns := workspace.OrDefault(p.WorkspaceID); ns != workspace.DefaultID {
		name += "-" + ns
	}
	if clientprofile.ValidName(name) {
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

func (s Service) Views(selected func(string) bool) ([]View, error) {
	items, e := s.List()
	if e != nil {
		return nil, e
	}
	out := make([]View, 0, len(items))
	for _, ep := range items {
		out = append(out, View{WorkspaceID: ep.WorkspaceID, ID: ep.ID(), Name: ep.Name, ServerURL: ep.ServerURL, Enabled: ep.IsLocal() || (ep.DeviceID != "" && selected(ep.Name)), Mode: ep.Mode})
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
		if !clientprofile.ValidName(name) || !entry.Type().IsRegular() {
			return nil, fmt.Errorf("invalid profile file %q", entry.Name())
		}
		path, err := fileutil.SafePath(s.Path, entry.Name())
		if err != nil {
			return nil, err
		}
		v, err := clientprofile.Read(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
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
	_, err := s.save(v)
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

func (s Service) save(v Profile) (Profile, error) {
	if v.IsLocal() || v.ServerURL == LocalID {
		return Profile{}, fmt.Errorf("local is built in and cannot be saved as a registration")
	}
	u, _, err := clientprofile.NormalizeEndpoint(v.ServerURL)
	if err != nil {
		return Profile{}, err
	}
	v.ServerURL = u
	if v.DeviceID == "" || v.Auth.Fingerprint == "" || v.Auth.PrivateKey == "" {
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
		}
		if v.Name == "" {
			v.Name = defaultName(v)
		}
		if v.Name == clientprofile.Self || !clientprofile.ValidName(v.Name) {
			return fmt.Errorf("invalid profile name %q", v.Name)
		}
		for _, prev := range items {
			if prev.ID() != v.ID() && prev.Name == v.Name {
				return fmt.Errorf("profile %q already exists", v.Name)
			}
		}
		return v.Write(s.path(v.Name))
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

func (s Service) RenameProfile(name, next string) error {
	if name == clientprofile.Self || next == clientprofile.Self || !clientprofile.ValidName(next) {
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
				if v.Name == clientprofile.Self {
					return fmt.Errorf("self is managed by Server")
				}
				return os.Remove(s.path(v.Name))
			}
		}
		return nil
	})
}

func registrationID(server string) (string, error) {
	if strings.HasPrefix(server, "self-") || (strings.HasPrefix(server, "ws-") && len(server) == 67) {
		return server, nil
	}
	if strings.HasPrefix(server, "http---") || strings.HasPrefix(server, "https---") {
		return server, nil
	}
	_, id, err := clientprofile.NormalizeEndpoint(server)
	return id, err
}
