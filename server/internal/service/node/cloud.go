package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/memory-co/agentuse/internal/protocol"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/memory-co/agentuse/internal/identity"
	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"github.com/memory-co/agentuse/server/internal/service/setting"
	"gorm.io/gorm"
)

func (s *Service) Profiles(ctx context.Context, u sdk.User) ([]setting.NodeProfile, error) {
	return setting.NodeProfiles(s.DB.Connection().WithContext(ctx), workspace.ID(ctx), u.ID)
}

func (s *Service) profile(tx *gorm.DB, n models.Node) (setting.NodeProfile, error) {
	list, err := setting.NodeProfiles(tx, n.Namespace, n.Owner)
	if err != nil {
		return setting.NodeProfile{}, err
	}
	for _, p := range list {
		if n.CloudProfileRef != nil && p.Name == *n.CloudProfileRef && p.Provider == n.Provider {
			if !filepath.IsAbs(os.Getenv("AGENTUSE_NODE_CLOUD_DRIVER")) {
				return p, errors.New("cloud driver is not configured")
			}
			return p, nil
		}
	}
	return setting.NodeProfile{}, permission.ErrForbidden
}

type cloudMachine struct{ ID, Scope, Phase string }

// Only the server operator selects this executable. The adapter gets a single
// profile and command, never shell arguments from the manifest.
func callProvider(ctx context.Context, p setting.NodeProfile, cmd rt.Command, previous string, out any) error {
	path := os.Getenv("AGENTUSE_NODE_CLOUD_DRIVER")
	if !filepath.IsAbs(path) {
		return errors.New("cloud driver is not configured")
	}
	raw, err := json.Marshal(map[string]any{"profile": p, "command": cmd, "externalID": previous})
	if err != nil {
		return err
	}
	proc := exec.CommandContext(ctx, path)
	proc.Stdin = bytes.NewReader(raw)
	stdout, err := proc.StdoutPipe()
	if err != nil {
		return err
	}
	if proc.Start() != nil {
		return errors.New("cloud driver unavailable")
	}
	buf, err := io.ReadAll(io.LimitReader(stdout, 8<<20))
	stdout.Close()
	if proc.Wait() != nil || err != nil || len(buf) >= 8<<20 || json.Unmarshal(buf, out) != nil {
		return errors.New("cloud operation failed; verify provider configuration and resource state")
	}
	return nil
}

func (s *Service) cloud(ctx context.Context, n models.Node, cmd rt.Command) (rt.Report, error) {
	var out rt.Report
	p, err := s.profile(s.DB.Connection().WithContext(ctx), n)
	if err != nil {
		return out, err
	}
	if !slices.Equal(n.Status.CloudIdentity, []string{p.Provider, p.Account, p.Region, n.Type, n.ID}) {
		return out, errors.New("cloud identity mismatch")
	}
	err = callProvider(ctx, p, cmd, n.Status.Report.ExternalID, &out)
	if err == nil && cmd.Action != "logs" && (cmd.Action == "start" || cmd.Action == "renew") && (out.Phase != "Running" || out.ExternalID == "") {
		err = errors.New("cloud runtime not confirmed")
	}
	if err == nil && (cmd.Action == "stop" || cmd.Action == "delete") && out.Phase != "Stopped" {
		err = errors.New("cloud cleanup not confirmed")
	}
	return out, err
}

func (s *Service) Sync(ctx context.Context, u sdk.User, name string) (int, error) {
	list, err := s.Profiles(ctx, u)
	if err != nil {
		return 0, err
	}
	var p setting.NodeProfile
	for _, v := range list {
		if v.Name == name {
			p = v
		}
	}
	if p.Name == "" {
		return 0, database.ErrNotFound
	}
	call, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var machines []cloudMachine
	if err := callProvider(call, p, rt.Command{Action: "list"}, "", &machines); err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	err = s.DB.Tx(ctx, func(tx *gorm.DB) error {
		for _, item := range machines {
			if item.ID == "" || item.Scope == "" || item.Phase != "Running" && item.Phase != "Stopped" && item.Phase != "Unknown" {
				return errors.New("invalid provider inventory")
			}
			external := []string{p.Provider, p.Account, item.Scope, rt.TypeMachine, item.ID}
			sn := protocol.CloudSN(p.Provider, p.Account, item.Scope, item.ID)
			hash := identity.HashSecret(sn)
			if seen[hash] {
				continue
			}
			seen[hash] = true
			var n models.Node
			err := tx.Where("namespace=? AND id=?", p.Namespace, sn).Take(&n).Error
			now := s.Now().Unix()
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				n = models.Node{ID: sn, Namespace: p.Namespace, Name: "machine-" + hash[:16], Provider: p.Provider, CloudProfileRef: &p.Name, Type: rt.TypeMachine, CreatedBy: "human", Owner: u.ID, Phase: item.Phase, Status: models.NodeStatus{ObservedGeneration: 1, Generation: 1, CloudIdentity: external}, CreatedAt: now, UpdatedAt: now}
				if err := insert(tx, &n); err != nil {
					return err
				}
				meta := database.ResourceWrite{Name: n.Name, Labels: "{}", Annotations: "{}"}
				if err := meta.Save(tx, n.Namespace, permission.Node, n.ID); err != nil {
					return err
				}
			case err != nil:
				return err
			case n.Controllable || !slices.Equal(n.Status.CloudIdentity, external) || n.Owner != u.ID || n.Phase == "Deleting":
				return database.ErrResourceConflict
			default:
				if err := tx.Model(&n).Updates(map[string]any{"phase": item.Phase, "updated_at": now}).Error; err != nil {
					return err
				}
			}
			if err := s.record(ctx, tx, u, n, "sync", map[string]string{"phase": item.Phase, "profile": p.Name}); err != nil {
				return err
			}
		}
		return nil
	})
	return len(seen), err
}
