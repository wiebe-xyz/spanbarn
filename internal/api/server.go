package api

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/cache"
	"github.com/wiebe-xyz/spanbarn/internal/ingest"
	"github.com/wiebe-xyz/spanbarn/internal/observability"
	"github.com/wiebe-xyz/spanbarn/internal/selfmetrics"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/session"
	"github.com/wiebe-xyz/spanbarn/internal/tracebuffer"
)

// ServerConfig holds configuration for the HTTP server.
type ServerConfig struct {
	APIKey             string
	MaxBodyBytes       int64
	AllowedOrigins     []string
	Version            string
	Commit             string
	BuildTime          string
	Environment        string // e.g. "production", "staging", "testing"
	MetricsToken       string // Bearer token for /metrics; empty = no auth
	LoginRate          int    // per-minute rate limit for login; 0 = default (10)
	IngestRate         int    // per-minute rate limit for ingest; 0 = default (600)
	APIRate            int    // per-minute rate limit for API queries; 0 = default (120)
	PublicURL          string
	FunnelBarnEndpoint string
	FunnelBarnAPIKey   string
	FunnelBarnProject  string
	// BrandTraceSiteKey is the public site key of the BrandTrace page tracker;
	// empty leaves it out of the client config. BrandTraceSDKURL is the hosted SDK.
	BrandTraceSiteKey string
	BrandTraceSDKURL  string
	// ReadBudget bounds every API GET (SPANBARN_READ_BUDGET_SECONDS); 0 turns
	// the bound off.
	ReadBudget time.Duration
	// E2EEnabled explicitly opens the /api/v1/e2e/session endpoint on
	// non-production environments (SPANBARN_E2E_ENABLED). Default off.
	E2EEnabled bool
}

// Server is the HTTP server for SpanBarn.
type Server struct {
	mux            *http.ServeMux
	handler        http.Handler
	apiKey         string
	maxBodyBytes   int64
	allowedOrigins []string
	version        string
	commit         string
	buildTime      string
	environment    string
	metricsToken   string
	publicURL      string
	funnelBarn     funnelBarnConfig
	brandTrace     brandTraceConfig
	rateLimiter    *RateLimiter
	metrics        *Metrics
	ingest         *ingest.Handler
	metricsIngest  *ingest.MetricsHandler
	logsIngest     *ingest.LogsHandler
	admission      *Admission
	traceBuffer    *tracebuffer.TraceBuffer
	querySvc       *service.QueryService
	sessions       *session.Service
	authorizer     *auth.Authorizer
	repo           service.Store
	dbPath         string
	spoolDir       string
	cache          *cache.Cache
	logger         *slog.Logger
	rejectedAuth   *rejectedAuthLog
	keyUse         *keyUseLog
	bareAuthWarn   atomic.Int64 // wall-clock minute of the last bare-authorization line
	oidc           *auth.OIDCClient
	selfMetrics    *selfmetrics.Recorder
	e2eEnabled     bool
	login          *loginConfig
	authMux        *http.ServeMux
}

// SetSelfMetricsRecorder wires the self-metrics recorder so the request
// middleware records request rate and latency. Optional; nil disables it.
func (s *Server) SetSelfMetricsRecorder(rec *selfmetrics.Recorder) {
	s.selfMetrics = rec
}

// RegisterWorkerCounters exposes the span worker's processed and failed counts
// on /metrics. Writer mode calls it with the redis worker's snapshot.
func (s *Server) RegisterWorkerCounters(read func() (processed, failed int64)) {
	if s.metrics != nil {
		s.metrics.RegisterWorkerCounters(read)
	}
}

// RegisterQueueEvents exposes the writer's queue consumer events on /metrics.
func (s *Server) RegisterQueueEvents(events []string, read func(event string) int64) {
	if s.metrics != nil {
		s.metrics.RegisterQueueEvents(events, read)
	}
}

// SetOIDCClient wires the optional iambarn OIDC login adapter. When set, the
// frontend's client-config reports oidc.enabled=true and the SPA redirects to
// /api/v1/oidc/login on the login screen. Local single-user login still works.
func (s *Server) SetOIDCClient(c *auth.OIDCClient) {
	s.oidc = c
}

// oidcClient returns the wired OIDC adapter (may be nil). Used as the
// request-time getter for SessionOrReadKey, since the adapter is set after
// routes are registered.
func (s *Server) oidcClient() *auth.OIDCClient { return s.oidc }

// funnelBarnConfig captures the public bits of the FunnelBarn integration
// that the SPA needs at boot. Empty Endpoint disables analytics.
type funnelBarnConfig struct {
	Endpoint string
	APIKey   string
	Project  string
}

// brandTraceConfig captures the public bits of the BrandTrace page tracker.
// An empty SiteKey keeps the tracker out of the client config.
type brandTraceConfig struct {
	SiteKey string
	SDKURL  string
}

// ServerOption configures optional Server dependencies.
type ServerOption func(*Server)

// WithRepository attaches a repository for alert CRUD endpoints.
func WithRepository(repo service.Store) ServerOption {
	return func(s *Server) {
		s.repo = repo
	}
}

// WithAuthorizer attaches an Authorizer for DB-backed API key validation.
func WithAuthorizer(a *auth.Authorizer) ServerOption {
	return func(s *Server) {
		s.authorizer = a
	}
}

// WithPaths sets the database and spool directory paths for stats reporting.
func WithPaths(dbPath, spoolDir string) ServerOption {
	return func(s *Server) {
		s.dbPath = dbPath
		s.spoolDir = spoolDir
	}
}

// WithCache attaches a cache used by stats endpoints for SWR caching.
func WithCache(c *cache.Cache) ServerOption {
	return func(s *Server) {
		s.cache = c
	}
}

func WithTraceBuffer(tb *tracebuffer.TraceBuffer) ServerOption {
	return func(s *Server) {
		s.traceBuffer = tb
	}
}

// WithMetricsHandler attaches a MetricsHandler for OTLP metrics ingest.
func WithMetricsHandler(h *ingest.MetricsHandler) ServerOption {
	return func(s *Server) {
		s.metricsIngest = h
	}
}

// WithLogsHandler attaches a LogsHandler for OTLP logs ingest.
func WithLogsHandler(h *ingest.LogsHandler) ServerOption {
	return func(s *Server) {
		s.logsIngest = h
	}
}

// WithAdmission attaches a disk-pressure admission controller, which refuses
// telemetry once the storage volume is nearly full so that control-plane
// writes (notably the session insert that login depends on) keep working.
func WithAdmission(a *Admission) ServerOption {
	return func(s *Server) {
		s.admission = a
	}
}

// NewServer creates a new HTTP server with the given configuration.
func NewServer(cfg ServerConfig, ingestHandler *ingest.Handler, logger *slog.Logger) *Server {
	return NewServerWithQuery(cfg, ingestHandler, nil, nil, logger)
}

// NewServerWithQuery creates a new HTTP server with query service support.
// sessions may be nil, in which case no session-authenticated route is
// registered (ingest-only deployments without a database).
func NewServerWithQuery(cfg ServerConfig, ingestHandler *ingest.Handler, querySvc *service.QueryService, sessions *session.Service, logger *slog.Logger, opts ...ServerOption) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = 4 << 20 // 4 MiB default
	}

	s := &Server{
		mux:            http.NewServeMux(),
		apiKey:         cfg.APIKey,
		maxBodyBytes:   cfg.MaxBodyBytes,
		allowedOrigins: cfg.AllowedOrigins,
		version:        cfg.Version,
		commit:         cfg.Commit,
		buildTime:      cfg.BuildTime,
		environment:    cfg.Environment,
		metricsToken:   cfg.MetricsToken,
		publicURL:      cfg.PublicURL,
		funnelBarn: funnelBarnConfig{
			Endpoint: cfg.FunnelBarnEndpoint,
			APIKey:   cfg.FunnelBarnAPIKey,
			Project:  cfg.FunnelBarnProject,
		},
		brandTrace: brandTraceConfig{
			SiteKey: cfg.BrandTraceSiteKey,
			SDKURL:  cfg.BrandTraceSDKURL,
		},
		rateLimiter: NewRateLimiter(defaultRate(cfg.LoginRate, 10), defaultRate(cfg.IngestRate, 600), defaultRate(cfg.APIRate, 120)),
		metrics:     NewMetrics(),
		ingest:      ingestHandler,
		querySvc:    querySvc,
		sessions:    sessions,
		e2eEnabled:  cfg.E2EEnabled,
		logger:      logger,
	}
	s.rejectedAuth = newRejectedAuthLog(logger)
	s.keyUse = newKeyUseLog(logger)

	for _, opt := range opts {
		opt(s)
	}

	if s.traceBuffer != nil {
		s.metrics.RegisterTraceBuffer(s.traceBuffer.Stats)
	}

	// A server that accepts spans but has no TraceBuffer silently ingests
	// everything unsampled: handleOTLP falls through to Enqueue, and every
	// ingest.sample_ratio.* setting reads back fine while doing nothing. That is
	// exactly how runStandalone shipped for months, so say it out loud rather
	// than leaving it to be discovered by a full disk.
	if s.ingest != nil && s.traceBuffer == nil {
		logger.Warn("ingest is enabled without a trace buffer: span sampling is DISABLED and every ingest.sample_ratio setting will be ignored")
	}

	// The session service refreshes OIDC sessions through the same client the
	// server proxies with; resolve at request time because SetOIDCClient runs
	// after construction.
	if s.sessions != nil {
		s.sessions.SetOIDCProvider(s.oidcClient)
	}

	s.registerRoutes()

	// Build middleware chain: recovery -> requestID -> security -> tracing -> metrics -> logging -> CORS -> maxBodyBytes -> readBudget -> routes.
	var h http.Handler = s.mux
	h = readBudgetMiddleware(cfg.ReadBudget, h)
	h = maxBodyBytesMiddleware(s.maxBodyBytes, h)
	h = corsMiddleware(s.allowedOrigins, h)
	h = loggingMiddleware(logger, s.recordRequest, h)
	h = MetricsMiddleware(s.metrics)(h)
	h = observability.TracingMiddleware(h)
	h = SecurityHeaders(h)
	h = requestIDMiddleware(h)
	h = recoveryMiddleware(logger, h)
	s.handler = h
	if s.authMux != nil {
		// Login and logout answer outside the middleware chain, as they did when
		// the binary mounted them in front of this handler.
		s.authMux.Handle("/", h)
		s.handler = s.authMux
	}

	return s
}

// recordRequest feeds one finished request's status and latency to the
// self-metrics recorder, with the latency under its route pattern. It reads
// s.selfMetrics per request: the recorder is set after NewServer has built the
// middleware chain, and a recorder captured at build time stayed nil, so no
// request was ever recorded.
func (s *Server) recordRequest(r *http.Request, status int, elapsed time.Duration) {
	if s.selfMetrics == nil {
		return
	}
	s.selfMetrics.RecordRequest(s.routePattern(r), statusClass(status), float64(elapsed.Microseconds())/1000.0)
}

// routePattern returns the pattern of the registered route that serves r, or
// "" when none does. It matches without serving, so it works on the request
// the logging middleware holds, which the mux never sees.
func (s *Server) routePattern(r *http.Request) string {
	_, pattern := s.mux.Handler(r)
	return pattern
}

func defaultRate(v, fallback int) int {
	if v <= 0 {
		return fallback
	}
	return v
}

// Handler returns the fully wrapped http.Handler for use with httptest or http.Server.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// ListenAndServe starts the HTTP server on the given address.
func (s *Server) ListenAndServe(addr string) error {
	srv := &http.Server{
		Addr:         addr,
		Handler:      s.handler,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
	s.logger.Info("listening", "addr", addr)
	return srv.ListenAndServe()
}

// ListenAndServeContext starts the server and shuts down gracefully on context cancellation.
func (s *Server) ListenAndServeContext(ctx context.Context, addr string) error {
	srv := &http.Server{
		Addr:         addr,
		Handler:      s.handler,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		s.logger.Info("listening", "addr", addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}

// projectService builds the project service over the server store.
func (s *Server) projectService() *service.ProjectService {
	return service.NewProjectService(s.repo)
}
