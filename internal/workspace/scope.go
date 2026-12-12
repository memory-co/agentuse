// Package workspace carries the verified business scope through a request.
package workspace

import (
	"context"
	"net/url"
	"strings"
)

const DefaultID = "default"

type scopeKey struct{}

func WithID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, scopeKey{}, id)
}

func ID(ctx context.Context) string {
	id, _ := ctx.Value(scopeKey{}).(string)
	return OrDefault(id)
}

func OrDefault(id string) string {
	if id == "" {
		return DefaultID
	}
	return id
}

// PublicPath preserves existing links for the default workspace.
func PublicPath(id, path string) string {
	if OrDefault(id) == DefaultID {
		return path
	}
	return APIPath(id, path)
}

func APIPath(id, path string) string {
	if id == "" {
		return path
	}
	rest, ok := strings.CutPrefix(path, "/api/")
	if !ok {
		return path
	}
	resource, _, _ := strings.Cut(strings.SplitN(rest, "?", 2)[0], "/")
	switch resource {
	case "agents", "assets", "pages", "attachments", "browser", "conversations", "devices", "deviceports", "explore", "files", "harnesses", "issues", "models", "runs", "users", "views":
		return "/api/workspaces/" + url.PathEscape(id) + "/" + rest
	}
	return path
}

func Bound(ctx context.Context) bool {
	id, _ := ctx.Value(scopeKey{}).(string)
	return id != ""
}

// ResourcePath scopes business requests to the same namespace as kubectl.
// Account administration stays at instance scope unless explicitly scoped.
func ResourcePath(id, path string) string {
	if path == "/api/workspaces" || strings.HasPrefix(path, "/api/workspaces?") {
		return "/api/v1/namespaces" + strings.TrimPrefix(path, "/api/workspaces")
	}
	if scoped, ok := strings.CutPrefix(path, "/api/workspaces/"); ok {
		namespace, resource, found := strings.Cut(scoped, "/")
		if !found || strings.HasPrefix(resource, "members/") || resource == "item-definition" {
			return "/api/v1/namespaces/" + scoped
		}
		if resource == "issues" || strings.HasPrefix(resource, "issues/") || strings.HasPrefix(resource, "issues?") {
			resource = "items" + strings.TrimPrefix(resource, "issues")
		}
		return "/apis/agentuse.net/v1/namespaces/" + namespace + "/" + resource
	}
	if id == "" && strings.HasPrefix(path, "/api/users") {
		return path
	}
	rest, ok := strings.CutPrefix(path, "/api/")
	if !ok {
		return path
	}
	resource, _, _ := strings.Cut(strings.SplitN(rest, "?", 2)[0], "/")
	switch resource {
	case "agents", "assets", "pages", "browser", "conversations", "devices", "deviceports", "explore", "harnesses", "models", "users", "views":
	case "issues":
		rest = "items" + strings.TrimPrefix(rest, "issues")
	default:
		return path
	}
	return "/apis/agentuse.net/v1/namespaces/" + url.PathEscape(OrDefault(id)) + "/" + rest
}
