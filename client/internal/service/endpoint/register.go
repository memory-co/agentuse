package endpoint

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
)

// Register imports a device private key and proves possession inside the trusted channel.
func (s Service) Register(ctx context.Context, server, pin, token string, expectedWorkspace ...string) (Profile, error) {
	return s.RegisterProfile(ctx, "", server, pin, token, expectedWorkspace...)
}

func (s Service) RegisterProfile(ctx context.Context, name, server, pin, token string, expectedWorkspace ...string) (Profile, error) {
	if name != "" && !validName(name) {
		return Profile{}, fmt.Errorf("invalid profile name %q", name)
	}
	server, _, err := NormalizeEndpoint(server)
	if err != nil {
		return Profile{}, err
	}
	items, err := s.Registrations()
	if err != nil {
		return Profile{}, err
	}
	for _, ep := range items {
		if name != "" && name == ep.Name && (ep.ServerURL != server || len(expectedWorkspace) > 0 && expectedWorkspace[0] != "" && workspace.OrDefault(ep.WorkspaceID) != expectedWorkspace[0]) {
			return Profile{}, fmt.Errorf("profile %q already exists", name)
		}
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
	if len(expectedWorkspace) != 0 && expectedWorkspace[0] != "" && expectedWorkspace[0] != id {
		return Profile{}, fmt.Errorf("registered workspace identity mismatch")
	}
	ep := Profile{Name: name, ServerURL: server, WorkspaceID: reply.WorkspaceID, Enabled: true, DeviceID: reply.DeviceID, Mode: ModeServer}
	path, err := filepath.Abs(filepath.Join(filepath.Dir(s.Path), "credentials", ep.ID(), "device.json"))
	if err != nil {
		return Profile{}, err
	}
	ep.CredentialsFile = path
	return s.save(ep, func() error { return credentials.Save(path) })
}
