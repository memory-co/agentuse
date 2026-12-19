package endpoint

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/memory-co/agentuse/internal/clientprofile"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
)

// Register imports a device private key and proves possession inside the trusted channel.
func (s Service) Register(ctx context.Context, server, pin, token string, expectedWorkspace ...string) (Profile, error) {
	return s.RegisterProfile(ctx, "", server, pin, token, expectedWorkspace...)
}

func (s Service) RegisterProfile(ctx context.Context, name, server, pin, token string, expectedWorkspace ...string) (Profile, error) {
	if name != "" && !clientprofile.ValidName(name) {
		return Profile{}, fmt.Errorf("invalid profile name %q", name)
	}
	var expected string
	if len(expectedWorkspace) > 0 {
		expected = expectedWorkspace[0]
	}
	items, err := s.Registrations()
	if err != nil {
		return Profile{}, err
	}
	if server != "" {
		server, _, err = clientprofile.NormalizeEndpoint(server)
		if err != nil {
			return Profile{}, err
		}
	}
	for _, ep := range items {
		if name == "" || ep.Name != name {
			continue
		}
		if server != "" && ep.ServerURL != server || expected != "" && ep.WorkspaceID != expected {
			return Profile{}, fmt.Errorf("profile %q targets a different server or namespace", name)
		}
		server, expected = ep.ServerURL, ep.WorkspaceID
		trusted, err := ep.Pin()
		if err != nil {
			return Profile{}, err
		}
		if pin == "" {
			pin = trusted
		} else if trusted != "" && !strings.EqualFold(pin, trusted) {
			return Profile{}, fmt.Errorf("server fingerprint conflicts with profile %q", name)
		}
	}
	if server == "" {
		return Profile{}, fmt.Errorf("profile %q missing, provide --server to create it", name)
	}
	credentials, err := securews.ImportDeviceKey(token)
	if err != nil {
		return Profile{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	channel, policy, err := securews.ConnectForEnrollment(ctx, server, pin, credentials)
	if err != nil {
		return Profile{}, err
	}
	defer channel.Close()
	host, _ := os.Hostname()
	proof, err := credentials.EnrollmentProof(policy, host)
	if err != nil {
		return Profile{}, err
	}
	if err = channel.Write(ctx, proof); err != nil {
		return Profile{}, err
	}
	var reply securews.AuthResult
	if err = channel.Read(ctx, &reply); err != nil {
		return Profile{}, err
	}
	if reply.Type != "enrolled" || reply.Error != "" || reply.DeviceID == "" {
		return Profile{}, securews.ErrCredential
	}
	peer, err := credentials.SetCertificate(reply.Certificate, time.Now())
	if err != nil {
		return Profile{}, err
	}
	if peer.DeviceID != reply.DeviceID {
		return Profile{}, fmt.Errorf("registered device identity mismatch")
	}

	id := workspace.OrDefault(reply.WorkspaceID)
	if expected != "" && expected != id {
		return Profile{}, fmt.Errorf("registered workspace identity mismatch")
	}
	return s.save(Profile{Name: name, ServerURL: server, WorkspaceID: id, DeviceID: reply.DeviceID, Mode: "server", Auth: clientprofile.Encode(credentials)})
}

// Resolve by stable identity under the same lock as registration and rename.
// A stale worker must never replace a newly registered key or revive a removed profile.
func (s Service) Renew(id string, previous, renewed *securews.Credentials) error {
	return s.update(func(items []Profile) error {
		for _, p := range items {
			if p.ID() != id {
				continue
			}
			next := clientprofile.Encode(renewed)
			if p.Auth != clientprofile.Encode(previous) || next.CA != p.Auth.CA || next.PrivateKey != p.Auth.PrivateKey {
				return securews.ErrCredential
			}
			p.Auth = next
			if _, err := p.Credentials(); err != nil {
				return err
			}
			return p.Write(s.path(p.Name))
		}
		return os.ErrNotExist
	})
}
