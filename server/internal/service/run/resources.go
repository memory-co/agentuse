package run

import (
	"context"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
)

func (s *Service) AssetForCredential(ctx context.Context, token, id string, version int64) (agentuse.AssetVersion, error) {
	p, err := s.AccessForRequest(ctx, token)
	if err != nil {
		return agentuse.AssetVersion{}, ErrAccess
	}
	return s.Assets.AssignedVersion(ctx, p.Claims.AgentVersionID, id, version)
}

func (s *Service) AgentVersionForCredential(ctx context.Context, token, id, version string) (agentuse.AgentVersion, error) {
	p, err := s.AccessForRequest(ctx, token)
	if err != nil {
		return agentuse.AgentVersion{}, ErrAccess
	}
	if p.Claims.AgentID != id || p.Claims.AgentVersionID != version {
		return agentuse.AgentVersion{}, database.ErrNotFound
	}
	return s.AgentService.ReadVersion(ctx, s.DB, version)
}
