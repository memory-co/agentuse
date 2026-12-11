package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/memory-co/agentuse/client/internal/fileutil"
	"github.com/memory-co/agentuse/internal/adapterarchive"
)

type RecoverySession struct{ Harness, Revision, PackageKey, EventsPath string }

// Recover only handles adapter cancellation at supplied event addresses.
// Session discovery and metadata recovery belong to run/session services.
func (s Service) Recover(ctx context.Context, sessions []RecoverySession) error {
	for _, metadata := range sessions {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := os.Stat(metadata.EventsPath); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		adapter, err := s.resolveRevision(metadata.Harness, metadata.Revision, metadata.PackageKey)
		if err != nil {
			return err
		}
		if err = Cancel(adapter, metadata.EventsPath); err != nil {
			return err
		}
	}
	return nil
}

// resolveRevision also finds a previously installed package after an upgrade.
// Recovery must not use the newly selected adapter for an older session.
func (s Service) resolveRevision(name, want, key string) (Adapter, error) {
	if key != "" {
		dir, err := s.packageDir(name, want, key)
		if err != nil {
			return Adapter{}, err
		}
		return s.readRevision(name, dir, want, key)
	}
	packages, err := s.Packages()
	if err != nil {
		return Adapter{}, err
	}
	if a, ok := packages[name]; ok && a.Revision == want {
		return a, nil
	}
	parent, err := fileutil.SafePath(s.Root, name)
	if err != nil {
		return Adapter{}, err
	}
	direct, err := fileutil.SafePath(parent, want)
	if err != nil {
		return Adapter{}, err
	}
	if adapter, err := s.readRevision(name, direct, want, ""); err == nil {
		return adapter, nil
	} else if !os.IsNotExist(err) {
		return Adapter{}, err
	}
	dirs, err := os.ReadDir(parent)
	if err != nil {
		return Adapter{}, err
	}
	for _, d := range dirs {
		if !d.IsDir() || d.Name() == want || strings.HasPrefix(d.Name(), ".") {
			continue
		}
		dir, err := fileutil.SafePath(parent, d.Name())
		if err != nil {
			return Adapter{}, err
		}
		if adapter, err := s.readRevision(name, dir, want, ""); err == nil {
			return adapter, nil
		} else if !os.IsNotExist(err) {
			return Adapter{}, err
		}
	}
	return Adapter{}, fmt.Errorf("adapter %s revision %s not installed", name, want)
}

func (s Service) readRevision(name, dir, want, key string) (Adapter, error) {
	rev, err := revision(dir)
	if err != nil {
		return Adapter{}, err
	}
	if rev != want {
		return Adapter{}, os.ErrNotExist
	}
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return Adapter{}, err
	}
	var m Manifest
	if err = json.Unmarshal(data, &m); err != nil {
		return Adapter{}, err
	}
	if m.Protocol != adapterarchive.Protocol || !fileutil.Segment(m.Entrypoint) {
		return Adapter{}, fmt.Errorf("invalid recovery adapter")
	}
	return Adapter{Name: name, Path: filepath.Join(dir, m.Entrypoint), PackageDir: dir, PackageKey: key,
		Revision: rev, Version: m.Version, Manifest: m, Disabled: s.Disabled(name)}, nil
}
