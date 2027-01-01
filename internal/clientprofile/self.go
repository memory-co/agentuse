package clientprofile

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
)

// SelfProfile prepares the same private material as a regular enrollment.
// The Server binds the fingerprint and writes the profile before Client starts.
func SelfProfile(dir, address, pin string) (Profile, string, error) {
	p := Profile{Name: Self, Mode: "server", ServerURL: address, WorkspaceID: workspace.DefaultID}
	old, err := Read(filepath.Join(dir, Self+".yaml"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return p, "", err
	}
	if err == nil && old.Auth.Fingerprint == pin {
		c, err := old.Credentials()
		if err != nil {
			return p, "", err
		}
		hash, err := c.PublicKeyHash()
		p.Auth = old.Auth
		return p, hash, err
	}
	body, hash, err := securews.GenerateDeviceKey()
	if err != nil {
		return p, "", err
	}
	c, err := securews.ImportDeviceKey(body)
	if err != nil {
		return p, "", err
	}
	c.ServerFingerprint = pin
	p.Auth = Encode(c)
	return p, hash, nil
}
