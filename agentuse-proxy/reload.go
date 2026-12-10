package main

import (
	"context"
	"log"
	"maps"
	"net"
	"slices"
	"sync/atomic"
	"time"

	"github.com/memory-co/agentuse/internal/proxywire"
)

type mapping struct {
	address  string
	revision uint64
}

type mappedForwards map[string]mapping

func snapshot(old mappedForwards, desired forwards, revision uint64) mappedForwards {
	next := make(mappedForwards, len(desired))
	for name, address := range desired {
		if previous, ok := old[name]; ok && previous.address == address {
			next[name] = previous
		} else {
			next[name] = mapping{address, revision}
		}
	}
	return next
}

func (m mappedForwards) registration(reload bool) proxywire.Registration {
	reg := proxywire.Registration{Names: make([]string, 0, len(m)), Reload: reload}
	if reload {
		reg.Revisions = make(map[string]uint64, len(m))
	}
	for name, target := range m {
		reg.Names = append(reg.Names, name)
		if reload {
			reg.Revisions[name] = target.revision
		}
	}
	slices.Sort(reg.Names)
	return reg
}

type forwardVersions struct {
	current mappedForwards
	pending mappedForwards
}

type connectedForwards struct {
	versioned bool
	state     atomic.Pointer[forwardVersions]
}

func newConnectedForwards(m mappedForwards, versioned bool) *connectedForwards {
	f := &connectedForwards{versioned: versioned}
	f.state.Store(&forwardVersions{current: m})
	return f
}

func (f *connectedForwards) lookup(stream net.Conn, name string) (string, bool) {
	var revision uint64
	if f.versioned {
		var err error
		revision, err = proxywire.ReadRevision(stream)
		if err != nil {
			return "", false
		}
	}
	state := f.state.Load()
	target, ok := state.current[name]
	if ok && (!f.versioned || target.revision == revision) {
		return target.address, true
	}
	target, ok = state.pending[name]
	return target.address, ok && target.revision == revision
}

func (f *connectedForwards) reload(ctx context.Context, closed <-chan struct{}, source *forwardSource, control net.Conn) error {
	defer control.Close()
	revision := uint64(2)
	// Recheck the desired configuration from startup so a file save during
	// authentication is not lost.
	for {
		current := f.state.Load().current
		next := snapshot(current, *source.current.Load(), revision)
		if !maps.Equal(current, next) {
			f.state.Store(&forwardVersions{current: current, pending: next})
			reply, err := sendReload(control, next.registration(true))
			if err != nil {
				return err
			}
			if reply.OK && reply.Reload {
				f.state.Store(&forwardVersions{current: next})
				log.Printf("reloaded proxy forwards: %d configured", len(next))
			} else {
				f.state.Store(&forwardVersions{current: current})
				log.Print("Server rejected the updated proxy forwards; keeping the previous configuration")
			}
			revision++
		}
		select {
		case <-ctx.Done():
			return nil
		case <-closed:
			return nil
		case <-source.changed:
		}
	}
}

func sendReload(control net.Conn, registration proxywire.Registration) (proxywire.Registered, error) {
	var reply proxywire.Registered
	if err := control.SetDeadline(time.Now().Add(proxywire.DialTimeout)); err != nil {
		return reply, err
	}
	if err := proxywire.WriteControl(control, registration); err != nil {
		return reply, err
	}
	if err := proxywire.ReadControl(control, &reply); err != nil {
		return reply, err
	}
	return reply, control.SetDeadline(time.Time{})
}
