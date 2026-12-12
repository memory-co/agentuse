package run

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/client/internal/fileutil"
	"github.com/memory-co/agentuse/client/internal/service/harness"
	"github.com/memory-co/agentuse/client/internal/service/session"
	"github.com/memory-co/agentuse/internal/skillbundle"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func normalizeLocalResources(r *Request) error {
	if r.agentVersionID != "" {
		return nil
	}
	if len(r.SkillPackages) > 64 {
		return fmt.Errorf("too many skills")
	}
	hashes := []string{}
	for _, name := range r.SkillPackages {
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(f, skillbundle.MaxArchive+1))
		f.Close()
		if err != nil {
			return err
		}
		meta, err := skillbundle.Inspect(data)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(data)
		hash := hex.EncodeToString(digest[:])
		hashes = append(hashes, hash)
		r.localPackages = append(r.localPackages, data)
		r.assets = append(r.assets, sdk.AssetVersion{Kind: "skill", Name: meta.Name, SHA256: hash, SizeBytes: int64(len(data))})
	}
	config, _ := json.Marshal(struct {
		Harness, Model, Instructions string
		Skills                       []string
	}{r.Harness, r.Model, r.AgentInstructions, hashes})
	r.agentVersionID = uuid.NewSHA1(uuid.NameSpaceURL, config).String()
	return nil
}

func (s *Service) prepareResources(ctx context.Context, m session.Session, r Request, a *harness.Adapter) (func(), error) {
	noop := func() {}
	// A retained native session owns its initialized snapshot. Never re-download latest.
	if _, err := os.Stat(a.EventsPath); err == nil {
		_, err = s.Harness.Status(ctx, *a, a.EventsPath)
		return noop, err
	} else if !os.IsNotExist(err) {
		return noop, err
	}
	if r.Model != "" {
		a.InitArgs = append(a.InitArgs, "--model", r.Model)
	}
	r.AgentInstructions = strings.TrimSpace(r.AgentInstructions) + "\n\n" + ContextInstructions
	dir, err := fileutil.SafePath(s.Sessions.Root, m.EndpointID, m.ConversationID, "sessions", m.ID, "init-resources")
	if err != nil {
		return noop, err
	}
	if err = os.RemoveAll(dir); err != nil {
		return noop, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return noop, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	fail := func(err error) (func(), error) { cleanup(); return noop, err }
	for _, resource := range r.assets {
		switch resource.Kind {
		case "file":
			path, e := s.prepareFile(ctx, m, resource, r.resourceToken)
			if e != nil {
				return fail(e)
			}
			r.AgentInstructions += fmt.Sprintf("\nAsset file (relative to workspace): %q", path)
		case "database", "timeseries":
			r.AgentInstructions += fmt.Sprintf("\nPage data source (%s): %q", resource.Kind, resource.Code)
		case "skill", "repository":
		// Skills are extracted below. External descriptors do not open connections.
		default:
			return fail(fmt.Errorf("unsupported asset kind %q", resource.Kind))
		}
	}
	if r.AgentInstructions != "" {
		name := filepath.Join(dir, "AGENTS.md")
		if err = os.WriteFile(name, []byte(r.AgentInstructions), 0600); err != nil {
			return fail(err)
		}
		a.InitArgs = append(a.InitArgs, "--agents-md", name)
	}
	names := map[string]bool{}
	for index, resource := range r.assets {
		if resource.Kind != "skill" {
			continue
		}
		if !fileutil.Segment(resource.Name) || names[strings.ToLower(resource.Name)] {
			return fail(fmt.Errorf("duplicate/invalid skill name"))
		}
		names[strings.ToLower(resource.Name)] = true
		var data []byte
		if m.EndpointID == "local" {
			data = r.localPackages[index]
		} else {
			var e error
			data, e = s.cachedSkill(ctx, m, resource, r.resourceToken)
			if e != nil {
				return fail(e)
			}
		}

		digest := sha256.Sum256(data)
		if int64(len(data)) != resource.SizeBytes || hex.EncodeToString(digest[:]) != resource.SHA256 {
			return fail(fmt.Errorf("skill package size/digest mismatch"))
		}
		destination := filepath.Join(dir, "skills", resource.Name)
		if err = os.MkdirAll(destination, 0700); err != nil {
			return fail(err)
		}
		metadata, e := skillbundle.Extract(data, destination)
		if e != nil {
			return fail(e)
		}
		if metadata.Name != resource.Name {
			return fail(fmt.Errorf("skill package name mismatch"))
		}
	}
	if len(names) > 0 {
		a.InitArgs = append(a.InitArgs, "--skills-dir", filepath.Join(dir, "skills"))
	}
	return cleanup, nil
}

// The cache is local to the endpoint/conversation and is checked against the
// immutable version descriptor before reuse, including after interrupted writes.
func (s *Service) cachedSkill(ctx context.Context, m session.Session, resource sdk.AssetVersion, token string) ([]byte, error) {
	if resource.SizeBytes <= 0 || resource.SizeBytes > skillbundle.MaxArchive || uuid.Validate(resource.AssetID) != nil || uuid.Validate(resource.ID) != nil {
		return nil, fmt.Errorf("invalid skill package descriptor")
	}
	path, err := fileutil.SafePath(s.Sessions.Root, m.EndpointID, m.ConversationID, ".server", "skills", resource.ID+".zip")
	if err != nil {
		return nil, err
	}
	valid := func(data []byte) bool {
		digest := sha256.Sum256(data)
		return int64(len(data)) == resource.SizeBytes && hex.EncodeToString(digest[:]) == resource.SHA256
	}
	if f, e := os.Open(path); e == nil {
		data, e := io.ReadAll(io.LimitReader(f, resource.SizeBytes+1))
		f.Close()
		if e == nil && valid(data) {
			return data, nil
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	stream, err := s.download(ctx, m, resource, token)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, resource.SizeBytes+1))
	if err != nil {
		return nil, err
	}
	if !valid(data) {
		return nil, fmt.Errorf("skill package size/digest mismatch")
	}
	meta, err := skillbundle.Inspect(data)
	if err != nil {
		return nil, err
	}
	if meta.Name != resource.Name {
		return nil, fmt.Errorf("skill package name mismatch")
	}
	if err = fileutil.Atomic(path, data); err != nil {
		return nil, err
	}
	return data, nil
}

func (s *Service) download(ctx context.Context, m session.Session, v sdk.AssetVersion, token string) (io.ReadCloser, error) {
	if token == "" || uuid.Validate(v.AssetID) != nil || v.Version < 1 || v.SizeBytes < 0 {
		return nil, fmt.Errorf("invalid asset descriptor or credential")
	}
	ep, err := s.Endpoints.GetByID(m.EndpointID)
	if err != nil {
		return nil, err
	}
	expected := fmt.Sprintf("/api/assets/%s/versions/%d/content", v.AssetID, v.Version)
	if v.DownloadPath != expected && v.DownloadPath != workspace.APIPath(ep.WorkspaceID, expected) {
		return nil, fmt.Errorf("invalid asset download path")
	}
	client := sdk.New(ep.ServerURL, token).WithWorkspace(ep.WorkspaceID)
	client.HTTPClient = &http.Client{Timeout: time.Minute, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	return client.DownloadAssetVersion(ctx, "", v.AssetID, v.Version)
}

// Never overwrite user files or another version in the shared conversation workspace.
func (s *Service) prepareFile(ctx context.Context, m session.Session, v sdk.AssetVersion, token string) (string, error) {
	if !fileutil.Segment(v.Filename) || uuid.Validate(v.AssetID) != nil || v.Version < 1 {
		return "", fileutil.ErrInvalid
	}
	version := fmt.Sprint(v.Version)
	dir, err := fileutil.SafePath(s.Sessions.Root, m.EndpointID, m.ConversationID, "workspace", ".agentuse-assets", v.AssetID, version)
	if err != nil {
		return "", err
	}
	stream, err := s.download(ctx, m, v, token)
	if err != nil {
		return "", err
	}
	defer stream.Close()
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".asset-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, hash), io.LimitReader(stream, v.SizeBytes+1))
	err = f.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if err != nil {
		return "", err
	}
	if n != v.SizeBytes || hex.EncodeToString(hash.Sum(nil)) != v.SHA256 {
		return "", fmt.Errorf("asset size/digest mismatch")
	}
	if err = os.Rename(f.Name(), filepath.Join(dir, v.Filename)); err != nil {
		return "", err
	}
	return filepath.Join(".agentuse-assets", v.AssetID, version, v.Filename), nil
}
