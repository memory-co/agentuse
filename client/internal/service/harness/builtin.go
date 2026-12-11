package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"

	bundled "github.com/memory-co/agentuse/harnessctl"
	"github.com/memory-co/agentuse/internal/adapterarchive"
	"github.com/memory-co/agentuse/internal/protocol"
)

const BuiltinPackageKey = "builtin"

// Builtins is the catalog compiled into this Client, independent of remote or manual packages.
func (s Service) Builtins() (map[string]Adapter, error) {
	if s.snapshot != nil {
		return copyAdapters(s.snapshot.builtin), nil
	}
	paths, err := fs.Glob(bundled.Bundles, "bundles/*.zip")
	if err != nil {
		return nil, err
	}
	items := make(map[string]Adapter, len(paths))
	for _, path := range paths {
		raw, err := bundled.Bundles.ReadFile(path)
		if err != nil {
			return nil, err
		}
		bundle, err := adapterarchive.Read(raw)
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256(raw)
		release := protocol.HarnessPackage{Name: adapterarchive.Name(bundle.Manifest.Name),
			Version: bundle.Manifest.Version, Revision: bundle.Revision, SHA256: hex.EncodeToString(digest[:]), SizeBytes: int64(len(raw))}
		adapter, err := s.Install(release, raw, BuiltinPackageKey)
		if err != nil {
			return nil, err
		}
		items[adapter.Name] = adapter
	}
	return items, nil
}
