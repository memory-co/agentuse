// Package service assembles the Server's business services.
package service

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/notification"
	"github.com/memory-co/agentuse/server/internal/security"
	"github.com/memory-co/agentuse/server/internal/service/agent"
	"github.com/memory-co/agentuse/server/internal/service/asset"
	"github.com/memory-co/agentuse/server/internal/service/catalog"
	"github.com/memory-co/agentuse/server/internal/service/channel"
	"github.com/memory-co/agentuse/server/internal/service/client"
	"github.com/memory-co/agentuse/server/internal/service/conversation"
	"github.com/memory-co/agentuse/server/internal/service/decision"
	"github.com/memory-co/agentuse/server/internal/service/export"
	"github.com/memory-co/agentuse/server/internal/service/file"
	"github.com/memory-co/agentuse/server/internal/service/harness"
	"github.com/memory-co/agentuse/server/internal/service/inbox"
	"github.com/memory-co/agentuse/server/internal/service/ingress"
	"github.com/memory-co/agentuse/server/internal/service/item"
	"github.com/memory-co/agentuse/server/internal/service/metric"
	"github.com/memory-co/agentuse/server/internal/service/node"
	"github.com/memory-co/agentuse/server/internal/service/operation"
	"github.com/memory-co/agentuse/server/internal/service/page"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"github.com/memory-co/agentuse/server/internal/service/provider"
	"github.com/memory-co/agentuse/server/internal/service/router"
	"github.com/memory-co/agentuse/server/internal/service/run"
	"github.com/memory-co/agentuse/server/internal/service/upgrade"
	"github.com/memory-co/agentuse/server/internal/service/user"
	"github.com/memory-co/agentuse/server/internal/service/view"
	"github.com/memory-co/agentuse/server/internal/service/workspace"
)

type Service struct {
	ChannelService      *channel.Service
	RouterService       *router.Service
	ProviderService     *provider.Service
	NodeService         *node.Service
	IngressService      *ingress.Service
	OperationService    *operation.Service
	ExportService       *export.Service
	PermissionService   *permission.Service
	DecisionService     *decision.Service
	InboxService        *inbox.Service
	PageService         *page.Service
	MetricService       *metric.Service
	Security            *SecurityState
	Database            *database.DB
	DB                  *gorm.DB
	Now                 func() time.Time
	Log                 *log.Logger
	BrowserChanges      *notification.Broker
	notifier            notification.Client
	UserService         *user.Service
	WorkspaceService    *workspace.Service
	ClientService       *client.Service
	HarnessService      *harness.Service
	AgentService        *agent.Service
	AssetService        *asset.Service
	ConversationService *conversation.Service
	RunService          *run.Service
	ItemService         *item.Service
	UpgradeService      *upgrade.Service
	Files               *file.Service

	Catalog     *catalog.Service
	ViewService *view.Service
}

func New(db *database.DB) *Service {
	material, err := security.NewMaterial(time.Now())
	if err != nil {
		panic(err)
	}
	s, err := NewWithSecurity(db, SecurityConfig{}, material, metric.Config{})
	if err != nil {
		panic(err)
	}
	return s
}

func NewWithSecurity(db *database.DB, config SecurityConfig, material security.Material, metrics metric.Config) (*Service, error) {
	s := &Service{Database: db, DB: db.Connection(), Now: time.Now, Log: log.Default(), BrowserChanges: &notification.Broker{}}
	now := func() time.Time { return s.Now() }
	s.PermissionService = &permission.Service{DB: s.DB, Now: now, Changes: s.BrowserChanges}
	s.HarnessService = &harness.Service{DB: s.DB, Now: now, Changes: s.BrowserChanges}
	s.Catalog = &catalog.Service{DB: s.DB, Now: now}
	s.ViewService = &view.Service{DB: s.DB}
	s.RouterService = &router.Service{DB: s.DB, Now: now}
	s.WorkspaceService = &workspace.Service{Permissions: s.PermissionService, DB: s.DB, Now: now}
	s.UserService = &user.Service{DB: s.DB, Now: now, Changes: s.BrowserChanges}
	s.ClientService = &client.Service{Permissions: s.PermissionService, DB: s.DB, Now: now}
	s.AgentService = &agent.Service{Permissions: s.PermissionService, DB: s.DB, Now: now}
	s.InboxService = &inbox.Service{DB: s.DB, Now: now}
	s.ConversationService = &conversation.Service{InboxService: s.InboxService, Permissions: s.PermissionService, DB: s.DB, Database: db, Now: now, Log: s.Log, Changes: s.BrowserChanges}
	s.ChannelService = channel.New(db, s.ConversationService, now)
	s.DecisionService = &decision.Service{Inbox: s.InboxService, Audience: s.ConversationService.DecisionAudience}
	s.RunService = &run.Service{Decisions: s.DecisionService, ArchiveWake: make(chan struct{}, 1), DB: s.DB, Database: db, Now: now}
	s.OperationService = &operation.Service{Runs: s.RunService, Now: now}
	s.ProviderService = &provider.Service{DB: db, Operations: s.OperationService, Now: now}
	s.NodeService = &node.Service{DB: db, Providers: s.ProviderService, Clients: s.ClientService, Permissions: s.PermissionService, Operations: s.OperationService, Now: now}
	s.ItemService = &item.Service{DB: s.DB, Now: now, Conversations: s.ConversationService, Runs: s.RunService, Changes: s.BrowserChanges, Log: s.Log}
	s.ConversationService.ItemLifecycle = s.ItemService
	s.WorkspaceService.ItemFollowers = s.ItemService
	s.AssetService = &asset.Service{Permissions: s.PermissionService, Engine: asset.NewQueryEngine(), DB: s.DB, Now: now, Conversations: s.ConversationService}
	s.PageService = &page.Service{Permissions: s.PermissionService, DB: s.DB, Assets: s.AssetService, Now: now}
	s.ConversationService.AssetReferences = s.AssetService
	s.ExportService = export.New(s.Database, s.RunService, now)
	s.UpgradeService = upgrade.New(s.DB, upgrade.Config{Now: now, Changes: s.BrowserChanges})
	s.ClientService.ConversationService = s.ConversationService
	s.IngressService = &ingress.Service{DB: s.DB, Permissions: s.PermissionService, Now: now, Operations: s.OperationService, Nodes: s.NodeService, PublishChange: s.ClientService.PublishChange}
	s.ClientService.Ingress = s.IngressService
	s.NodeService.ReportedIngress = s.IngressService
	s.ClientService.Nodes = s.NodeService
	s.AgentService.ClientService, s.AgentService.ConversationService = s.ClientService, s.ConversationService
	s.ConversationService.RunService = s.RunService
	s.ConversationService.UserService = s.UserService
	s.ConversationService.ClientService = s.ClientService
	s.ConversationService.AgentService = s.AgentService
	s.RunService.ConversationService, s.RunService.AgentService = s.ConversationService, s.AgentService
	s.AgentService.Assets, s.RunService.Assets = s.AssetService, s.AssetService
	s.SetNotifier(notification.DiscardClient{})
	if err := s.ConfigureSecurity(config, material); err != nil {
		s.UpgradeService.Close()
		return nil, err
	}
	var err error
	s.MetricService, err = metric.New(s.DB, metrics, securews.ServerID(material.Identity.CA))
	if err != nil {
		s.UpgradeService.Close()
		return nil, err
	}
	s.AssetService.Engine.Metrics = s.MetricService
	s.AssetService.Engine.Devices = s.ClientService
	return s, nil
}

func Open(path string) (*Service, error) {
	db, err := database.Open(path)
	if err != nil {
		return nil, err
	}
	return New(db), nil
}

func (s *Service) Close() error {
	s.NodeService.Close()
	s.ExportService.Close()
	s.AssetService.Engine.Close()
	s.MetricService.Close()
	s.UpgradeService.Close()
	return s.Database.Close()
}

func (s *Service) ConfigureUpgrade(config upgrade.Config) error {
	s.UpgradeService.Close()
	config.Now = func() time.Time { return s.Now() }
	config.Changes = s.BrowserChanges
	s.UpgradeService = upgrade.New(s.DB, config)
	return s.UpgradeService.Recover(context.Background())
}

func (s *Service) SetNotifier(n notification.Client) {
	if n != nil {
		s.notifier = n
		s.ClientService.Notifier = n
		s.ConversationService.Notifier = n
		s.RunService.Notifier = n
	}
}

func (s *Service) ConfigureFiles(files *file.Service) error {
	s.Files, s.ConversationService.Files = files, files
	s.AssetService.Files = files
	s.PageService.Files = files
	s.HarnessService.Files = files
	s.RunService.Files = files
	s.ExportService.Files = files
	if files == nil {
		return asset.ErrStorageUnavailable
	}
	s.WorkspaceService.SeedAssets = s.AssetService.Seed
	return s.AssetService.Initialize(context.Background())
}

func (s *Service) Run(ctx context.Context) {
	channelDone := make(chan struct{})
	go func() { defer close(channelDone); s.ChannelService.Run(ctx) }()
	defer func() { <-channelDone }()
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			if err := s.IngressService.ExpirePorts(ctx); err != nil && ctx.Err() == nil {
				s.Log.Printf("expire device ports: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	if s.Files != nil {
		go s.collectFiles(ctx)
		go s.RunService.ArchiveWorker(ctx, s.Log)
	}
	if err := s.ConversationService.ReconcileRoundNotifications(ctx); err != nil {
		s.Log.Printf("round notification reconciliation: %v", err)
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := s.ConversationService.ReconcileRoundNotifications(ctx); err != nil {
				s.Log.Printf("round notification reconciliation: %v", err)
			}
			s.notifier.KickAll()
		}
	}
}

func (s *Service) collectFiles(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := s.Files.CollectGarbage(ctx, s.DB); err != nil && ctx.Err() == nil {
				s.Log.Printf("file service garbage collection: %v", err)
			}
		}
	}
}

type SecurityConfig struct {
	PublicURL      string
	WSEncryption   *bool
	PrepareTimeout time.Duration
	RunTimeout     time.Duration
}

// SecurityState is configuration and cryptographic material, not a business
// service. Device and run owners retain all database authorization decisions.
type SecurityState struct {
	Identity     *securews.Identity
	WSEncryption bool
}

func (s *Service) ConfigureSecurity(config SecurityConfig, material security.Material) error {
	if material.Identity == nil {
		return fmt.Errorf("Server identity is required")
	}
	encrypted := true
	if config.WSEncryption != nil {
		encrypted = *config.WSEncryption
	}
	if !encrypted {
		u, e := url.Parse(config.PublicURL)
		if e != nil || u.Scheme != "https" || u.Host == "" {
			return fmt.Errorf("disabling WS inner encryption requires an HTTPS public_url")
		}
	}
	signer, err := access.New(material.ExecutionKey, securews.ServerID(material.Identity.CA))
	if err != nil {
		return err
	}
	if config.PrepareTimeout == 0 {
		config.PrepareTimeout = 30 * time.Minute
	}
	if config.RunTimeout == 0 {
		config.RunTimeout = 24 * time.Hour
	}
	if config.PrepareTimeout < time.Second || config.RunTimeout < time.Second {
		return fmt.Errorf("security access timeouts must be positive")
	}
	if err := s.UserService.ConfigureBrowserJWT(material.BrowserKey); err != nil {
		return err
	}
	if err := s.ChannelService.ConfigureKey(material.ExecutionKey); err != nil {
		return err
	}
	if err := s.ProviderService.ConfigureKey(material.ExecutionKey); err != nil {
		return err
	}
	s.Security = &SecurityState{Identity: material.Identity, WSEncryption: encrypted}

	s.ConversationService.AccessSigner = signer
	s.RunService.AccessSigner = signer
	s.ConversationService.PrepareTimeout = config.PrepareTimeout
	s.RunService.PrepareTimeout = config.PrepareTimeout
	s.ConversationService.AccessTimeout = config.RunTimeout
	s.RunService.AccessTimeout = config.RunTimeout
	return nil
}
