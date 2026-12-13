package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/memory-co/agentuse/client/internal/fileutil"
	"github.com/memory-co/agentuse/internal/adapterarchive"
	"github.com/memory-co/agentuse/internal/protocol"
)

type Service struct {
	Root     string
	snapshot *catalog
}
type catalog struct{ packages, available, builtin map[string]Adapter }
type Manifest = adapterarchive.Manifest
type Adapter struct {
	OnInitialized                                                                  func()
	OnSubmitting                                                                   func() error
	InitArgs                                                                       []string
	Name, Path, Revision, Version, PackageDir, PackageKey, HistoryPath, EventsPath string
	Manifest                                                                       Manifest
	Disabled                                                                       bool
	Env                                                                            []string
}

func (a Adapter) CanSteer() bool { return true } // send owns native insertion/queue policy
func (a Adapter) CanAsk() bool   { return len(a.Manifest.Requests) > 0 }
func (a Adapter) CanVoice() bool {
	return a.Manifest.Voice.Protocol == protocol.VoiceCapability && slices.Contains(a.Manifest.Commands, "voice")
}

var packagesMu sync.Mutex

func HarnessRoot(cfg Config) string {
	if cfg.ConfigPath != "" {
		return filepath.Join(filepath.Dir(cfg.ConfigPath), "harness")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".agentuse", "harness")
}
func revision(root string) (string, error) {
	sum := sha256.New()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "__pycache__" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("adapter symlink not allowed: %s", path)
		}
		rel, _ := filepath.Rel(root, path)
		data, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		sum.Write([]byte(filepath.ToSlash(rel)))
		sum.Write([]byte{0})
		sum.Write(data)
		return nil
	})
	return hex.EncodeToString(sum.Sum(nil))[:16], err
}
func (s Service) Packages() (map[string]Adapter, error) {
	if s.snapshot != nil {
		return copyAdapters(s.snapshot.packages), nil
	}
	builtins, err := s.Builtins()
	if err != nil {
		return nil, err
	}
	return s.packages(builtins)
}

func (s Service) packages(builtins map[string]Adapter) (map[string]Adapter, error) {
	packagesMu.Lock()
	defer packagesMu.Unlock()
	entries, e := os.ReadDir(s.Root)
	if os.IsNotExist(e) {
		return copyAdapters(builtins), nil
	}
	if e != nil {
		return nil, e
	}
	out := copyAdapters(builtins)
	for _, entry := range entries {
		if !entry.IsDir() || !fileutil.Segment(entry.Name()) || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		name := entry.Name()
		parent, e := fileutil.SafePath(s.Root, name)
		if e != nil {
			return nil, e
		}
		versions, e := os.ReadDir(parent)
		if e != nil {
			return nil, e
		}
		names := []string{}
		for _, v := range versions {
			if v.IsDir() && !strings.HasPrefix(v.Name(), ".") {
				names = append(names, v.Name())
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(names)))
		ordered := []string{"local"}
		if data, err := os.ReadFile(filepath.Join(parent, ".local-selection")); err == nil {
			if chosen := strings.TrimSpace(string(data)); fileutil.Segment(chosen) && !strings.HasPrefix(chosen, ".") {
				ordered = append(ordered, chosen)
			}
		}
		if _, builtin := builtins[name]; !builtin {
			ordered = append(ordered, names...)
		}
		for _, v := range ordered {
			dir, e := fileutil.SafePath(parent, v)
			if e != nil {
				return nil, e
			}
			data, e := os.ReadFile(filepath.Join(dir, "manifest.json"))
			if os.IsNotExist(e) {
				continue
			}
			if e != nil {
				return nil, e
			}
			var m Manifest
			if e = json.Unmarshal(data, &m); e != nil {
				return nil, e
			}
			if m.Protocol != "harnessctl/3" || m.Entrypoint == "" || filepath.Base(m.Entrypoint) != m.Entrypoint {
				return nil, fmt.Errorf("invalid harnessctl package %s", dir)
			}
			disabled := false
			if b, e := os.ReadFile(filepath.Join(parent, "local", "disabled")); e == nil {
				disabled = strings.TrimSpace(string(b)) != "false"
			}
			if b, e := os.ReadFile(filepath.Join(dir, "disabled")); e == nil {
				disabled = strings.TrimSpace(string(b)) != "false"
			}
			rev, e := revision(dir)
			if e != nil {
				return nil, e
			}
			path, e := fileutil.SafePath(dir, m.Entrypoint)
			if e != nil {
				return nil, e
			}
			out[name] = Adapter{Name: name, Path: path, PackageDir: dir, Revision: rev, Version: m.Version, Manifest: m, Disabled: disabled}
			break
		}
	}
	return out, nil
}

// SaveCommandAdapters installs generic harnessctl executables; it never describes native protocols.
func SaveCommandAdapters(root string, commands map[string]HarnessConfig) error {
	for name, c := range commands {
		dir, e := fileutil.SafePath(root, name, "local")
		if e != nil {
			return e
		}
		if e = os.MkdirAll(dir, 0700); e != nil {
			return e
		}
		if c.Command == "" {
			if c.Disabled {
				if e = os.WriteFile(filepath.Join(dir, "disabled"), []byte("true"), 0600); e != nil {
					return e
				}
			}
			continue
		}
		quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
		parts := []string{quote(c.Command)}
		for _, a := range c.Args {
			parts = append(parts, quote(a))
		}
		if e = os.WriteFile(filepath.Join(dir, "harnessctl"), []byte("#!/bin/sh\nexec "+strings.Join(parts, " ")+" \"$@\"\n"), 0700); e != nil {
			return e
		}
		m := map[string]any{"name": name, "version": "local", "protocol": "harnessctl/3", "entrypoint": "harnessctl", "commands": []string{"init", "send", "cancel", "status", "reply"}, "requests": []string{"permission", "question"}}
		b, _ := json.Marshal(m)
		if e = os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0600); e != nil {
			return e
		}
		if c.Disabled {
			if e = os.WriteFile(filepath.Join(dir, "disabled"), []byte("true"), 0600); e != nil {
				return e
			}
		} else if e = os.Remove(filepath.Join(dir, "disabled")); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	return nil
}

func copyAdapters(in map[string]Adapter) map[string]Adapter {
	out := make(map[string]Adapter, len(in))
	for name, a := range in {
		out[name] = a
	}
	return out
}

// Freeze captures the package catalog, dependencies and executable paths once.
// Local packages are copied to content-addressed directories so edits apply only
// after restart, including when a later task starts another harnessctl process.
func (s *Service) Freeze(overrides map[string]HarnessConfig) error {
	if s.snapshot != nil {
		return nil
	}
	builtins, err := s.Builtins()
	if err != nil {
		return err
	}
	packages, err := s.packages(builtins)
	if err != nil {
		return err
	}
	for name, a := range packages {
		if filepath.Base(a.PackageDir) != "local" {
			continue
		}
		target, err := fileutil.SafePath(s.Root, name, a.Revision)
		if err != nil {
			return err
		}
		if _, err = os.Stat(filepath.Join(target, "manifest.json")); os.IsNotExist(err) {
			staging, err := os.MkdirTemp(filepath.Dir(target), ".install-")
			if err != nil {
				return err
			}
			err = filepath.WalkDir(a.PackageDir, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() && d.Name() == "__pycache__" {
					return filepath.SkipDir
				}
				rel, _ := filepath.Rel(a.PackageDir, path)
				out := filepath.Join(staging, rel)
				if d.IsDir() {
					return os.MkdirAll(out, 0700)
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				info, err := d.Info()
				if err != nil {
					return err
				}
				return os.WriteFile(out, data, info.Mode().Perm())
			})
			if err == nil {
				err = os.Rename(staging, target)
			}
			if err != nil {
				os.RemoveAll(staging)
				return err
			}
		} else if err != nil {
			return err
		}
		a.PackageDir = target
		a.Path = filepath.Join(target, a.Manifest.Entrypoint)
		packages[name] = a
	}
	for name, c := range overrides {
		a := packages[name]
		if c.Command != "" {
			a.Name = name
			a.Path = c.Command
			a.Version = "local"
			a.Manifest = Manifest{Requests: []string{"question", "permission"}}
		}
		a.Disabled = c.Disabled
		packages[name] = a
	}
	found := map[string]Adapter{}
	for name, a := range packages {
		if available(a) == nil {
			found[name] = a
		}
	}
	s.snapshot = &catalog{packages: packages, available: found, builtin: builtins}
	return nil
}
func (s Service) Available() map[string]Adapter {
	if s.snapshot != nil {
		return copyAdapters(s.snapshot.available)
	}
	packages, _ := s.Packages()
	out := map[string]Adapter{}
	for name, a := range packages {
		if available(a) == nil {
			out[name] = a
		}
	}
	return out
}
