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
	case "agents", "assets", "attachments", "browser", "conversations", "devices", "explore", "files", "harnesses", "issues", "models", "runs", "skills", "users", "views":
		return "/api/workspaces/" + url.PathEscape(id) + "/" + rest
	}
	return path
}

func Bound(ctx context.Context) bool {
	id, _ := ctx.Value(scopeKey{}).(string)
	return id != ""
}
