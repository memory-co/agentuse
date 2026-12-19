package agentuse

import (
	"context"
	"net/http"
	"net/url"
)

type NavigationAlias struct {
	ID   string `json:"id" enum:"explore,agents,devices,models,assets,pages"`
	Name string `json:"name,omitempty" maxLength:"40"`
	Code string `json:"code,omitempty" maxLength:"32"`
	Icon string `json:"icon,omitempty" maxLength:"64"`
}

type Workspace struct {
	Routes     []Route           `json:"routes,omitempty"`
	Navigation []NavigationAlias `json:"navigation,omitempty"`
	ID         string            `json:"workspace_id"`
	Name       string            `json:"name"`
	Role       string            `json:"role" enum:"admin,user"`
	ItemCode   string            `json:"item_code"`
	ItemName   string            `json:"item_name"`
	ItemIcon   string            `json:"item_icon" maxLength:"64"`
	CreatedAt  int64             `json:"created_at"`
}

type CreateWorkspaceRequest struct {
	Name string `json:"name"`
}

type UpdateItemDefinitionRequest struct {
	// Omit to preserve existing overrides. An empty array restores the defaults.
	Navigation *[]NavigationAlias `json:"navigation,omitempty"`
	ItemCode   string             `json:"item_code" maxLength:"32"`
	ItemName   string             `json:"item_name" maxLength:"40"`
	ItemIcon   string             `json:"item_icon,omitempty" maxLength:"64"`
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

func (c *Client) UpdateItemDefinition(ctx context.Context, workspaceID string, request UpdateItemDefinitionRequest) (*Workspace, error) {
	var out Workspace
	return &out, c.do(ctx, "", http.MethodPut, "/api/workspaces/"+url.PathEscape(workspaceID)+"/item-definition", request, &out)
}
