package database

import (
	"context"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// AgentSnapshot projects the current version for both management and routing.
type AgentSnapshot struct {
	models.Agent
	Version                                 int
	Name, Avatar, Description, Instructions string
	Manager                                 sdk.AgentRuntime   `gorm:"serializer:json"`
	Executors                               []sdk.AgentRuntime `gorm:"serializer:json"`
}

func (row AgentSnapshot) View() sdk.Agent {
	return sdk.Agent{
		Category: row.Category, WorkspaceID: row.Namespace, ID: row.ID, UserID: row.UserID,
		CurrentVersionID: row.CurrentVersionID, Version: row.Version, Name: row.Name, Avatar: row.Avatar, Description: row.Description,
		Manager: &row.Manager, Executors: row.Executors, Instructions: row.Instructions, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func CurrentAgents(ctx context.Context, db *gorm.DB) *gorm.DB {
	return db.WithContext(ctx).Table("v2_agents a").
		Joins("JOIN v2_agent_versions v ON v.id=a.current_version_id AND v.namespace=a.namespace").
		Where("a.namespace=? AND a.deleted_at IS NULL", workspace.ID(ctx)).
		Select("a.*,v.version,v.name,v.avatar,v.description,v.instructions,v.manager,v.executors")
}

func CurrentAgent(ctx context.Context, db *gorm.DB, id string) (sdk.Agent, error) {
	var row AgentSnapshot
	if err := CurrentAgents(ctx, db).Where("a.id=?", id).Take(&row).Error; err != nil {
		return sdk.Agent{}, RecordError(err)
	}
	return row.View(), nil
}
