package api

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

func TestExtractGRPCKeyReportsBareAuthorization(t *testing.T) {
	tests := []struct {
		name     string
		md       metadata.MD
		wantKey  string
		wantBare bool
	}{
		{"api key header", metadata.Pairs("x-spanbarn-api-key", "k1"), "k1", false},
		{"bearer", metadata.Pairs("authorization", "Bearer k2"), "k2", false},
		{"bare value", metadata.Pairs("authorization", "k3"), "k3", true},
		{"api key header wins over a bare value", metadata.Pairs("x-spanbarn-api-key", "k4", "authorization", "k5"), "k4", false},
		{"empty authorization", metadata.Pairs("authorization", ""), "", false},
		{"bearer with nothing after it", metadata.Pairs("authorization", "Bearer "), "", false},
		{"no key at all", metadata.MD{}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key, bare := extractGRPCKey(tt.md)
			if key != tt.wantKey || bare != tt.wantBare {
				t.Fatalf("extractGRPCKey = (%q, %v), want (%q, %v)", key, bare, tt.wantKey, tt.wantBare)
			}
		})
	}
}

func bareAuthCount(t *testing.T, m *Metrics) float64 {
	t.Helper()
	var out dto.Metric
	if err := m.GRPCBareAuthorization.(prometheus.Metric).Write(&out); err != nil {
		t.Fatalf("Write: %v", err)
	}
	return out.GetCounter().GetValue()
}

// callThroughAuth runs one call with the given metadata through the auth
// interceptor and reports whether the handler was reached.
func callThroughAuth(s *Server, md metadata.MD) (reached bool, err error) {
	ctx := metadata.NewIncomingContext(context.Background(), md)
	_, err = grpcAuthInterceptor(s)(ctx, nil, &grpc.UnaryServerInfo{FullMethod: "/t/Export"},
		func(context.Context, any) (any, error) { reached = true; return nil, nil })
	return reached, err
}

func newBareAuthServer(logger *slog.Logger) *Server {
	return &Server{
		apiKey:       "static-key",
		metrics:      NewMetrics(),
		logger:       logger,
		rejectedAuth: newRejectedAuthLog(slog.New(slog.DiscardHandler)),
	}
}

// gRPC keeps accepting a bare authorization value for now. Each accepted call
// is counted so we learn whether a client relies on it before it is rejected.
func TestGRPCBareAuthorizationIsAcceptedAndCounted(t *testing.T) {
	infos := 0
	s := newBareAuthServer(slog.New(infoCountingHandler{n: &infos}))

	for range 3 {
		reached, err := callThroughAuth(s, metadata.Pairs("authorization", "static-key"))
		if err != nil || !reached {
			t.Fatalf("bare value was refused: reached=%v err=%v", reached, err)
		}
	}
	if got := bareAuthCount(t, s.metrics); got != 3 {
		t.Errorf("grpc_bare_authorization_total = %v, want 3", got)
	}
	if infos != 1 {
		t.Errorf("log lines = %d, want 1 per minute", infos)
	}
}

// The counter must stay at zero for the forms clients are meant to send, and
// for a bare value that does not authenticate.
func TestGRPCBareAuthorizationCounterIgnoresOtherForms(t *testing.T) {
	var n int
	s := newBareAuthServer(slog.New(infoCountingHandler{n: &n}))

	for name, md := range map[string]metadata.MD{
		"api key header": metadata.Pairs("x-spanbarn-api-key", "static-key"),
		"bearer":         metadata.Pairs("authorization", "Bearer static-key"),
		"wrong bare key": metadata.Pairs("authorization", "nope"),
	} {
		_, _ = callThroughAuth(s, md)
		if got := bareAuthCount(t, s.metrics); got != 0 {
			t.Fatalf("%s moved the counter to %v", name, got)
		}
	}
	if n != 0 {
		t.Errorf("log lines = %d, want 0", n)
	}
}

func TestBareGRPCAuthLogNamesKeyIDAndNeverTheKey(t *testing.T) {
	var sb strings.Builder
	s := newBareAuthServer(slog.New(slog.NewTextHandler(&sb, nil)))

	if _, err := callThroughAuth(s, metadata.Pairs("authorization", "static-key", "user-agent", "otel-go/1")); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	if !strings.Contains(out, "key_id=0") || !strings.Contains(out, "otel-go/1") || !strings.Contains(out, "/t/Export") {
		t.Errorf("log line misses caller details: %s", out)
	}
	if strings.Contains(out, "static-key") {
		t.Errorf("log line carries the key: %s", out)
	}
}

// infoCountingHandler counts INFO records emitted to it.
type infoCountingHandler struct{ n *int }

func (h infoCountingHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h infoCountingHandler) Handle(_ context.Context, r slog.Record) error {
	if r.Level == slog.LevelInfo {
		*h.n++
	}
	return nil
}
func (h infoCountingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h infoCountingHandler) WithGroup(string) slog.Handler      { return h }
