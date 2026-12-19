package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/wiebe-xyz/spanbarn/internal/service"
)

// routeEnv carries the middleware shared by the route groups.
type routeEnv struct {
	rl       *RateLimiter
	ingestRL func(http.Handler) http.Handler
	apiRL    func(http.Handler) http.Handler
	// sessionAuth admits a session of the owner organization (or one with no
	// organization). identityAuth admits any session, for the routes that only
	// answer about the caller itself.
	sessionAuth  func(http.Handler) http.Handler
	identityAuth func(http.Handler) http.Handler
	alertAuth    func(http.Handler) http.Handler
	readAuth     func(http.Handler) http.Handler
	ingestAuth   func(http.Handler) http.Handler
	otlpAuth     func(http.Handler) http.Handler
}

// registerRoutes sets up all HTTP routes on the server's mux.
func (s *Server) registerRoutes() {
	rl := s.rateLimiter
	env := &routeEnv{
		rl:        rl,
		ingestRL:  RateLimitMiddleware(rl, "ingest"),
		apiRL:     RateLimitMiddleware(rl, "api"),
		alertAuth: SessionOrOwnerToken(s.sessions, s.oidcClient),
		readAuth:  s.readAuthMiddleware(),
	}
	env.identityAuth = SessionMiddleware(s.sessions)
	owner := ownerOnly(s.oidcClient)
	env.sessionAuth = func(h http.Handler) http.Handler { return env.identityAuth(owner(h)) }
	env.ingestAuth, env.otlpAuth = s.ingestAuthMiddleware()

	s.registerPublicRoutes(env)
	s.registerAuthRoutes()
	s.registerIngestRoutes(env)
	s.registerQueryRoutes(env)
	s.registerManagementRoutes(env)
	s.registerProjectRoutes(env)
}

// ingestAuthMiddleware returns the auth wrappers for the span ingest endpoints
// and for the OTLP endpoints. Both log each refused key (rejectedAuthLog).
func (s *Server) ingestAuthMiddleware() (ingestAuth, otlpAuth func(http.Handler) http.Handler) {
	check := s.keyCheck()
	if s.authorizer != nil {
		ingestAuth = s.rejectedAuth.wrap(func(next http.Handler) http.Handler { return keyAuth(check, true, next) })
		return ingestAuth, ingestAuth
	}
	ingestAuth = s.rejectedAuth.wrap(func(next http.Handler) http.Handler { return keyAuth(check, false, next) })
	otlpAuth = s.rejectedAuth.wrap(func(next http.Handler) http.Handler { return keyAuth(check, true, next) })
	return ingestAuth, otlpAuth
}

// registerPublicRoutes mounts the health, config, identity, OIDC and metrics
// endpoints.
func (s *Server) registerPublicRoutes(env *routeEnv) {
	// Health endpoint — no auth required.
	s.mux.HandleFunc("/api/v1/health", s.handleHealth)

	// Version endpoint — no auth required. Under /api so the ingress sends it
	// to the API pods like health (a bare /version would reach the SPA).
	s.mux.HandleFunc("GET /api/v1/version", s.handleVersion)

	// Client-config endpoint — public, no auth. Exposes only non-secret values
	// (e.g. funnelbarn project + ingest API key) that the SPA needs at boot.
	s.mux.HandleFunc("/api/v1/client-config", s.handleClientConfig)

	// Me endpoint — session auth required. Returns the current user's display
	// name so the SPA can show it in the profile chip without a cross-origin
	// request to IamBarn.
	if s.requires(depSessions) {
		s.mux.Handle("/api/v1/me", env.apiRL(env.identityAuth(http.HandlerFunc(s.handleMe))))
	}

	// IamBarn proxy — session auth required when OIDC is configured. Forwards
	// iambarn-profile widget requests to IamBarn with Bearer auth so the
	// widget works same-origin (no cross-site cookie issues).
	// Must be under /api/ so Caddy routes it to the Go service.
	// Registered unconditionally — handleIAMProxy returns 404 when OIDC is
	// not configured. (SetOIDCClient runs after registerRoutes, so we cannot
	// gate registration on s.oidc != nil here.)
	if s.requires(depSessions) {
		s.mux.Handle("/api/iam-proxy/", env.identityAuth(http.HandlerFunc(s.handleIAMProxy)))
	}

	// IAMBarn theme manifest — public, no auth, no redirects. Served at the
	// well-known path so IAMBarn can adopt SpanBarn's brand on its login page
	// when users arrive via an OAuth authorize redirect from this host.
	s.mux.HandleFunc("/.well-known/iambarn-theme.json", s.handleThemeManifest)

	s.registerOIDCRoutes(env)

	// Metrics endpoint.
	if s.requires(depMetrics) {
		s.mux.Handle("/metrics", s.metrics.Handler(s.metricsToken))
	}

	// Browser crash reports — rate limited but NOT session-authed: a crash on
	// the login page happens before any session exists, and a 401 there would
	// drop exactly the errors that stop operators from logging in. The handler
	// truncates every field, and the global body cap bounds the request.
	s.mux.Handle("/api/v1/client-errors", env.ingestRL(http.HandlerFunc(s.handleClientError)))

	// Setup guide: it carries an ingest key, so it needs a web session. GET
	// reads, POST creates the pending project (see handleSetup).
	if s.requires(depRepo) {
		s.mux.Handle("/api/v1/setup/{slug}", env.apiRL(env.sessionAuth(http.HandlerFunc(s.handleSetup))))
	}
}

// registerAuthRoutes mounts the local login (rate-limited per IP, throttled per
// account, followed by a cache warm) and logout routes. They need a session
// service and the user authenticator from WithLogin; a server without either
// serves neither. The routes live on authMux, which NewServerWithQuery puts in
// front of the middleware chain.
func (s *Server) registerAuthRoutes() {
	if !s.requires(depSessions, depLogin) {
		return
	}
	loginLimiter := NewRateLimiter(s.login.loginRate, s.login.ingestRate, s.login.apiRate)
	loginRL := RateLimitMiddleware(loginLimiter, "login")
	s.authMux = http.NewServeMux()
	s.authMux.Handle("/api/v1/login", loginRL(HandleLogin(s.login.userAuth, s.sessions, loginLimiter, func() {
		WarmLoginCaches(context.Background(), s.querySvc, s.logger)
	})))
	s.authMux.Handle("/api/v1/logout", HandleLogout(s.sessions))
}

// registerOIDCRoutes mounts the OIDC login flow and session refresh.
func (s *Server) registerOIDCRoutes(env *routeEnv) {
	// OIDC login flow — public, no auth required. Returns 404 when OIDC is not
	// configured server-side, so the SPA can fall through to local login.
	s.mux.HandleFunc("/api/v1/oidc/login", s.handleOIDCLogin)
	s.mux.HandleFunc("/api/v1/oidc/callback", s.handleOIDCCallback)
	// Post-logout landing — IamBarn redirects here after end-session; clears
	// the local session cookies. Public: it runs while tearing a session down.
	s.mux.HandleFunc("/api/v1/oidc/logout-complete", s.handleOIDCLogoutComplete)
	// Back-channel logout — public (the IdP is the caller; authenticity comes
	// from the signed logout token) but rate-limited under the login bucket.
	s.mux.Handle("/api/v1/oidc/backchannel-logout",
		RateLimitMiddleware(env.rl, "login")(http.HandlerFunc(s.handleBackchannelLogout)))
	// Forced session refresh — POST so split deployments route it to the
	// writer (readers mount SQLite read-only and cannot persist rotations).
	s.mux.Handle("/api/v1/session/refresh", env.apiRL(http.HandlerFunc(s.handleSessionRefresh)))
}

// registerIngestRoutes mounts the endpoints that accept telemetry.
func (s *Server) registerIngestRoutes(env *routeEnv) {
	ingestRL, ingestAuth, otlpAuth := env.ingestRL, env.ingestAuth, env.otlpAuth

	// Internal ingest endpoint — used by ingest pods to forward spans to writer.
	// Uses raw API key auth (pod-to-pod, no need for SHA256/DB lookup).
	if s.requires(depIngest) {
		internalAuth := func(next http.Handler) http.Handler {
			return keyAuth(keyCheck{static: s.apiKey}, true, next)
		}
		s.mux.Handle("/internal/v1/ingest", internalAuth(http.HandlerFunc(s.handleInternalIngest)))
	}

	// shed refuses telemetry while the storage volume is nearly full. It sits
	// *inside* auth deliberately: capacity state is internal, so an
	// unauthenticated caller should get 401 rather than learn that our disk is
	// filling. The auth lookup it costs is a read, which still succeeds on a
	// full volume — only writes fail.
	//
	// It is applied to telemetry routes only, never to the query or session
	// routes: the entire point is that the dashboard and login survive the
	// condition that makes ingest unsafe. /internal/v1/ingest is also left
	// ungated — it is the pod-to-pod forwarding path, and refusing there would
	// strand records in the sender's spool, which rotates and drops them.
	shed := s.admission.Middleware()
	if s.requires(depIngest) {
		s.mux.Handle("/api/v1/spans", ingestRL(ingestAuth(shed(s.congestionMiddleware(http.HandlerFunc(s.handleIngest))))))
		// OTLP/HTTP trace endpoint — only registered when there is an ingest handler.
		s.mux.Handle("/v1/traces", ingestRL(otlpAuth(shed(s.congestionMiddleware(http.HandlerFunc(s.handleOTLP))))))
	}
	if s.requires(depMetricsIngest) {
		// OTLP/HTTP metrics endpoint.
		s.mux.Handle("/v1/metrics", ingestRL(otlpAuth(shed(http.HandlerFunc(s.handleOTLPMetrics)))))
	}
	if s.requires(depLogsIngest) {
		// OTLP/HTTP logs endpoint.
		s.mux.Handle("/v1/logs", ingestRL(otlpAuth(shed(http.HandlerFunc(s.handleOTLPLogs)))))
	}

	// Frontend telemetry — session auth, accepts same format as /api/v1/spans.
	if s.requires(depIngest, depSessions) {
		s.mux.Handle("/api/v1/telemetry", ingestRL(env.sessionAuth(http.HandlerFunc(s.handleIngest))))
	}

	// E2E session endpoint — API key auth required; only works when e2e_enabled.
	if s.requires(depRepo, depSessions, depAuthorizer) {
		s.mux.Handle("/api/v1/e2e/session", ingestRL(ingestAuth(http.HandlerFunc(s.handleE2ESession))))
	}
}

// registerQueryRoutes mounts the read endpoints: traces and services, live
// tail, metrics and logs.
func (s *Server) registerQueryRoutes(env *routeEnv) {
	// Query endpoints — rate limited + session auth required.
	// List/aggregate endpoints get a short cache (30s); detail endpoints are not cached.
	if s.requires(depQuerySvc, depSessions) {
		(&queryHandlers{svc: s.querySvc}).register(s.mux, env)
	}

	// Live tail SSE endpoint — session auth required.
	if s.requires(depIngest, depSessions) {
		(&liveTailHandler{broadcaster: s.ingest.Broadcaster()}).register(s.mux, env.sessionAuth)
	}

	if s.requires(depRepo, depSessions) {
		s.registerMetricsAndLogsRoutes(env)
	}
}

// registerManagementRoutes mounts the session-authenticated endpoints for
// alerts, settings, saved queries, boards, trace exclusions and export.
func (s *Server) registerManagementRoutes(env *routeEnv) {
	if !s.requires(depRepo, depSessions) {
		return
	}
	apiRL := env.apiRL
	// Rate limited and session authenticated, the wrapper of every route here
	// except alerts.
	session := func(h http.Handler) http.Handler { return apiRL(env.sessionAuth(h)) }

	// Alert endpoints: rate limited, session auth or an owner-role M2M token.
	(&alertHandlers{svc: service.NewAlertService(s.repo)}).register(s.mux, func(h http.Handler) http.Handler { return apiRL(env.alertAuth(h)) })

	// Handlers that register their own paths: SLOs, burn alerts and status,
	// boards and release markers, and per-project calculated fields.
	slh := &sloHandlers{svc: service.NewSLOService(s.repo, slog.Default())}
	slh.register(s.mux, session)
	bh := &boardHandlers{svc: service.NewBoardService(s.repo, slog.Default())}
	bh.register(s.mux, session)
	newCalculatedFieldHandlers(s.repo).register(s.mux, session)

	(&settingsHandlers{svc: service.NewSettingsService(s.repo), dbPath: s.dbPath, spoolDir: s.spoolDir, cache: s.cache}).register(s.mux, session)
	(&savedQueryHandlers{svc: service.NewSavedQueryService(s.repo)}).register(s.mux, session)
	// Trace exclusions are persistent operation-level filters per project;
	// export streams NDJSON.
	(&traceExclusionHandlers{svc: service.NewTraceExclusionService(s.repo)}).register(s.mux, session)
	(&exportHandlers{svc: service.NewExportService(s.repo)}).register(s.mux, session)
}

// registerProjectRoutes mounts the project endpoints: read auth (session or
// read key) for listing; the middleware blocks mutating methods for API keys.
func (s *Server) registerProjectRoutes(env *routeEnv) {
	if !s.requires(depRepo, depSessions) {
		return
	}
	read := func(h http.Handler) http.Handler { return env.apiRL(env.readAuth(h)) }
	(&projectHandlers{svc: s.projectService(), settings: service.NewSettingsService(s.repo), cache: s.cache}).register(s.mux, read)
	(&keyRejectionHandlers{svc: service.NewKeyRejectionService(s.repo)}).register(s.mux, read)
}

// registerMetricsAndLogsRoutes mounts the metrics and logs query endpoints.
// Both accept a session or a read key, except pinned traces, which are
// per-user state and stay session-only.
func (s *Server) registerMetricsAndLogsRoutes(env *routeEnv) {
	msvc := service.NewMetricsService(s.repo)
	msvc.SetCache(s.cache)
	read := func(h http.Handler) http.Handler { return env.apiRL(env.readAuth(h)) }
	session := func(h http.Handler) http.Handler { return env.apiRL(env.sessionAuth(h)) }
	(&metricsQueryHandlers{svc: msvc}).register(s.mux, read)
	(&logsQueryHandlers{svc: service.NewLogsService(s.repo)}).register(s.mux, read, session)
}

// readAuthMiddleware authorizes read requests. A server with a repository first
// sends an old project id to the project it was merged into.
func (s *Server) readAuthMiddleware() func(http.Handler) http.Handler {
	auth := SessionOrReadKey(s.sessions, s.authorizer, s.oidcClient)
	if !s.requires(depRepo) {
		return auth
	}
	projects := s.projectService()
	resolve := withMergedProjects(projects)
	scope := withOrganizationScope(projects, s.oidcClient)
	names := withProjectNames(projects)
	return func(h http.Handler) http.Handler { return resolve(names(auth(scope(h)))) }
}
