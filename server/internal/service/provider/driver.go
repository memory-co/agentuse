package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"gorm.io/gorm"
)

func openSecret(p models.Provider) (*Secret, error) {
	if p.AuthType == "ambient" {
		// Namespace admins cannot opt themselves into the host's cloud identity.
		grant := strings.Join([]string{p.Namespace, p.Type, p.Account}, "/")
		if !slices.Contains(strings.Split(os.Getenv("AGENTUSE_PROVIDER_AMBIENT"), ","), grant) {
			return nil, errors.New("ambient identity not authorized by server operator")
		}
		return nil, nil
	}
	a, err := encryption()
	if err != nil {
		return nil, err
	}
	raw, err := a.Open(nil, nil, p.Credentials, aad(p))
	var c Secret
	if err != nil || json.Unmarshal(raw, &c) != nil {
		return nil, errors.New("cannot open provider credentials")
	}
	return &c, nil
}

// initialRegion selects an endpoint for identity operations only.
func initialRegion(sp Spec) string {
	if len(sp.Regions) > 0 {
		return sp.Regions[0]
	}
	return map[string]string{"aliyun": "cn-hangzhou", "aws": "us-east-1", "gcp": "us-central1"}[sp.Type]
}
func permitsRegion(sp Spec, region string) bool {
	return label.MatchString(region) && (len(sp.Regions) == 0 || slices.Contains(sp.Regions, region))
}

// Resolve looks up a grant in the target namespace and checks placement.
func Resolve(tx *gorm.DB, ns, name, region string, manage bool) (Provider, error) {
	p, err := lookup(tx.Omit("credentials", "inventory"), ns, name)
	if err != nil {
		return Provider{}, err
	}
	v, err := public(p)
	if err != nil {
		return Provider{}, err
	}
	if !permitsRegion(v.Spec, region) || manage && !v.Spec.Manage {
		return Provider{}, permission.ErrForbidden
	}
	return v, nil
}

func verify(ctx context.Context, p models.Provider, region string) error {
	var result struct {
		Account string `json:"account"`
	}
	err := invoke(ctx, p, region, map[string]string{"action": "verify"}, "", &result)
	if err != nil {
		return err
	}
	if result.Account != p.Account {
		return ErrVerification
	}
	return nil
}

// Call keeps the decrypted credential inside the provider boundary. The
// command is constructed by trusted services, never forwarded from HTTP.
func (s *Service) Call(ctx context.Context, v Provider, region string, manage bool, cmd any, previous string, out any) error {
	if workspace.ID(ctx) != v.Namespace {
		return permission.ErrForbidden
	}
	p, err := lookup(s.DB.Connection().WithContext(ctx).Omit("inventory"), v.Namespace, v.Name)
	if err != nil {
		return err
	}
	if p.ID != v.ID || p.UpdatedAt != v.Status.UpdatedAt {
		return database.ErrResourceConflict
	}
	current, err := public(p)
	if err != nil {
		return err
	}
	if !permitsRegion(current.Spec, region) || manage && !current.Spec.Manage {
		return permission.ErrForbidden
	}
	return invoke(ctx, p, region, cmd, previous, out)
}

func invoke(ctx context.Context, p models.Provider, region string, cmd any, previous string, out any) error {
	c, err := openSecret(p)
	if err != nil {
		return err
	}
	return runDriver(ctx, p, region, cmd, previous, out, c)
}

func runDriver(ctx context.Context, p models.Provider, region string, cmd any, previous string, out any, c *Secret) error {
	path := os.Getenv("AGENTUSE_NODE_CLOUD_DRIVER")
	if !filepath.IsAbs(path) {
		return errors.New("configure AGENTUSE_NODE_CLOUD_DRIVER with an absolute path")
	}
	var cfg Config
	if json.Unmarshal([]byte(p.Spec), &cfg) != nil {
		return errors.New("invalid provider settings")
	}
	raw, err := json.Marshal(map[string]any{"profile": map[string]any{"provider": p.Type, "account": p.Account, "region": region, "authType": p.AuthType, "options": cfg.Options, "credentials": c}, "command": cmd, "externalID": previous})
	if err != nil {
		return err
	}
	call, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	proc := exec.CommandContext(call, path)
	proc.Stdin = bytes.NewReader(raw)
	proc.Env = []string{"PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}
	if p.AuthType != "ambient" {
		home, err := os.MkdirTemp("", "agentuse-provider-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(home)
		proc.Env = append(proc.Env, "HOME="+home, "TMPDIR="+home)
	}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "SSL_CERT_FILE" || k == "SSL_CERT_DIR" || p.AuthType == "ambient" && (k == "HOME" || strings.HasPrefix(k, "AWS_") || strings.HasPrefix(k, "ALIBABA_CLOUD_") || strings.HasPrefix(k, "GOOGLE_") || strings.HasPrefix(k, "CLOUDSDK_")) {
			proc.Env = append(proc.Env, kv)
		}
	}
	stdout, err := proc.StdoutPipe()
	if err != nil {
		return err
	}
	if proc.Start() != nil {
		return errors.New("cloud driver unavailable")
	}
	const limit = 8 << 20
	buf, err := io.ReadAll(io.LimitReader(stdout, limit))
	stdout.Close()
	if proc.Wait() != nil || err != nil || len(buf) >= limit || json.Unmarshal(buf, out) != nil {
		return errors.New("cloud request failed; check identity, permissions, region and server driver")
	}
	return nil
}
