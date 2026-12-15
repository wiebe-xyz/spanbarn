package api

// corsTier is the CORS policy a path gets. The middleware runs before routing,
// so it reads the tier from routePolicies by exact path; a sibling path (the
// ingest endpoint /api/v1/spans and the session-authed stream
// /api/v1/spans/live) never inherits a tier.
type corsTier int

const (
	// The zero value is every path not listed: the AllowedOrigins policy,
	// without credentials.
	_ corsTier = iota
	// corsOpenIngest is public, API-key ingest. Browser SDKs post cross-origin
	// and authenticate with the X-SpanBarn-Api-Key header, not cookies, so any
	// origin is allowed WITHOUT credentials.
	corsOpenIngest
	// corsCredentialedIngest is session-authenticated, browser-driven ingest
	// (frontend telemetry and client errors). It carries the session cookie, so
	// credentials are required, but only for allow-listed origins.
	corsCredentialedIngest
)

// routePolicy is what the middlewares that run before routing apply to one
// exact path.
type routePolicy struct {
	cors corsTier
	// streams marks a GET that runs for as long as the client stays, so the
	// read budget would cut it off.
	streams bool
}

// routePolicies declares those settings once per path. A path that is not
// listed gets the strict CORS tier and the read budget. A test holds every path
// here to a route the package registers, so a rename cannot leave a policy
// behind that no route reaches.
var routePolicies = map[string]routePolicy{
	"/api/v1/spans":         {cors: corsOpenIngest},
	"/v1/traces":            {cors: corsOpenIngest},
	"/api/v1/telemetry":     {cors: corsCredentialedIngest},
	"/api/v1/client-errors": {cors: corsCredentialedIngest},
	"/api/v1/spans/live":    {streams: true},
	"/api/v1/export":        {streams: true},
}
