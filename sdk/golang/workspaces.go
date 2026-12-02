package agentuse

import (
	"context"
	"net/http"
)

type Workspace struct {
	ID        string `json:"workspace_id"`
	Name      string `json:"name"`
	Role      string `json:"role" enum:"admin,user"`
	CreatedAt int64  `json:"created_at"`
}

type CreateWorkspaceRequest struct {
	Name string `json:"name"`
}

type WorkspaceMemberRequest struct {
	Role string `json:"role" enum:"admin,user"`
}

func (c *Client) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	var out []Workspace
	err := c.do(ctx, "", http.MethodGet, "/api/workspaces", nil, &out)
	return out, err
}

func (c *Client) CreateWorkspace(ctx context.Context, request CreateWorkspaceRequest) (*Workspace, error) {
	var out Workspace
	return &out, c.do(ctx, "", http.MethodPost, "/api/workspaces", request, &out)
}
