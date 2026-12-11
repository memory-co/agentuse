package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/memory-co/agentuse/client/internal/fileutil"
	"github.com/memory-co/agentuse/internal/adapterarchive"
	"github.com/memory-co/agentuse/internal/protocol"
)

func (s Service) Disabled(name string) bool {
	data, err := os.ReadFile(filepath.Join(s.Root, name, "local", "disabled"))
	return err == nil && strings.TrimSpace(string(data)) != "false"
}

// RemotePackageKey ties a cached package to the authenticated Server, workspace and catalog ID.
func RemotePackageKey(serverID, workspaceID, harnessID string) string {
	sum := sha256.Sum256([]byte(serverID + "\x00" + workspaceID + "\x00" + harnessID))
	return hex.EncodeToString(sum[:])
}

func (s Service) packageDir(name, rev, key string) (string, error) {
	if key == "" {
		return fileutil.SafePath(s.Root, name, rev)
	}
	return fileutil.SafePath(s.Root, ".packages", key, name, rev)
}

// ManagedAdapter resolves only the exact release announced by this Server.
func (s Service) ManagedAdapter(release protocol.HarnessPackage, key string) (Adapter, error) {
	dir, err := s.packageDir(release.Name, release.Revision, key)
	if err != nil {
		return Adapter{}, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return Adapter{}, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Adapter{}, err
	}
	if adapterarchive.Name(m.Name) != release.Name || m.Version != release.Version || m.Protocol != adapterarchive.Protocol ||
		filepath.Base(m.Entrypoint) != m.Entrypoint {
		return Adapter{}, fmt.Errorf("cached harness manifest differs")
	}
	entry, err := fileutil.SafePath(dir, m.Entrypoint)
	if err != nil {
		return Adapter{}, err
	}
	got, err := revision(dir)
	if err != nil {
		return Adapter{}, err
	}
	if got != release.Revision {
		return Adapter{}, fmt.Errorf("cached harness revision differs")
	}
	return Adapter{Name: release.Name, Path: entry, PackageDir: dir, PackageKey: key, Revision: release.Revision,
		Version: m.Version, Manifest: m, Disabled: s.Disabled(release.Name)}, nil
}

func (s Service) Install(release protocol.HarnessPackage, raw []byte, key string) (Adapter, error) {
	sum := sha256.Sum256(raw)
	if int64(len(raw)) != release.SizeBytes || hex.EncodeToString(sum[:]) != release.SHA256 {
		return Adapter{}, fmt.Errorf("downloaded harness archive failed verification")
	}
	bundle, err := adapterarchive.Read(raw)
	if err != nil {
		return Adapter{}, err
	}
	if adapterarchive.Name(bundle.Manifest.Name) != release.Name || bundle.Manifest.Version != release.Version ||
		bundle.Revision != release.Revision {
		return Adapter{}, fmt.Errorf("downloaded harness manifest or revision differs")
	}
	packagesMu.Lock()
	defer packagesMu.Unlock()
	if current, err := s.ManagedAdapter(release, key); err == nil {
		return current, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return Adapter{}, err
	}
	dir, err := s.packageDir(release.Name, release.Revision, key)
	if err != nil {
		return Adapter{}, err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return Adapter{}, err
	}
	temp, err := os.MkdirTemp(filepath.Dir(dir), ".install-")
	if err != nil {
		return Adapter{}, err
	}
	defer os.RemoveAll(temp)
	for name, content := range bundle.Files {
		path := filepath.Join(temp, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return Adapter{}, err
		}
		mode := os.FileMode(0600)
		if name == bundle.Manifest.Entrypoint || bundle.Executable[name] {
			mode = 0700
		}
		if err := os.WriteFile(path, content, mode); err != nil {
			return Adapter{}, err
		}
	}
	if err := os.Rename(temp, dir); err != nil {
		if existing, check := s.ManagedAdapter(release, key); check == nil {
			return existing, nil
		}
		return Adapter{}, err
	}
	return s.ManagedAdapter(release, key)
}

func AvailableAdapter(a Adapter) error { return available(a) }

// ResolveRevision addresses existing sessions independently of the selected version.
func (s Service) ResolveRevision(name, rev, key string) (Adapter, error) {
	a, err := s.resolveRevision(name, rev, key)
	if err != nil {
		return a, err
	}
	return a, available(a)
}

// Import installs a local archive for standalone/offline use.
func (s Service) Import(source io.Reader) (Adapter, error) {
	raw, err := io.ReadAll(io.LimitReader(source, adapterarchive.MaxArchive+1))
	if err != nil {
		return Adapter{}, err
	}
	bundle, err := adapterarchive.Read(raw)
	if err != nil {
		return Adapter{}, err
	}
	sum := sha256.Sum256(raw)
	installed, err := s.Install(protocol.HarnessPackage{Name: adapterarchive.Name(bundle.Manifest.Name), Version: bundle.Manifest.Version,
		Revision: bundle.Revision, SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(raw))}, raw, "")
	if err != nil {
		return Adapter{}, err
	}
	selection := filepath.Join(s.Root, installed.Name, ".local-selection")
	return installed, fileutil.Atomic(selection, []byte(installed.Revision+"\n"))
}
