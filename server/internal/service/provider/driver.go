package provider

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/memory-co/agentuse/infractl"
	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"gorm.io/gorm"
)

func (s *Service) openSecret(p models.Provider) (Secret, error) {
	if p.AuthType == "ambient" || p.AuthType == "docker" {
		// Namespace admins cannot opt themselves into the host's cloud identity.
		target := p.Account
		if p.AuthType == "docker" {
			// The engine ID is discovered only after the operator authorizes access.
			target = "docker"
		}
		grant := strings.Join([]string{p.Namespace, p.Type, target}, "/")
		if !slices.Contains(strings.Split(os.Getenv("AGENTUSE_PROVIDER_AMBIENT"), ","), grant) {
			if p.AuthType == "docker" {
				return nil, errors.New("local Docker requires Server authorization via AGENTUSE_PROVIDER_AMBIENT=" + grant)
			}
			return nil, errors.New("ambient identity not authorized by server operator")
		}
		return nil, nil
	}
	a, err := s.encryption()
	if err != nil {
		return nil, err
	}
	raw, err := a.Open(nil, nil, p.Credentials, aad(p))
	var c Secret
	if err != nil || json.Unmarshal(raw, &c) != nil {
		return nil, errors.New("cannot open provider credentials")
	}
	return c, nil
}

// initialRegion selects an endpoint for identity operations only.
func initialRegion(sp Spec) string {
	if len(sp.Regions) > 0 {
		return sp.Regions[0]
	}
	m, _ := infractl.Lookup(sp.Type)
	return m.DefaultRegion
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

func (s *Service) verify(ctx context.Context, p models.Provider, region string) error {
	var result struct {
		Account string `json:"account"`
	}
	err := s.invoke(ctx, p, region, rt.Command{Action: "verify"}, "", &result)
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
func (s *Service) Call(ctx context.Context, v Provider, region string, cmd rt.Command, previous string, out any) error {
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
	manage := cmd.Action != "regions" && cmd.Action != "list" && cmd.Action != "get"
	if !permitsRegion(current.Spec, region) || manage && !current.Spec.Manage {
		return permission.ErrForbidden
	}
	return s.invoke(ctx, p, region, cmd, previous, out)
}

func (s *Service) invoke(ctx context.Context, p models.Provider, region string, cmd rt.Command, previous string, out any) error {
	c, err := s.openSecret(p)
	if err != nil {
		return err
	}
	return s.runDriver(ctx, p, region, cmd, previous, out, c)
}

func (s *Service) runDriver(ctx context.Context, p models.Provider, region string, cmd rt.Command, previous string, out any, c Secret) error {
	var cfg Config
	if json.Unmarshal([]byte(p.Spec), &cfg) != nil {
		return errors.New("invalid provider settings")
	}
	if s.Disabled {
		return errors.New("infra.enabled is false")
	}
	req := infractl.Request{APIVersion: infractl.Version, Profile: infractl.Profile{
		Provider: p.Type, Account: p.Account, Region: region, AuthType: p.AuthType, Options: cfg.Options, Credentials: c,
	}, Command: cmd, ExternalID: previous}
	return infractl.Run(ctx, req, out)
}
