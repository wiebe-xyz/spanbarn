package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
)

// keyCheck is the one decision "may this key through" that the HTTP
// middleware and the gRPC interceptor both call. With an authorizer it is the
// static hash plus the stored keys. Without one it is the single static key,
// compared in constant time.
type keyCheck struct {
	authorizer *auth.Authorizer
	static     string
}

// keyCheck returns the check the server's ingest endpoints use.
func (s *Server) keyCheck() keyCheck {
	return keyCheck{authorizer: s.authorizer, static: s.apiKey}
}

// identify resolves a presented key to what it stands for. It returns
// auth.ErrKeyLookupFailed when the key store could not answer (the caller
// retries) and auth.ErrUnauthorized for a key nothing matches. An empty key
// never matches, whatever the static key is.
func (c keyCheck) identify(key string) (auth.Identity, error) {
	if c.authorizer != nil {
		return c.authorizer.AuthorizeIdentity(key)
	}
	if key == "" || c.static == "" || !secretEqual(key, c.static) {
		return auth.Identity{}, auth.ErrUnauthorized
	}
	return auth.Identity{Scope: "full"}, nil
}

// withIdentity stores what a key stands for in the context.
func withIdentity(ctx context.Context, ident auth.Identity) context.Context {
	ctx = SetProjectID(ctx, ident.ProjectID)
	ctx = SetScope(ctx, ident.Scope)
	return SetEnvironment(ctx, ident.Environment)
}

// keyAuth authenticates an HTTP request by its API key: X-SpanBarn-Api-Key,
// and with bearer also Authorization: Bearer (the common OTel exporter
// pattern). A refused request answers 401, a key store that could not answer
// 503 with Retry-After.
func keyAuth(check keyCheck, bearer bool, next http.Handler) http.Handler {
	hint := "set X-SpanBarn-Api-Key header"
	if bearer {
		hint = "set X-SpanBarn-Api-Key or Authorization: Bearer header"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-SpanBarn-Api-Key")
		if key == "" && bearer {
			key = bearerToken(r)
		}
		if key == "" {
			writeError(w, http.StatusUnauthorized, "missing API key", hint)
			return
		}
		ident, err := check.identify(key)
		if err != nil {
			writeKeyError(w, err)
			return
		}
		recordKeyCaller(r, ident)
		next.ServeHTTP(w, r.WithContext(withIdentity(r.Context(), ident)))
	})
}

// grpcKeyError maps a failed key check to its gRPC status. refuse is called
// for a key that was refused, so the caller can log it.
func grpcKeyError(err error, refuse func(msg string) error) error {
	if errors.Is(err, auth.ErrKeyLookupFailed) {
		return status.Error(codes.Unavailable, "api key check unavailable, retry")
	}
	return refuse("invalid api key")
}

// extractGRPCKey reads the API key from x-spanbarn-api-key metadata or
// Authorization: Bearer <key> metadata, whichever is present first. bare is
// true when the key came from an authorization value without the "Bearer "
// prefix, which gRPC still accepts and HTTP does not (see noteBareGRPCAuth).
func extractGRPCKey(md metadata.MD) (key string, bare bool) {
	if vals := md.Get("x-spanbarn-api-key"); len(vals) > 0 && vals[0] != "" {
		return vals[0], false
	}
	if vals := md.Get("authorization"); len(vals) > 0 {
		key, hadPrefix := strings.CutPrefix(vals[0], "Bearer ")
		return key, !hadPrefix && key != ""
	}
	return "", false
}
