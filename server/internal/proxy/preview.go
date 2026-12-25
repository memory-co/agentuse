package proxy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
)

const (
	exchangePath  = "/_agentuse_preview/session"
	sessionCookie = "__Host-agentuse-preview"
)

func randomToken(bytes int) string {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	// Preview IDs are case-insensitive DNS labels.
	return hex.EncodeToString(buf)
}

func tokenKey(value string) [sha256.Size]byte { return sha256.Sum256([]byte(value)) }

type Launch struct {
	Managed bool
	Action  string
	Ticket  string
}

func (s *Server) Open(workspace, user, id string) (Launch, error) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.previews[id]
	if p == nil || p.key.workspace != workspace {
		return Launch{}, ErrNotFound
	}
	if !p.allows(user) {
		return Launch{}, ErrDenied
	}
	tunnel := s.tunnels[p.key.deviceKey]
	if tunnel == nil || tunnel.owner != p.owner || tunnel.targets[p.key.name] == nil {
		return Launch{}, ErrOffline
	}
	removeExpired(s.tickets, now)
	if len(s.tickets) >= maxGrants {
		return Launch{}, ErrCapacity
	}
	raw := randomToken(32)
	s.tickets[tokenKey(raw)] = authorization{preview: id, user: user, deadline: now.Add(ticketLifetime)}
	return Launch{Managed: p.key.managed, Action: strings.TrimRight(p.info.URL, "/") + exchangePath, Ticket: raw}, nil
}

func removeExpired(tokens map[[sha256.Size]byte]authorization, now time.Time) {
	for key, token := range tokens {
		if !now.Before(token.deadline) {
			delete(tokens, key)
		}
	}
}

var launchPage = template.Must(template.New("launch").Parse(`<!DOCTYPE html>
<html><head><meta charset="utf-8"><title>Open preview</title></head><body>
<form method="post" action="{{.Launch.Action}}"><input type="hidden" name="ticket" value="{{.Launch.Ticket}}">
<button type="submit">Open preview</button></form>
<script nonce="{{.Nonce}}">document.forms[0].submit()</script></body></html>`))

func (s *Server) RenderLaunch(w http.ResponseWriter, launch Launch) {
	nonce := base64.RawStdEncoding.EncodeToString([]byte(randomToken(16)))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "origin")
	formAction := "'self'"
	if s.domain != "" {
		formAction = strings.TrimSuffix(launch.Action, exchangePath)
	}
	w.Header().Set("Content-Security-Policy", fmt.Sprintf("default-src 'none'; frame-ancestors 'none'; script-src 'nonce-%s'; form-action %s", nonce, formAction))
	_ = launchPage.Execute(w, struct {
		Launch Launch
		Nonce  string
	}{launch, nonce})
}

// ServePreview handles the reserved preview path or host before the main-site
// router can serve API resources, login pages, or browser session cookies.
func (s *Server) ServePreview(w http.ResponseWriter, r *http.Request) bool {
	if s.domain == "" {
		return s.servePath(w, r)
	}
	host := strings.TrimSuffix(strings.ToLower((&url.URL{Host: r.Host}).Hostname()), ".")
	id, matched := strings.CutSuffix(host, "."+s.domain)
	if !matched && host != s.domain {
		return false
	}
	if len(id) != 32 || !hostLabel.MatchString(id) {
		http.NotFound(w, r)
		return true
	}
	s.serveEntry(w, r, id)
	return true
}

func (s *Server) serveEntry(w http.ResponseWriter, r *http.Request, id string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.URL.Path == exchangePath {
		s.exchange(w, r, id)
	} else if strings.HasPrefix(r.URL.Path, "/_agentuse_preview/") {
		http.NotFound(w, r)
	} else {
		s.forward(w, r, id)
	}
}

func (s *Server) exchange(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "preview exchange requires POST", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Origin") != s.MainOrigin(r) {
		http.Error(w, "invalid preview launch origin", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid preview ticket", http.StatusBadRequest)
		return
	}
	key := tokenKey(r.PostForm.Get("ticket"))
	now := time.Now()
	s.mu.Lock()
	ticket, ok := s.tickets[key]
	p := s.previews[id]
	if !ok || ticket.preview != id || !now.Before(ticket.deadline) || p == nil || !p.allows(ticket.user) {
		s.mu.Unlock()
		http.Error(w, "preview ticket invalid or expired", http.StatusForbidden)
		return
	}
	// Consume the ticket while holding the lock, including on a later access failure.
	delete(s.tickets, key)
	s.mu.Unlock()
	if !s.member(r.Context(), p, ticket.user) {
		http.Error(w, "preview access denied", http.StatusForbidden)
		return
	}
	raw := randomToken(32)
	s.mu.Lock()
	if s.previews[id] != p || !p.allows(ticket.user) {
		s.mu.Unlock()
		http.Error(w, "preview access denied", http.StatusForbidden)
		return
	}
	removeExpired(s.grants, now)
	if len(s.grants) >= maxGrants {
		s.mu.Unlock()
		http.Error(w, "preview capacity exceeded", http.StatusTooManyRequests)
		return
	}
	deadline := now.Add(grantLifetime)
	session, cancel := context.WithDeadline(p.ctx, deadline)
	s.grants[tokenKey(raw)] = authorization{preview: id, user: ticket.user, deadline: deadline, ctx: session, cancel: cancel}
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: raw, Path: s.previewPath(id),
		MaxAge: int(grantLifetime.Seconds()), HttpOnly: true,
		Secure: strings.HasPrefix(s.MainOrigin(r), "https://"), SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, s.previewPath(id), http.StatusSeeOther)
}

func (s *Server) member(ctx context.Context, p *previewEntry, user string) bool {
	_, err := s.service.WorkspaceService.Role(ctx, p.key.workspace, user)
	return err == nil
}

func (s *Server) allowedOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin != "" {
		if s.domain == "" {
			return origin == s.MainOrigin(r)
		}
		return origin == "https://"+originHost(r.Host, "https")
	}
	return r.Header.Get("Upgrade") == "" && (r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions)
}

func (s *Server) forward(w http.ResponseWriter, r *http.Request, id string) {
	if !s.allowedOrigin(r) || r.Header.Get("Service-Worker") != "" || r.Header.Get("Sec-Fetch-Dest") == "serviceworker" {
		http.Error(w, "invalid request origin or type", http.StatusForbidden)
		return
	}
	cookie, err := r.Cookie(s.cookieName())
	if err != nil {
		http.Error(w, "open this preview from AgentUse", http.StatusUnauthorized)
		return
	}
	key := tokenKey(cookie.Value)
	s.mu.Lock()
	p := s.previews[id]
	grant, ok := s.grants[key]
	allowed := ok && grant.preview == id && time.Now().Before(grant.deadline) && p != nil && p.allows(grant.user)
	var target *tunnelTarget
	var transport *http.Transport
	if allowed {
		if tunnel := s.tunnels[p.key.deviceKey]; tunnel != nil && tunnel.owner == p.owner {
			target = tunnel.targets[p.key.name]
			if target != nil {
				transport = s.previewTransportLocked(p, target)
			}
		}
	}
	s.mu.Unlock()
	if !allowed || !s.member(r.Context(), p, grant.user) {
		http.Error(w, "preview session invalid or expired", http.StatusForbidden)
		return
	}
	if target == nil {
		http.Error(w, "the preview device port is offline", http.StatusBadGateway)
		return
	}
	ctx, cancel := context.WithDeadline(r.Context(), grant.deadline)
	defer cancel()
	stop := context.AfterFunc(grant.ctx, cancel)
	defer stop()
	stopTarget := context.AfterFunc(target.lifetime.ctx, cancel)
	defer stopTarget()
	go s.watchAccess(ctx, cancel, key, p, grant.user)

	reverse := httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(req *httputil.ProxyRequest) {
			req.Out.URL.Scheme = "http"
			req.Out.URL.Host = "preview"
			req.Out.Host = strings.ToLower(req.In.Host)
			// The upstream is selected by the tunnel. Preserve only the app's cookies.
			req.Out.Header.Del("Authorization")
			req.Out.Header.Del(protocol.ProtocolHeader)
			proto, _, _ := strings.Cut(s.MainOrigin(r), ":")
			req.Out.Header.Set("X-Forwarded-Proto", proto)
			req.Out.Header.Del("X-Forwarded-Prefix")
			if s.domain == "" {
				req.Out.Header.Set("X-Forwarded-Prefix", strings.TrimSuffix(s.previewPath(id), "/"))
			}
			for header := range req.Out.Header {
				if strings.HasPrefix(strings.ToLower(header), "x-agentuse-") {
					delete(req.Out.Header, header)
				}
			}
			req.Out.Header.Del("Cookie")
			for _, c := range req.In.Cookies() {
				if s.domain == "" {
					name, ok := strings.CutPrefix(c.Name, appCookiePrefix(id))
					if !ok {
						continue
					}
					c.Name = name
				}
				if c.Name != sessionCookie && c.Name != pathSessionCookie && c.Name != "agentuse_token" {
					req.Out.AddCookie(c)
				}
			}
		},
		ModifyResponse: func(response *http.Response) error {
			// Prevent the upstream from changing preview auth or cookies on sibling hosts.
			cookies := response.Cookies()
			response.Header.Del("Set-Cookie")
			for _, cookie := range cookies {
				if cookie.Name == sessionCookie || cookie.Name == pathSessionCookie || cookie.Name == "agentuse_token" || cookie.Domain != "" {
					continue
				}
				if s.domain == "" {
					cookie.Name = appCookiePrefix(id) + cookie.Name
					if strings.HasPrefix(cookie.Path, "/") {
						cookie.Path = s.previewPath(id) + strings.TrimPrefix(cookie.Path, "/")
					}
				}
				response.Header.Add("Set-Cookie", cookie.String())
			}
			response.Header.Set("Cache-Control", "no-store")
			// ReverseProxy appends upstream headers to the error defaults from serveEntry.
			// Send exactly one policy on a successful proxy response.
			w.Header().Del("Referrer-Policy")
			response.Header.Set("Referrer-Policy", "no-referrer")
			response.Header.Set("Cross-Origin-Resource-Policy", "same-origin")
			response.Header.Add("Content-Security-Policy", "frame-ancestors 'none'")
			response.Header.Del("Service-Worker-Allowed")
			response.Header.Del("X-Accel-Redirect")
			if s.domain == "" {
				s.scopeResponse(response.Header, r, id)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "could not reach the device port", http.StatusBadGateway)
		},
	}
	reverse.ServeHTTP(w, r.WithContext(ctx))
}

func (s *Server) watchAccess(ctx context.Context, cancel context.CancelFunc, key [sha256.Size]byte, p *previewEntry, user string) {
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.mu.Lock()
			_, active := s.grants[key]
			active = active && p.allows(user)
			s.mu.Unlock()
			if !active || !s.member(ctx, p, user) {
				cancel()
				return
			}
		}
	}
}

func (s *Server) previewTransportLocked(p *previewEntry, target *tunnelTarget) *http.Transport {
	if !p.workload {
		return target.transport
	}
	// Keep each workload's pool isolated. Validate the actual listener after
	// the Client has dialed loopback, before writing any HTTP request bytes.
	if p.target != target {
		if p.guarded != nil {
			p.guarded.CloseIdleConnections()
		}
		p.target = target
		p.guarded = target.transport.Clone()
		p.guarded.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := target.transport.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			if err := s.service.IngressService.VerifyListener(workspace.WithID(ctx, p.key.workspace), p.key.id, p.info.ID); err != nil {
				conn.Close()
				return nil, err
			}
			return conn, nil
		}
	}
	return p.guarded
}
