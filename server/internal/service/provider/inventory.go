package provider

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/memory-co/agentuse/infractl"
	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"gorm.io/gorm"
)

// Keep only the public inventory projection. Node identity and membership are
// computed separately, so an import never makes the cached list stale.
type Resource struct {
	ID        string `json:"id"`
	Scope     string `json:"scope"`
	Name      string `json:"name"`
	Phase     string `json:"phase"`
	Zone      string `json:"zone,omitempty"`
	Model     string `json:"model,omitempty"`
	PrivateIP string `json:"privateIP,omitempty"`
	PublicIP  string `json:"publicIP,omitempty"`
}

type Scope struct {
	Region    string     `json:"region"`
	Type      string     `json:"type"`
	FetchedAt int64      `json:"fetchedAt"`
	Failed    bool       `json:"failed,omitempty"`
	Resources []Resource `json:"resources,omitempty"`
}
type Snapshot struct {
	FetchedAt int64   `json:"fetchedAt"`
	Scopes    []Scope `json:"scopes"`
}

// Inventory only reads the last manual refresh, including after a server restart.
func (s *Service) Inventory(ctx context.Context, u sdk.User, name string) (Provider, Snapshot, error) {
	var snap Snapshot
	if !u.IsAdmin() {
		return Provider{}, snap, permission.ErrForbidden
	}
	row, err := lookup(s.DB.Connection().WithContext(ctx).Omit("credentials"), workspace.ID(ctx), name)
	if err != nil {
		return Provider{}, snap, err
	}
	p, err := public(row)
	if err != nil {
		return Provider{}, snap, err
	}
	if row.Inventory != nil && json.Unmarshal([]byte(*row.Inventory), &snap) != nil {
		return p, snap, errors.New("invalid saved inventory")
	}
	return p, snap, nil
}

func (s *Service) regions(ctx context.Context, p Provider, region string) ([]string, error) {
	if region != "" {
		if !permitsRegion(p.Spec, region) {
			return nil, permission.ErrForbidden
		}
		return []string{region}, nil
	}
	if len(p.Spec.Regions) > 0 {
		return p.Spec.Regions, nil
	}
	var rows []string
	if err := s.Call(ctx, p, initialRegion(p.Spec), rt.Command{Action: "regions"}, "", &rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 || len(rows) > 128 {
		return nil, errors.New("no usable cloud regions")
	}
	for _, r := range rows {
		if !label.MatchString(r) {
			return nil, errors.New("invalid cloud region")
		}
	}
	slices.Sort(rows)
	return slices.Compact(rows), nil
}

// Bound concurrent CLI processes even when multiple administrators refresh at once.
var discoverySlots = make(chan struct{}, 4)

func (s *Service) listScope(ctx context.Context, p Provider, region, kind string) ([]Resource, error) {
	select {
	case discoverySlots <- struct{}{}:
		defer func() { <-discoverySlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	var rows []Resource
	cmd := rt.Command{Action: "list", Spec: rt.Spec{Type: kind}}
	m, _ := infractl.Lookup(p.Spec.Type)
	if err := s.Call(ctx, p, region, cmd, "", &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, errors.New("expected an inventory array")
	}
	for _, r := range rows {
		if r.ID == "" || strings.ContainsRune(r.ID, 0) || (r.Scope != region && !(m.ZonalMachines && kind == "machine" && strings.HasPrefix(r.Scope, region+"-"))) || !slices.Contains([]string{"Running", "Stopped", "Unknown"}, r.Phase) {
			return nil, errors.New("invalid provider inventory")
		}
	}
	return rows, nil
}

// Refresh replaces successful scopes, including empty ones. A failed scope
// retains its previous rows and timestamp. No transaction spans a cloud call.
func (s *Service) Refresh(ctx context.Context, u sdk.User, name, region, kind string) error {
	p, old, err := s.Inventory(ctx, u, name)
	if err != nil {
		return err
	}
	m, ok := infractl.Lookup(p.Spec.Type)
	var kinds []string
	for _, k := range []string{"machine", "container"} {
		if m.Supports(k, "list") {
			kinds = append(kinds, k)
		}
	}
	if !ok || len(kinds) == 0 {
		return errors.New("inventory unsupported by adapter")
	}
	if kind != "" {
		if !slices.Contains(kinds, kind) {
			return errors.New("choose machine or container")
		}
		kinds = []string{kind}
	}
	call, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	regions, err := s.regions(call, p, region)
	if err != nil {
		return err
	}
	next := Snapshot{}
	prior := map[[2]string]Scope{}
	for _, scope := range old.Scopes {
		prior[[2]string{scope.Region, scope.Type}] = scope
		if (region != "" && region != scope.Region) || (kind != "" && kind != scope.Type) {
			next.Scopes = append(next.Scopes, scope)
		}
	}
	offset := len(next.Scopes)
	for _, r := range regions {
		for _, k := range kinds {
			next.Scopes = append(next.Scopes, Scope{Region: r, Type: k})
		}
	}
	const maxBytes = 32 << 20
	var size atomic.Int64
	var wg sync.WaitGroup
	for i := offset; i < len(next.Scopes); i++ {
		wg.Go(func() {
			scope := &next.Scopes[i]
			rows, e := s.listScope(call, p, scope.Region, scope.Type)
			if e != nil {
				scope.Failed = true
				last := prior[[2]string{scope.Region, scope.Type}]
				scope.Resources, scope.FetchedAt = last.Resources, last.FetchedAt
				return
			}
			// Stop accumulating large inventories before the final JSON encoding.
			encoded, err := json.Marshal(rows)
			if err != nil || size.Add(int64(len(encoded))) > maxBytes {
				cancel()
				return
			}
			scope.Resources, scope.FetchedAt = rows, s.Now().Unix()
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if size.Load() > maxBytes {
		return errors.New("provider inventory exceeds 32 MiB")
	}
	if !slices.ContainsFunc(next.Scopes[offset:], func(scope Scope) bool { return !scope.Failed }) {
		return errors.New("cloud inventory refresh failed; previous inventory retained")
	}
	next.FetchedAt = s.Now().Unix()
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if len(raw) > maxBytes {
		return errors.New("provider inventory exceeds 32 MiB")
	}
	return s.DB.Tx(ctx, func(tx *gorm.DB) error {
		result := tx.Model(&models.Provider{}).Where("namespace=? AND id=? AND updated_at=?", p.Namespace, p.ID, p.Status.UpdatedAt).
			Updates(map[string]any{"inventory": models.JSON(raw), "updated_at": max(s.Now().UnixMilli(), p.Status.UpdatedAt+1)})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return database.ErrResourceConflict
		}
		return s.record(ctx, tx, u, models.Provider{ID: p.ID, Name: p.Name, Type: p.Spec.Type, Account: p.Spec.Account}, "refresh", false)
	})
}
