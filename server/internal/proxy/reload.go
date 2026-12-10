package proxy

import (
	"context"
	"net/http"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/memory-co/agentuse/internal/proxywire"
)

type targetLifetime struct {
	ctx    context.Context
	cancel context.CancelFunc
}

type tunnelTarget struct {
	revision  uint64
	lifetime  *targetLifetime
	transport *http.Transport
}

// Targets are published under Server.mu. Existing transports keep their
// connection pools on an unrelated configuration change.
func (d *deviceTunnel) setTargets(ctx context.Context, registration proxywire.Registration) []*http.Transport {
	next := make(map[string]*tunnelTarget, len(registration.Names))
	for _, name := range registration.Names {
		revision := registration.Revisions[name]
		previous := d.targets[name]
		if previous != nil && previous.revision == revision {
			next[name] = previous
			continue
		}
		var lifetime *targetLifetime
		if previous != nil {
			lifetime = previous.lifetime
		} else {
			ctx, cancel := context.WithCancel(ctx)
			lifetime = &targetLifetime{ctx, cancel}
		}
		next[name] = &tunnelTarget{revision, lifetime, d.transport(name, revision)}
	}
	var retired []*http.Transport
	for name, previous := range d.targets {
		replacement := next[name]
		if replacement == nil {
			previous.lifetime.cancel()
		}
		if replacement != previous {
			retired = append(retired, previous.transport)
		}
	}
	d.targets = next
	return retired
}

func (d *deviceTunnel) closeTargets() {
	for _, target := range d.targets {
		target.lifetime.cancel()
		target.transport.CloseIdleConnections()
	}
}

func (s *Server) deviceStreams(ctx context.Context, cancel context.CancelFunc, key deviceKey, d *deviceTunnel, reload bool) {
	control, err := d.session.AcceptStream()
	if err != nil {
		return
	}
	defer control.Close()
	defer cancel()
	if !reload {
		return
	}
	// This authenticated stream only carries forward registrations. All
	// forwarded TCP streams are still initiated by Server.
	go rejectExtraDeviceStream(d.session, cancel)
	for {
		var update proxywire.Registration
		if err := proxywire.ReadControl(control, &update); err != nil {
			return
		}
		ok := update.Reload && validRegistration(update)
		if ok {
			s.mu.Lock()
			if s.tunnels[key] != d || ctx.Err() != nil {
				s.mu.Unlock()
				return
			}
			retired := d.setTargets(ctx, update)
			s.mu.Unlock()
			for _, transport := range retired {
				transport.CloseIdleConnections()
			}
		}
		if err := control.SetWriteDeadline(time.Now().Add(proxywire.DialTimeout)); err != nil {
			return
		}
		if err := proxywire.WriteControl(control, proxywire.Registered{OK: ok, Reload: true}); err != nil {
			return
		}
	}
}

func rejectExtraDeviceStream(session *yamux.Session, cancel context.CancelFunc) {
	if stream, err := session.AcceptStream(); err == nil {
		stream.Close()
		cancel()
	}
}
