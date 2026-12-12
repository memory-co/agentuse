package proxy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/proxywire"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
)

func (s *Server) ServeData(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(protocol.ProtocolHeader) != proxywire.Protocol {
		w.Header().Set(protocol.ProtocolHeader, proxywire.Protocol)
		http.Error(w, "device proxy protocol required", http.StatusUpgradeRequired)
		return
	}
	select {
	case s.authSlots <- struct{}{}:
	default:
		http.Error(w, "device proxy authentication busy", http.StatusTooManyRequests)
		return
	}
	authSlot := true
	defer func() {
		if authSlot {
			<-s.authSlots
		}
	}()
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	channel, policy, err := securews.AcceptEndpoint(ctx, ws, s.service.Security.Identity, proxywire.Endpoint(), true)
	if err != nil {
		return
	}
	cert, device, registration, err := s.authenticate(ctx, channel, policy)
	if err != nil {
		return
	}

	ctx, expiryCancel := context.WithDeadline(ctx, cert.NotAfter)
	defer expiryCancel()
	tunnel, err := yamux.Client(channel.Stream(), s.window)
	if err != nil {
		return
	}
	defer tunnel.Close()
	d := &deviceTunnel{owner: device.owner, session: tunnel, slots: make(chan struct{}, s.maxStreams)}
	d.setTargets(ctx, registration)

	key := device.key
	old, err := s.publishTunnel(ctx, cert, key, d)
	if err != nil {
		d.closeTargets()
		return
	}
	if old != nil {
		old.session.Close()
	}
	go s.deviceStreams(ctx, cancel, key, d, registration.Reload)
	<-s.authSlots
	authSlot = false
	defer func() {
		s.mu.Lock()
		if s.tunnels[key] == d {
			delete(s.tunnels, key)
			if key.managed {
				s.clearPreviewsLocked(key)
			}
		}
		s.mu.Unlock()
		d.closeTargets()
	}()
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tunnel.CloseChan():
			return
		case <-ticker.C:
			if _, err := s.service.DeviceService.AuthenticateCertificate(ctx, cert); err != nil {
				s.logger.Printf("device proxy closed for %s: credential validation failed", key.id)
				return
			}
		}
	}
}

// Serialize publication with credential revocation and port changes.
// A proof accepted before a reset must never publish after DropDevice.
func (s *Server) publishTunnel(ctx context.Context, cert securews.Peer, key deviceKey, d *deviceTunnel) (*deviceTunnel, error) {
	s.registryMu.Lock()
	defer s.registryMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, proxywire.DialTimeout)
	defer cancel()
	if _, err := s.service.DeviceService.AuthenticateCertificate(ctx, cert); err != nil {
		return nil, err
	}
	var ports []agentuse.DevicePort
	var access map[string][]agentuse.AccessGrant
	if key.managed {
		var err error
		ports, access, err = s.service.DeviceService.ProxyPorts(workspace.WithID(ctx, key.workspace), key.id)
		if err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if key.managed {
		if err := s.applyPortsLocked(key, d.owner, ports, access); err != nil {
			return nil, err
		}
	}
	old := s.tunnels[key]
	s.tunnels[key] = d
	return old, nil
}

type deviceIdentity struct {
	key   deviceKey
	owner string
}

func (s *Server) authenticate(ctx context.Context, c *securews.Channel, p securews.Policy) (securews.Peer, deviceIdentity, proxywire.Registration, error) {
	ctx, cancel := context.WithTimeout(ctx, proxywire.DialTimeout)
	defer cancel()
	c.Limit = 32 << 10
	var auth securews.Authentication
	var reg proxywire.Registration
	if err := c.Read(ctx, &auth); err != nil {
		return securews.Peer{}, deviceIdentity{}, reg, err
	}
	cert, err := securews.VerifyProof(s.service.Security.Identity.CA, p, auth, s.service.Now())
	if err != nil {
		return securews.Peer{}, deviceIdentity{}, reg, err
	}
	if c.TLSPeer == nil || !c.TLSPeer.Equal(cert.Certificate) {
		return securews.Peer{}, deviceIdentity{}, reg, securews.ErrCredential
	}
	device, err := s.service.DeviceService.AuthenticateCertificate(ctx, cert)
	if err != nil {
		_ = c.Write(ctx, securews.AuthResult{Type: "rejected", Error: "invalid or revoked device certificate"})
		return securews.Peer{}, deviceIdentity{}, reg, err
	}
	err = c.Write(ctx, securews.AuthResult{Type: "authenticated", WorkspaceID: device.WorkspaceID, DeviceID: device.ID, UserID: device.UserID})
	if err != nil {
		return securews.Peer{}, deviceIdentity{}, reg, err
	}
	c.Limit = 8 << 10
	if err = c.Read(ctx, &reg); err != nil {
		return securews.Peer{}, deviceIdentity{}, reg, err
	}
	if !validRegistration(reg) {
		_ = c.Write(ctx, proxywire.Registered{})
		return securews.Peer{}, deviceIdentity{}, reg, errors.New("invalid proxy forward registration")
	}
	err = c.Write(ctx, proxywire.Registered{OK: true, Reload: reg.Reload})
	return cert, deviceIdentity{deviceKey{device.WorkspaceID, device.ID, reg.Managed}, device.UserID}, reg, err
}

func validRegistration(reg proxywire.Registration) bool {
	if len(reg.Names) > proxywire.MaxForwards ||
		(reg.Reload && len(reg.Revisions) != len(reg.Names)) ||
		(!reg.Reload && (len(reg.Names) == 0 || len(reg.Revisions) != 0)) {
		return false
	}
	seen := make(map[string]bool, len(reg.Names))
	for _, name := range reg.Names {
		if seen[name] || !proxywire.ValidName(name) || (reg.Reload && reg.Revisions[name] == 0) {
			return false
		}
		seen[name] = true
	}
	return true
}

func (d *deviceTunnel) transport(name string, revision uint64) *http.Transport {
	return &http.Transport{
		DialContext:  func(ctx context.Context, _, _ string) (net.Conn, error) { return d.dial(ctx, name, revision) },
		MaxIdleConns: 2, MaxIdleConnsPerHost: 2, IdleConnTimeout: 15 * time.Second,
		DisableCompression: true,
	}
}

type limitedConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *limitedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}

func (d *deviceTunnel) dial(ctx context.Context, name string, revision uint64) (net.Conn, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-d.session.CloseChan():
		return nil, ErrOffline
	case d.slots <- struct{}{}:
	default:
		return nil, errors.New("device proxy stream limit reached")
	}
	stream, err := d.session.OpenStream()
	if err != nil {
		<-d.slots
		return nil, err
	}
	conn := &limitedConn{Conn: stream, release: func() { <-d.slots }}
	if err = confirmDial(ctx, conn, name, revision); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

func confirmDial(ctx context.Context, c net.Conn, name string, revision uint64) error {
	ctx, cancel := context.WithTimeout(ctx, proxywire.DialTimeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if err := c.SetDeadline(deadline); err != nil {
		return err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = c.SetDeadline(time.Now()); close(done) })
	err := proxywire.WriteName(c, name)
	if err == nil && revision != 0 {
		err = proxywire.WriteRevision(c, revision)
	}
	if err == nil {
		err = proxywire.ReadDialResult(c)
	}
	if !stop() {
		<-done
	}
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.SetDeadline(time.Time{})
}
