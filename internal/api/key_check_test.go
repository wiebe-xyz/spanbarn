package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
)

// Both transports ask the same question, so one key gets the same verdict and
// the same identity on HTTP and on gRPC, in every way the server can be wired.
func TestHTTPAndGRPCAgreeOnEveryKey(t *testing.T) {
	const static, stored = "static-key-value", "stored-key-value"
	store := fakeKeyStore{hash: auth.HashKey(stored), record: auth.APIKeyRecord{ID: 7, ProjectID: 95, Scope: "ingest", Environment: "staging"}}
	servers := map[string]*Server{
		"static key only":     {apiKey: static},
		"authorizer and keys": {apiKey: static, authorizer: auth.NewAuthorizer(auth.HashKey(static), store, nil)},
		"key store down":      {apiKey: static, authorizer: auth.NewAuthorizer("", brokenKeyLookup{}, nil)},
	}
	for name, s := range servers {
		for _, key := range []string{static, stored, "wrong-key", " ", "Static-Key-Value"} {
			var httpProject int64
			httpCode := serveKeyOverHTTP(s, key, &httpProject)

			var grpcProject int64
			grpcCode := serveKeyOverGRPC(t, s, key, &grpcProject)

			if (httpCode == http.StatusOK) != (grpcCode == codes.OK) ||
				(httpCode == http.StatusUnauthorized) != (grpcCode == codes.Unauthenticated) ||
				(httpCode == http.StatusServiceUnavailable) != (grpcCode == codes.Unavailable) {
				t.Errorf("%s, key %q: HTTP %d but gRPC %v", name, key, httpCode, grpcCode)
			}
			if httpProject != grpcProject {
				t.Errorf("%s, key %q: HTTP project %d, gRPC project %d", name, key, httpProject, grpcProject)
			}
		}
	}
}

func serveKeyOverHTTP(s *Server, key string, project *int64) int {
	h := keyAuth(s.keyCheck(), true, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		*project = GetProjectID(r.Context())
	}))
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", nil)
	req.Header.Set("X-SpanBarn-Api-Key", key)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func serveKeyOverGRPC(t *testing.T, s *Server, key string, project *int64) codes.Code {
	t.Helper()
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-spanbarn-api-key", key))
	info := &grpc.UnaryServerInfo{FullMethod: "/opentelemetry.proto.collector.trace.v1.TraceService/Export"}
	_, err := grpcAuthInterceptor(s)(ctx, nil, info, func(ctx context.Context, _ any) (any, error) {
		*project = GetProjectID(ctx)
		return nil, nil
	})
	return status.Code(err)
}

func TestKeyCheckStaticKey(t *testing.T) {
	c := keyCheck{static: "the-static-key"}
	if ident, err := c.identify("the-static-key"); err != nil || ident.ProjectID != 0 || ident.Scope != "full" {
		t.Errorf("static key: %+v, %v", ident, err)
	}
	for _, key := range []string{"", "the-static-key ", "other"} {
		if _, err := c.identify(key); err == nil {
			t.Errorf("key %q accepted", key)
		}
	}
}

// With no static key set, an empty presented key must not match the empty
// string it would be compared with.
func TestKeyCheckEmptyKeyNeverMatchesAnEmptyStaticKey(t *testing.T) {
	if _, err := (keyCheck{}).identify(""); err == nil {
		t.Fatal("empty key accepted against an empty static key")
	}
	if _, err := (keyCheck{}).identify("anything"); err == nil {
		t.Fatal("key accepted with no static key and no authorizer")
	}
}
