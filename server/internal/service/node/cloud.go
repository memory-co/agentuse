package node

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/memory-co/agentuse/internal/identity"
	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/internal/protocol"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"github.com/memory-co/agentuse/server/internal/service/provider"
	"github.com/memory-co/agentuse/server/internal/service/router"
	"gorm.io/gorm"
)

func (s *Service) profile(tx *gorm.DB, n models.Node) (provider.Provider, error) {
	sp := Spec(n)
	p, err := provider.Resolve(tx, n.Namespace, sp.ProviderRef, sp.Region, true)
	if err != nil {
		return p, err
	}
	if n.ProviderID == nil || *n.ProviderID != p.ID || p.Spec.Type != n.Provider {
		return p, errors.New("cloud identity mismatch")
	}
	return p, nil
}

func (s *Service) cloud(ctx context.Context, n models.Node, cmd rt.Command) (rt.Report, error) {
	var out rt.Report
	p, err := s.profile(s.DB.Connection().WithContext(ctx), n)
	if err != nil {
		return out, err
	}
	region := cmd.Spec.Region
	if !slices.Equal(n.Status.CloudIdentity, []string{p.Spec.Type, p.Spec.Account, region, n.Type, n.ID}) {
		return out, errors.New("cloud identity mismatch")
	}
	// Cloud TTL is enforced by the Server. A renewal must not redeploy.
	if cmd.Action == "renew" {
		if n.Status.Report.ExternalID == "" || n.Status.Report.Phase != "Running" {
			return out, errors.New("no running cloud workload")
		}
		return n.Status.Report, nil
	}
	if cmd.Action == "start" {
		cmd.Action = "apply"
	}
	err = s.Providers.Call(ctx, p, region, cmd, n.Status.Report.ExternalID, &out)
	if err == nil && cmd.Action == "apply" && (out.Phase != "Running" || out.ExternalID == "") {
		return out, errors.New("cloud runtime not confirmed")
	}
	if err == nil && (cmd.Action == "stop" || cmd.Action == "delete") && out.Phase != "Stopped" {
		return out, errors.New("cloud cleanup not confirmed")
	}
	return out, err
}

type Selection struct {
	Region   string   `json:"region"`
	Type     string   `json:"type"`
	IDs      []string `json:"ids,omitempty"`
	Category string   `json:"category,omitempty"`
}
type Candidate struct {
	provider.Resource
	Region   string `json:"region"`
	Type     string `json:"type"`
	SN       string `json:"sn"`
	Imported bool   `json:"imported"`
	NodeName string `json:"nodeName,omitempty"`
}
type Inventory struct {
	Items     []Candidate      `json:"items"`
	Scopes    []provider.Scope `json:"scopes"`
	FetchedAt int64            `json:"fetchedAt"`
}

func (s *Service) inventory(ctx context.Context, u sdk.User, name string, in Selection) (provider.Provider, Inventory, error) {
	p, snap, err := s.Providers.Inventory(ctx, u, name)
	if err != nil {
		return p, Inventory{}, err
	}
	inventory := Inventory{FetchedAt: snap.FetchedAt, Items: []Candidate{}, Scopes: []provider.Scope{}}
	seen := map[string]bool{}
	for _, scope := range snap.Scopes {
		if in.Region != "" && in.Region != scope.Region || in.Type != "" && in.Type != scope.Type {
			continue
		}
		for _, r := range scope.Resources {
			var sn string
			if p.Spec.Type == "local" && scope.Type == rt.TypeContainer {
				// Use the same full Docker identity as Client-reported containers.
				sn = "docker-" + r.ID
			} else {
				id := r.ID
				if scope.Type == rt.TypeContainer {
					id = "container\x00" + id
				}
				sn = protocol.CloudSN(p.Spec.Type, p.Spec.Account, r.Scope, id)
			}
			if seen[sn] {
				continue
			}
			seen[sn] = true
			inventory.Items = append(inventory.Items, Candidate{Resource: r, SN: sn, Type: scope.Type, Region: scope.Region})
		}
		scope.Resources = nil
		inventory.Scopes = append(inventory.Scopes, scope)
	}
	return p, inventory, nil
}

var invalidName = regexp.MustCompile("[^a-z0-9]+")

func importedName(kind string, r Candidate) string {
	base := strings.Trim(invalidName.ReplaceAllString(strings.ToLower(r.Name), "-"), "-")
	if base == "" {
		base = kind
	}
	if len(base) > 46 {
		base = strings.TrimRight(base[:46], "-")
	}
	return base + "-" + identity.HashSecret(r.SN)[:16]
}

// Include workloads created by AgentUse, which have a local UID before the
// vendor assigns an external resource ID.
func markImported(db *gorm.DB, p provider.Provider, rows []Candidate) error {
	if len(rows) == 0 {
		return nil
	}
	var existing []models.Node
	sources := []string{p.Spec.Type, "local"}
	if p.Spec.Type == "local" {
		sources = []string{"local", "docker"}
	}
	if err := db.Select("id", "name", "status", "type", "provider", "controllable").Where("namespace=? AND provider IN ?", p.Namespace, sources).Find(&existing).Error; err != nil {
		return err
	}
	ids, managed := map[string]string{}, map[[3]string]string{}
	for _, n := range existing {
		ids[n.ID] = n.Name
		ci := n.Status.CloudIdentity
		if n.Controllable && len(ci) == 5 && ci[0] == p.Spec.Type && ci[1] == p.Spec.Account {
			managed[[3]string{ci[2], n.Type, n.Status.Report.ExternalID}] = n.Name
		}
	}
	for i, r := range rows {
		nodeName := ids[r.SN]
		if nodeName == "" {
			nodeName = managed[[3]string{r.Region, r.Type, r.ID}]
		}
		rows[i].NodeName = nodeName
		rows[i].Imported = nodeName != ""
	}
	return nil
}
func (s *Service) Inventory(ctx context.Context, u sdk.User, name string, in Selection) (Inventory, error) {
	p, rows, err := s.inventory(ctx, u, name, in)
	if err != nil {
		return Inventory{}, err
	}
	return rows, markImported(s.DB.Connection().WithContext(ctx), p, rows.Items)
}

type ImportResult struct {
	AddedIDs []string `json:"addedIDs,omitempty"`
	Added    int      `json:"added"`
	Updated  int      `json:"updated"`
	Skipped  int      `json:"skipped"`
}

func (s *Service) Import(ctx context.Context, u sdk.User, name string, in Selection) (ImportResult, error) {
	var result ImportResult
	if len(in.IDs) == 0 || len(in.IDs) > 500 {
		return result, errors.New("select 1 to 500 resources")
	}
	// Only SNs cross the selection boundary. Never accept client-supplied
	// external identities, ownership, phase or control flags.
	p, inventory, err := s.inventory(ctx, u, name, in)
	rows := inventory.Items
	if err != nil {
		return result, err
	}
	wanted := map[string]bool{}
	for _, id := range in.IDs {
		wanted[id] = true
	}
	selected := []Candidate{}
	for _, r := range rows {
		if wanted[r.SN] {
			selected = append(selected, r)
		}
	}
	if len(selected) != len(wanted) {
		return result, errors.New("selection is missing from the saved inventory")
	}
	err = s.DB.Tx(ctx, func(tx *gorm.DB) error {
		current, err := provider.Resolve(tx, p.Namespace, name, selected[0].Region, false)
		if err != nil {
			return err
		}
		if current.ID != p.ID || current.Status.UpdatedAt != p.Status.UpdatedAt {
			return database.ErrResourceConflict
		}
		if err := router.ValidateCategory(tx, p.Namespace, "node", in.Category); err != nil {
			return err
		}
		if err := markImported(tx, p, selected); err != nil {
			return err
		}
		for _, r := range selected {
			now := s.Now().Unix()
			external := []string{p.Spec.Type, p.Spec.Account, r.Scope, r.Type, r.ID}
			var n models.Node
			err := tx.Where("namespace=? AND id=?", p.Namespace, r.SN).Take(&n).Error
			action := "import"
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				if r.Imported {
					result.Skipped++
					continue
				}
				n = models.Node{
					ID: r.SN, Namespace: p.Namespace, Name: importedName(r.Type, r),
					Provider: p.Spec.Type, ProviderID: &p.ID, Type: r.Type, Category: in.Category,
					CreatedBy: "human", Owner: u.ID, Phase: r.Phase,
					Spec:      data(rt.Spec{ProviderRef: p.Name, Region: r.Region}),
					Status:    models.NodeStatus{ObservedGeneration: 1, Generation: 1, CloudIdentity: external},
					CreatedAt: now, UpdatedAt: now,
				}
				if err := database.InsertNode(tx, &n); err != nil {
					return err
				}
				meta := database.ResourceWrite{Name: n.Name, Labels: "{}", Annotations: "{}"}
				if err := meta.Save(tx, n.Namespace, permission.Node, n.ID); err != nil {
					return err
				}
				result.Added++
				result.AddedIDs = append(result.AddedIDs, n.ID)
			case err != nil:
				return err
			case n.Controllable || n.ProviderID != nil && *n.ProviderID != p.ID || !slices.Equal(n.Status.CloudIdentity, external) || n.Phase == "Deleting":
				result.Skipped++
				continue
			default:
				changes := map[string]any{"phase": r.Phase, "updated_at": now}
				if n.ProviderID == nil {
					sp := Spec(n)
					sp.ProviderRef, sp.Region = p.Name, r.Region
					changes["provider_id"], changes["spec"] = p.ID, data(sp)
				}
				if err := tx.Model(&n).Updates(changes).Error; err != nil {
					return err
				}
				result.Updated++
				action = "sync"
			}
			if err := s.record(ctx, tx, u, n, action, map[string]string{"phase": r.Phase, "providerID": p.ID, "region": r.Region}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return ImportResult{}, err
	}
	return result, nil
}
