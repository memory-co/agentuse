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
	d := &deviceTunnel{owner: device.owner, session: tunnel, slots: make(chan struct{}, s.maxStreams), targets: make(map[string]*http.Transport, len(registration.Names))}
	for _, name := range registration.Names {
		d.targets[name] = d.transport(name)
	}
	defer func() {
		for _, t := range d.targets {
			t.CloseIdleConnections()
		}
	}()

	key := device.key
	s.mu.Lock()
	// Serialize publication with Reset/Delete's DropDevice callback. A proof
	// accepted before credential revocation must not publish after it.
	validate, validateCancel := context.WithTimeout(ctx, proxywire.DialTimeout)
	_, err = s.service.DeviceService.AuthenticateCertificate(validate, cert)
	validateCancel()
	if err != nil {
		s.mu.Unlock()
		return
	}
	old := s.tunnels[key]
	s.tunnels[key] = d
	s.mu.Unlock()
	if old != nil {
		old.session.Close()
	}
	go func() {
		// Only Server opens streams. An authenticated device may not originate
		// arbitrary server-side TCP connections.
		if stream, err := tunnel.AcceptStream(); err == nil {
			stream.Close()
			cancel()
		}
	}()
	<-s.authSlots
	authSlot = false
	defer func() {
		s.mu.Lock()
		if s.tunnels[key] == d {
			delete(s.tunnels, key)
		}
		s.mu.Unlock()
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
	err = c.Write(ctx, proxywire.Registered{OK: true})
	return cert, deviceIdentity{deviceKey{device.WorkspaceID, device.ID}, device.UserID}, reg, err
}

func validRegistration(reg proxywire.Registration) bool {
	if len(reg.Names) == 0 || len(reg.Names) > proxywire.MaxForwards {
		return false
	}
	seen := make(map[string]bool, len(reg.Names))
	for _, name := range reg.Names {
		if seen[name] || !proxywire.ValidName(name) {
			return false
		}
		seen[name] = true
	}
	return true
}

func (d *deviceTunnel) transport(name string) *http.Transport {
	return &http.Transport{
		DialContext:  func(ctx context.Context, _, _ string) (net.Conn, error) { return d.dial(ctx, name) },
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

func (d *deviceTunnel) dial(ctx context.Context, name string) (net.Conn, error) {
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
	if err = confirmDial(ctx, conn, name); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

func confirmDial(ctx context.Context, c net.Conn, name string) error {
	ctx, cancel := context.WithTimeout(ctx, proxywire.DialTimeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if err := c.SetDeadline(deadline); err != nil {
		return err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = c.SetDeadline(time.Now()); close(done) })
	err := proxywire.WriteName(c, name)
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
