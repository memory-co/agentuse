// Package proxy manages the data connections and browser previews of registered devices.
package proxy

import (
	"context"
	"crypto/sha256"
	"errors"
	"log"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/memory-co/agentuse/internal/proxywire"
	"github.com/memory-co/agentuse/server/internal/service"
	"golang.org/x/net/publicsuffix"
)

const (
	Private        = "private"
	Workspace      = "workspace"
	checkInterval  = 5 * time.Second
	ticketLifetime = time.Minute
	grantLifetime  = 15 * time.Minute
	maxPreviews    = 4096
	maxGrants      = 8192
)

var (
	ErrNotFound = errors.New("preview or forward not found")
	ErrDenied   = errors.New("preview access denied")
	ErrOffline  = errors.New("the selected forward is offline")
	ErrCapacity = errors.New("preview capacity exceeded")
	hostLabel   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

type Config struct {
	Domain     string
	PublicURL  string
	WindowMiB  int
	MaxStreams int
}

type Server struct {
	service                  *service.Service
	domain, origin, basePath string
	window                   *yamux.Config
	maxStreams               int
	logger                   *log.Logger
	ctx                      context.Context
	authSlots                chan struct{}

	// Registry changes may need a database round trip. Keep that work
	// outside mu so unrelated HTTP requests and streams can proceed.
	registryMu sync.Mutex
	mu         sync.Mutex
	tunnels    map[deviceKey]*deviceTunnel
	previews   map[string]*previewEntry
	byForward  map[forwardKey]string
	tickets    map[[sha256.Size]byte]authorization
	grants     map[[sha256.Size]byte]authorization
}

type deviceKey struct {
	workspace, id string
	managed       bool
}
type forwardKey struct {
	deviceKey
	name string
}
type deviceTunnel struct {
	owner   string
	session *yamux.Session
	targets map[string]*tunnelTarget
	slots   chan struct{}
}

type Preview struct {
	ID         string `json:"id"`
	DeviceID   string `json:"device_id"`
	Name       string `json:"name"`
	Visibility string `json:"visibility" enum:"private,workspace"`
	URL        string `json:"url"`
}

type Forward struct {
	DeviceID string   `json:"device_id"`
	Name     string   `json:"name"`
	Owner    bool     `json:"owner"`
	Managed  bool     `json:"managed,omitempty"`
	Online   bool     `json:"online"`
	Preview  *Preview `json:"preview,omitempty"`
}

type SavePreview struct {
	DeviceID   string `json:"device_id"`
	Name       string `json:"name"`
	Visibility string `json:"visibility" enum:"private,workspace"`
}

type previewEntry struct {
	expiresAt int64
	key       forwardKey
	owner     string
	info      Preview
	ctx       context.Context
	cancel    context.CancelFunc
}

type authorization struct {
	preview, user string
	deadline      time.Time
}

func New(ctx context.Context, cfg Config, st *service.Service, logger *log.Logger) (*Server, error) {
	if st == nil {
		return nil, errors.New("device proxy requires Server services")
	}
	domain := strings.ToLower(strings.TrimSpace(cfg.Domain))
	var origin, basePath string
	if cfg.PublicURL != "" || domain != "" {
		u, err := url.Parse(cfg.PublicURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil ||
			u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return nil, errors.New("invalid proxy public URL")
		}
		basePath = strings.TrimRight(u.EscapedPath(), "/")
		if domain != "" {
			if u.Scheme != "https" || basePath != "" {
				return nil, errors.New("independent device previews require an HTTPS public URL at the site root")
			}
			if err := validateDomain(domain, strings.ToLower(u.Hostname())); err != nil {
				return nil, err
			}
		}
		origin = u.Scheme + "://" + originHost(u.Host, u.Scheme)
	}
	window, err := proxywire.Config(cfg.WindowMiB, cfg.MaxStreams)
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = log.Default()
	}
	return &Server{
		service: st, domain: domain, origin: origin, basePath: basePath, window: window, maxStreams: cfg.MaxStreams,
		logger: logger, ctx: ctx, authSlots: make(chan struct{}, 32),
		tunnels: make(map[deviceKey]*deviceTunnel), previews: make(map[string]*previewEntry), byForward: make(map[forwardKey]string),
		tickets: make(map[[sha256.Size]byte]authorization), grants: make(map[[sha256.Size]byte]authorization),
	}, nil
}

func validateDomain(domain, home string) error {
	validDomain := len(domain) <= 220
	for _, label := range strings.Split(domain, ".") {
		validDomain = validDomain && hostLabel.MatchString(label)
	}
	previewSite, err := publicsuffix.EffectiveTLDPlusOne(domain)
	if err != nil || !validDomain {
		return errors.New("invalid proxy preview domain")
	}
	mainSite, err := publicsuffix.EffectiveTLDPlusOne(home)
	if err != nil || mainSite == previewSite {
		return errors.New("preview domain and public URL require different registrable domains")
	}
	return nil
}

func (s *Server) List(workspace, user string) []Forward {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := []Forward{}
	for key, tunnel := range s.tunnels {
		if key.managed || key.workspace != workspace || tunnel.owner != user {
			continue
		}
		for name := range tunnel.targets {
			if s.byForward[forwardKey{key, name}] == "" {
				rows = append(rows, Forward{DeviceID: key.id, Name: name, Owner: true, Online: true})
			}
		}
	}
	for _, p := range s.previews {
		if p.key.workspace != workspace || !p.allows(user) {
			continue
		}
		tunnel := s.tunnels[p.key.deviceKey]
		info := p.info
		rows = append(rows, Forward{DeviceID: info.DeviceID, Name: info.Name, Owner: p.owner == user, Managed: p.key.managed,
			Online: tunnel != nil && tunnel.owner == p.owner && tunnel.targets[p.key.name] != nil, Preview: &info})
	}
	slices.SortFunc(rows, func(a, b Forward) int {
		if byDevice := strings.Compare(a.DeviceID, b.DeviceID); byDevice != 0 {
			return byDevice
		}
		return strings.Compare(a.Name, b.Name)
	})
	return rows
}

func (s *Server) Save(workspace, user string, req SavePreview) (Preview, error) {
	if !proxywire.ValidName(req.Name) || (req.Visibility != Private && req.Visibility != Workspace) {
		return Preview{}, errors.New("invalid forward name or preview visibility")
	}
	key := forwardKey{deviceKey{workspace: workspace, id: req.DeviceID}, req.Name}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing := s.previews[s.byForward[key]]; existing != nil {
		if existing.owner != user {
			return Preview{}, ErrDenied
		}
		existing.info.Visibility = req.Visibility
		if req.Visibility == Private {
			for _, entries := range []map[[sha256.Size]byte]authorization{s.tickets, s.grants} {
				for token, grant := range entries {
					if grant.preview == existing.info.ID && grant.user != user {
						delete(entries, token)
					}
				}
			}
		}
		return existing.info, nil
	}
	tunnel := s.tunnels[key.deviceKey]
	if tunnel == nil || tunnel.targets[key.name] == nil {
		return Preview{}, ErrOffline
	}
	if tunnel.owner != user {
		return Preview{}, ErrDenied
	}
	if len(s.previews) >= maxPreviews {
		return Preview{}, ErrCapacity
	}
	id := randomToken(16)
	ctx, cancel := context.WithCancel(s.ctx)
	info := Preview{ID: id, DeviceID: req.DeviceID, Name: req.Name, Visibility: req.Visibility, URL: s.portURL(id)}
	s.previews[id] = &previewEntry{key: key, owner: user, info: info, ctx: ctx, cancel: cancel}
	s.byForward[key] = id
	return info, nil
}

func (p *previewEntry) allows(user string) bool {
	return p.ctx.Err() == nil && (p.expiresAt == 0 || time.Now().Unix() < p.expiresAt) && (p.owner == user || p.info.Visibility == Workspace)
}

func (s *Server) Remove(workspace, user, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.previews[id]
	if p == nil || p.key.workspace != workspace {
		return ErrNotFound
	}
	if p.key.managed || p.owner != user {
		return ErrDenied
	}
	s.removeLocked(id, p)
	return nil
}

func (s *Server) removeLocked(id string, p *previewEntry) {
	delete(s.previews, id)
	delete(s.byForward, p.key)
	p.cancel()
	for token, grant := range s.grants {
		if grant.preview == id {
			delete(s.grants, token)
		}
	}
	for token, ticket := range s.tickets {
		if ticket.preview == id {
			delete(s.tickets, token)
		}
	}
}

// DropDevice disconnects the data channel following device reset or deletion.
func (s *Server) DropDevice(workspace, id string, remove bool) {
	var closing []*deviceTunnel
	s.registryMu.Lock()
	s.mu.Lock()
	for _, managed := range []bool{false, true} {
		key := deviceKey{workspace, id, managed}
		if tunnel := s.tunnels[key]; tunnel != nil {
			closing = append(closing, tunnel)
			delete(s.tunnels, key)
		}
		if remove || managed {
			s.clearPreviewsLocked(key)
		}
	}
	s.mu.Unlock()
	s.registryMu.Unlock()
	for _, tunnel := range closing {
		tunnel.session.Close()
	}
}

func (s *Server) clearPreviewsLocked(key deviceKey) {
	for id, p := range s.previews {
		if p.key.deviceKey == key {
			s.removeLocked(id, p)
		}
	}
}
