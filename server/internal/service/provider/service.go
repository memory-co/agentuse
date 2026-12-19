// Package provider owns cloud identities and their namespace-scoped authorizations.
package provider

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/operation"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"gorm.io/gorm"
)

type Service struct {
	DB         *database.DB
	Operations *operation.Service
	Now        func() time.Time
}
type Config struct {
	Regions []string          `json:"regions"`
	Options map[string]string `json:"options,omitempty"`
	Manage  bool              `json:"manage,omitempty"`
}
type Secret struct {
	AccessKey      string `json:"accessKey,omitempty"`
	SecretKey      string `json:"secretKey,omitempty"`
	Token          string `json:"token,omitempty"`
	RoleARN        string `json:"roleArn,omitempty"`
	ServiceAccount string `json:"serviceAccount,omitempty"`
}
type Spec struct {
	Type     string `json:"type"`
	Account  string `json:"account"`
	AuthType string `json:"authType"`
	Config
}
type Input struct {
	Spec
	Credentials *Secret `json:"credentials,omitempty"`
}
type Status struct {
	State      string `json:"state"`
	VerifiedAt int64  `json:"verifiedAt,omitempty"`
	CreatedBy  string `json:"createdBy"`
	UpdatedAt  int64  `json:"updatedAt"`
}
type Provider struct {
	ID, Namespace, Name string
	CreatedAt           int64
	Spec                Spec
	Status              Status
}

var ErrInUse = errors.New("provider is referenced by nodes; remove dependencies before deleting or changing placement")
var ErrVerification = errors.New("cloud identity verification failed; check account, credentials and server driver")
var label = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
var identifier = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._:/@-]{0,127}$")
var optionKeys = map[string][]string{
	"aws":    {"cluster", "subnet", "securityGroup", "executionRole", "cpu", "memory"},
	"aliyun": {"vSwitch", "securityGroup", "cpu", "memory"},
	"gcp":    {"serviceAccount"},
}

func validate(name string, sp Spec, c *Secret) error {
	keys, ok := optionKeys[sp.Type]
	autoAccount := sp.Account == "" && sp.Type != "gcp" && sp.AuthType != "ambient"
	if !ok || !label.MatchString(name) || (!autoAccount && !identifier.MatchString(sp.Account)) || len(sp.Regions) > 64 {
		return errors.New("invalid provider name, type, account or regions")
	}
	for i, r := range sp.Regions {
		if !label.MatchString(r) || slices.Contains(sp.Regions[:i], r) {
			return errors.New("invalid or duplicate region")
		}
	}
	for k, v := range sp.Options {
		if !slices.Contains(keys, k) || !identifier.MatchString(v) {
			return errors.New("invalid provider option")
		}
	}
	if sp.Manage {
		for _, key := range keys {
			if key != "cpu" && key != "memory" && sp.Options[key] == "" {
				return errors.New("managed containers require option " + key)
			}
		}
	}
	if sp.AuthType == "ambient" {
		if c != nil {
			return errors.New("ambient authorization accepts no credentials")
		}
		return nil
	}
	if c == nil {
		return errors.New("credentials required")
	}
	switch sp.AuthType {
	case "access_key", "assume_role", "token":
		if sp.Type == "gcp" || c.AccessKey == "" || c.SecretKey == "" || c.ServiceAccount != "" || (sp.AuthType == "assume_role") != (c.RoleARN != "") || (sp.AuthType == "token") != (c.Token != "") {
			return errors.New("invalid access key, token or role configuration")
		}
		if c.RoleARN != "" && !identifier.MatchString(c.RoleARN) {
			return errors.New("invalid role ARN")
		}
	case "service_account":
		if sp.Type != "gcp" || c.AccessKey != "" || c.SecretKey != "" || c.RoleARN != "" || c.Token != "" || !json.Valid([]byte(c.ServiceAccount)) {
			return errors.New("expected a Google service account JSON key")
		}
	default:
		return errors.New("unsupported authorization method")
	}
	return nil
}

func encryption() (cipher.AEAD, error) {
	raw, err := base64.StdEncoding.DecodeString(os.Getenv("AGENTUSE_PROVIDER_KEY"))
	if err != nil || len(raw) != 32 {
		return nil, errors.New("configure AGENTUSE_PROVIDER_KEY with a base64-encoded 32-byte key")
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
func aad(p models.Provider) []byte {
	return []byte(strings.Join([]string{"provider/v1", p.Namespace, p.ID, p.Type, p.Account, p.AuthType}, "\x00"))
}
func public(p models.Provider) (Provider, error) {
	v := Provider{ID: p.ID, Namespace: p.Namespace, Name: p.Name, CreatedAt: p.CreatedAt, Spec: Spec{Type: p.Type, Account: p.Account, AuthType: p.AuthType}}
	if json.Unmarshal([]byte(p.Spec), &v.Spec.Config) != nil || json.Unmarshal([]byte(p.Status), &v.Status) != nil {
		return Provider{}, errors.New("invalid stored provider")
	}
	v.Status.CreatedBy, v.Status.UpdatedAt = p.CreatedBy, p.UpdatedAt
	return v, nil
}
func lookup(db *gorm.DB, ns, name string) (models.Provider, error) {
	var p models.Provider
	err := db.Where("namespace=? AND name=?", ns, name).Take(&p).Error
	return p, database.RecordError(err)
}
func (s *Service) List(ctx context.Context) ([]Provider, error) {
	var rows []models.Provider
	if err := s.DB.Connection().WithContext(ctx).Omit("credentials", "inventory").Where("namespace=?", workspace.ID(ctx)).Order("name").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Provider, 0, len(rows))
	for _, p := range rows {
		v, err := public(p)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}
func (s *Service) Get(ctx context.Context, name string) (Provider, error) {
	p, err := lookup(s.DB.Connection().WithContext(ctx).Omit("credentials", "inventory"), workspace.ID(ctx), name)
	if err != nil {
		return Provider{}, err
	}
	return public(p)
}
func (s *Service) record(ctx context.Context, tx *gorm.DB, u sdk.User, p models.Provider, action string, failed bool) error {
	payload, _ := json.Marshal(map[string]string{"name": p.Name, "type": p.Type, "account": p.Account})
	op, err := s.Operations.Begin(ctx, tx, u, operation.Input{ResourceType: "provider", ResourceID: p.ID, Action: action, IdempotencyKey: identity.NewToken("provider-"), Request: payload})
	if err != nil {
		return err
	}
	if err = s.Operations.Start(ctx, tx, op.ID); err != nil {
		return err
	}
	msg := ""
	if failed {
		msg = ErrVerification.Error()
	}
	return s.Operations.Finish(ctx, tx, op.ID, nil, msg)
}
func referenced(tx *gorm.DB, p models.Provider) (bool, error) {
	var count int64
	err := tx.Model(&models.Node{}).Where("namespace=? AND provider_id=?", p.Namespace, p.ID).Count(&count).Error
	return count > 0, err
}

// Save verifies new credentials before replacing working ones. Network calls
// never hold the database writer lock.
func (s *Service) Save(ctx context.Context, u sdk.User, name string, input Input, create bool, version int64) (Provider, error) {
	if !u.IsAdmin() {
		return Provider{}, permission.ErrForbidden
	}
	ns, now := workspace.ID(ctx), s.Now().Unix()
	p := models.Provider{ID: identity.NewID("pvd-"), Namespace: ns, Name: name, CreatedBy: u.ID, CreatedAt: now}
	action := "create"
	resetInventory := input.Credentials != nil
	if !create {
		old, err := lookup(s.DB.Connection().WithContext(ctx).Omit("inventory"), ns, name)
		if err != nil {
			return Provider{}, err
		}
		if version != old.UpdatedAt {
			return Provider{}, database.ErrResourceConflict
		}
		if input.Account == "" {
			input.Account = old.Account
		}
		if input.Type != old.Type || input.Account != old.Account {
			return Provider{}, errors.New("provider type and account are immutable")
		}
		if input.Credentials == nil && input.AuthType != old.AuthType && input.AuthType != "ambient" {
			return Provider{}, errors.New("credentials required for new authorization method")
		}
		p, action = old, "update"
	}
	p.Type, p.Account, p.AuthType = input.Type, input.Account, input.AuthType
	if input.AuthType == "ambient" {
		p.Credentials = nil
	}
	if input.Credentials == nil && len(p.Credentials) > 0 {
		c, err := openSecret(p)
		if err != nil {
			return Provider{}, err
		}
		input.Credentials = c
	}
	if err := validate(name, input.Spec, input.Credentials); err != nil {
		return Provider{}, err
	}
	config, _ := json.Marshal(input.Config)
	p.Spec = models.JSON(config)
	if input.Credentials != nil {
		a, err := encryption()
		if err != nil {
			return Provider{}, err
		}
		// Discover the account before sealing. The immutable account is part of the AAD.
		if p.Account == "" {
			var result struct {
				Account string `json:"account"`
			}
			if err := runDriver(ctx, p, initialRegion(input.Spec), map[string]string{"action": "verify"}, "", &result, input.Credentials); err != nil {
				return Provider{}, err
			}
			if !identifier.MatchString(result.Account) {
				return Provider{}, ErrVerification
			}
			p.Account = result.Account
		}
		raw, _ := json.Marshal(input.Credentials)
		p.Credentials = a.Seal(nil, nil, raw, aad(p))
	}
	if input.Account != "" {
		if err := verify(ctx, p, initialRegion(input.Spec)); err != nil {
			return Provider{}, err
		}
	}
	p.UpdatedAt = max(s.Now().UnixMilli(), version+1)
	st, _ := json.Marshal(Status{State: "Ready", VerifiedAt: s.Now().Unix()})
	p.Status = models.JSON(st)
	err := s.DB.Tx(ctx, func(tx *gorm.DB) error {
		if create {
			if _, err := lookup(tx.Omit("inventory", "credentials"), ns, name); err == nil {
				return database.ErrResourceConflict
			} else if !errors.Is(err, database.ErrNotFound) {
				return err
			}
			if err := tx.Create(&p).Error; err != nil {
				return err
			}
		} else {
			old, err := lookup(tx.Omit("inventory", "credentials"), ns, name)
			if err != nil {
				return err
			}
			if old.ID != p.ID || old.UpdatedAt != version {
				return database.ErrResourceConflict
			}
			// JSONB can reorder keys or change whitespace between writes.
			prior, err := public(old)
			if err != nil {
				return err
			}
			updates := map[string]any{"credentials": p.Credentials, "auth_type": p.AuthType, "spec": p.Spec, "status": p.Status, "updated_at": p.UpdatedAt}
			if resetInventory || old.AuthType != p.AuthType || !slices.Equal(prior.Spec.Regions, input.Regions) || prior.Spec.Options["cluster"] != input.Options["cluster"] {
				updates["inventory"] = nil
			}
			if prior.Spec.Manage != input.Manage || !slices.Equal(prior.Spec.Regions, input.Regions) || !maps.Equal(prior.Spec.Options, input.Options) {
				inUse, err := referenced(tx, p)
				if err != nil {
					return err
				}
				if inUse {
					return ErrInUse
				}
			}
			result := tx.Model(&p).Where("updated_at=?", version).Updates(updates)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return database.ErrResourceConflict
			}
		}
		return s.record(ctx, tx, u, p, action, false)
	})
	if err != nil {
		return Provider{}, err
	}
	return public(p)
}
func (s *Service) Verify(ctx context.Context, u sdk.User, name string) (Provider, error) {
	if !u.IsAdmin() {
		return Provider{}, permission.ErrForbidden
	}
	p, err := lookup(s.DB.Connection().WithContext(ctx).Omit("inventory"), workspace.ID(ctx), name)
	if err != nil {
		return Provider{}, err
	}
	v, err := public(p)
	if err != nil {
		return Provider{}, err
	}
	check := verify(ctx, p, initialRegion(v.Spec))
	state := "Ready"
	if check != nil {
		state = "Failed"
	}
	st, _ := json.Marshal(Status{State: state, VerifiedAt: s.Now().Unix()})
	err = s.DB.Tx(ctx, func(tx *gorm.DB) error {
		old := p.UpdatedAt
		p.Status = models.JSON(st)
		p.UpdatedAt = max(s.Now().UnixMilli(), old+1)
		r := tx.Model(&p).Where("updated_at=?", old).Updates(map[string]any{"status": p.Status, "updated_at": p.UpdatedAt})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return database.ErrResourceConflict
		}
		return s.record(ctx, tx, u, p, "verify", check != nil)
	})
	if err != nil {
		return Provider{}, err
	}
	if check != nil {
		return Provider{}, check
	}
	return public(p)
}
func (s *Service) Delete(ctx context.Context, u sdk.User, name, id string) error {
	if !u.IsAdmin() {
		return permission.ErrForbidden
	}
	return s.DB.Tx(ctx, func(tx *gorm.DB) error {
		p, err := lookup(tx.Omit("inventory", "credentials"), workspace.ID(ctx), name)
		if err != nil {
			return err
		}
		if id != "" && id != p.ID {
			return database.ErrResourceConflict
		}
		used, err := referenced(tx, p)
		if err != nil {
			return err
		}
		if used {
			return ErrInUse
		}
		if err := tx.Delete(&p).Error; err != nil {
			return err
		}
		return s.record(ctx, tx, u, p, "delete", false)
	})
}
