package endpoint

import (
	"context"
	"errors"
	"time"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
)

var ErrUnauthorized = errors.New("device certificate is unavailable or expired; register this endpoint again")

// CheckKey validates the certificate without publishing a heartbeat or replacing
// a running device connection.
func CheckKey(ctx context.Context, cfg Profile) (protocol.MeResponse, error) {
	credentials, err := cfg.Credentials()
	if err != nil {
		return protocol.MeResponse{}, ErrUnauthorized
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	channel, result, err := securews.Authenticate(ctx, cfg.ServerURL, credentials)
	if err != nil {
		return protocol.MeResponse{}, err
	}
	defer channel.Close()
	if (cfg.DeviceID != "" && cfg.DeviceID != result.DeviceID) || workspace.OrDefault(result.WorkspaceID) != workspace.OrDefault(cfg.WorkspaceID) {
		return protocol.MeResponse{}, ErrUnauthorized
	}
	return protocol.MeResponse{DeviceID: result.DeviceID, UserID: result.UserID, Name: result.Name}, nil
}
