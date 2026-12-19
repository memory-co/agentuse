package access

import "context"

type limitKey struct{}

func WithLimit(ctx context.Context, deadline int64) context.Context {
	return context.WithValue(ctx, limitKey{}, deadline)
}
func Limit(ctx context.Context) int64 {
	v, _ := ctx.Value(limitKey{}).(int64)
	return v
}

type clientKey struct{}

// WithClientKey binds a transport request to the key verified at handshake.
func WithClientKey(ctx context.Context, fingerprint string) context.Context {
	return context.WithValue(ctx, clientKey{}, fingerprint)
}

// MatchesClientKey also serves non-transport callers (HTTP bearer tokens and
// internal jobs), which have no peer and still check the database binding.
func MatchesClientKey(ctx context.Context, fingerprint string) bool {
	peer, ok := ctx.Value(clientKey{}).(string)
	return fingerprint != "" && (!ok || peer == fingerprint)
}

type credentialKey struct{}

func WithCredential(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, credentialKey{}, token)
}
func Credential(ctx context.Context) string {
	token, _ := ctx.Value(credentialKey{}).(string)
	return token
}
