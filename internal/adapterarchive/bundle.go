// Package adapterarchive validates portable harnessctl adapter archives.
package adapterarchive

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
)

const MaxArchive = 4 << 20
const maxExpanded = 32 << 20
const Protocol = "harnessctl/3"

var segment = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,99}$`)
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

type Manifest struct {
	Voice struct {
		Protocol string `json:"protocol"`
	} `json:"voice"`
	Name       string   `json:"name"`
	Version    string   `json:"version"`
	Protocol   string   `json:"protocol"`
	Entrypoint string   `json:"entrypoint"`
	Platforms  []string `json:"platforms"`
	Requires   struct {
		Python string   `json:"python"`
		Bin    []string `json:"bin"`
	} `json:"requires"`
	Commands []string `json:"commands"`
	Requests []string `json:"requests"`
}

type Bundle struct {
	Manifest   Manifest
	Files      map[string][]byte
	Executable map[string]bool
	Revision   string
}

func Name(name string) string {
	if name == "claudecode" {
		return "claude"
	}
	return name
}

// BuiltinName reserves the Client adapter names, including the Claude Code alias.
func BuiltinName(name string) bool {
	switch Name(name) {
	case "agy", "claude", "codex", "pi":
		return true
	default:
		return false
	}
}

func Read(raw []byte) (Bundle, error) {
	var out Bundle
	if len(raw) == 0 || len(raw) > MaxArchive {
		return out, fmt.Errorf("invalid harness archive size")
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return out, err
	}
	files := make(map[string][]byte, len(z.File))
	seen := map[string]bool{}
	regular := map[string]bool{}
	executable := map[string]bool{}
	total := int64(0)
	if len(z.File) > 512 {
		return out, fmt.Errorf("too many harness archive entries")
	}
	for _, entry := range z.File {
		name := strings.TrimSuffix(entry.Name, "/")
		if len(name) > 512 || seen[strings.ToLower(name)] || !fs.ValidPath(name) {
			return out, fmt.Errorf("invalid or duplicate archive entry %q", name)
		}
		for _, part := range strings.Split(name, "/") {
			if !segment.MatchString(part) || part == "__pycache__" {
				return out, fmt.Errorf("invalid archive entry %q", name)
			}
		}
		key := strings.ToLower(name)
		seen[key] = true
		if entry.FileInfo().IsDir() {
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > uint64(maxExpanded-total) {
			return out, fmt.Errorf("invalid or oversized archive entry %q", name)
		}
		file, err := entry.Open()
		if err != nil {
			return out, err
		}
		data, readErr := io.ReadAll(io.LimitReader(file, maxExpanded-total+1))
		file.Close()
		if readErr != nil || uint64(len(data)) != entry.UncompressedSize64 {
			return out, fmt.Errorf("invalid archive entry bytes %q", name)
		}
		total += int64(len(data))
		files[name] = data
		regular[key] = true
		executable[name] = entry.Mode().Perm()&0111 != 0
	}
	for name := range seen {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if regular[parent] {
				return out, fmt.Errorf("archive file conflicts with directory %q", parent)
			}
		}
	}
	var manifest Manifest
	if err := json.Unmarshal(files["manifest.json"], &manifest); err != nil {
		return out, fmt.Errorf("invalid harness manifest: %w", err)
	}
	if !namePattern.MatchString(manifest.Name) || !segment.MatchString(manifest.Version) ||
		manifest.Protocol != Protocol || !segment.MatchString(manifest.Entrypoint) || manifest.Entrypoint == "manifest.json" ||
		len(files[manifest.Entrypoint]) == 0 {
		return out, fmt.Errorf("invalid harness name, version, protocol, or entrypoint")
	}
	for _, platform := range manifest.Platforms {
		if !namePattern.MatchString(platform) {
			return out, fmt.Errorf("invalid harness platform %q", platform)
		}
	}
	for _, bin := range manifest.Requires.Bin {
		if !segment.MatchString(bin) {
			return out, fmt.Errorf("invalid native dependency %q", bin)
		}
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	// Match filepath.WalkDir's per-directory ordering in existing Client caches.
	slices.SortFunc(names, func(a, b string) int {
		return slices.Compare(strings.Split(a, "/"), strings.Split(b, "/"))
	})
	digest := sha256.New()
	for _, name := range names {
		digest.Write([]byte(name))
		digest.Write([]byte{0})
		digest.Write(files[name])
	}
	return Bundle{Manifest: manifest, Files: files, Executable: executable, Revision: hex.EncodeToString(digest.Sum(nil))[:16]}, nil
}
