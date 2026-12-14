package api

import (
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/session"
)

// ownerRole is the IamBarn role an M2M client needs to change alerts.
const ownerRole = "owner"

// SessionOrOwnerToken authorizes the alert routes with either a SpanBarn session
// (cookie or opaque Bearer handle) or an IamBarn access-token JWT.
//
// A token reads when its role and organization pass the same check as the read
// routes, and only for the owner organization. It writes (POST, PUT, DELETE)
// only with the "owner" role in that organization. Every write logs one audit
// line with the client id, so a seat that manages alerts through an M2M client
// leaves a trace of which client did it. A token for another organization or
// without the role is refused with 403; an invalid token with 401.
//
// oidcFn is resolved at request time because the OIDC client is wired after the
// routes are registered; it may return nil, which leaves sessions only.
func SessionOrOwnerToken(sessions *session.Service, oidcFn func() *auth.OIDCClient) func(http.Handler) http.Handler {
	sessionMW := SessionMiddleware(sessions)
	return func(next http.Handler) http.Handler {
		bySession := sessionMW(ownerOnly(oidcFn)(next))
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			bearer := bearerToken(r)
			if oidcFn == nil || strings.Count(bearer, ".") != 2 {
				bySession.ServeHTTP(w, r)
				return
			}
			oc := oidcFn()
			if oc == nil {
				bySession.ServeHTTP(w, r)
				return
			}
			serveAlertToken(w, r, next, oc, bearer)
		})
	}
}

// serveAlertToken handles one alert request that carries an access-token JWT.
func serveAlertToken(w http.ResponseWriter, r *http.Request, next http.Handler, oc *auth.OIDCClient, bearer string) {
	claims, err := oc.VerifyAccessToken(r.Context(), bearer)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid or expired token", "")
		return
	}
	if !oc.Allowed(claims) || claims.OrganizationID != oc.OwnerOrganization() {
		writeError(w, http.StatusForbidden, oidcAccessDenied, "")
		return
	}
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	if !read && !slices.Contains(claims.Roles, ownerRole) {
		writeError(w, http.StatusForbidden, "changing alerts needs the owner role", "")
		return
	}
	recordCaller(r, authKindCLIToken, claims.OrganizationID)
	ctx := SetUsername(r.Context(), claims.PreferredName())
	r = r.WithContext(ctx)
	if read {
		next.ServeHTTP(w, r)
		return
	}
	sw := &statusWriter{ResponseWriter: w}
	next.ServeHTTP(sw, r)
	logAlertWrite(r, claims, sw.status)
}

// logAlertWrite records who changed an alert and with what result. It reads the
// client id from the token, which an M2M client always carries; a human token
// logs the subject instead.
func logAlertWrite(r *http.Request, claims auth.OIDCClaims, status int) {
	if status == 0 {
		status = http.StatusOK
	}
	who := claims.ClientID
	if who == "" {
		who = claims.Subject
	}
	trace.SpanFromContext(r.Context()).SetAttributes(
		attribute.String("alert.write.client_id", who),
		attribute.Int("alert.write.status", status),
	)
	slog.Default().Info("alert changed through access token",
		"client_id", who,
		"client_name", claims.ClientName,
		"method", r.Method,
		"path", r.URL.Path,
		"project_id", r.URL.Query().Get("project_id"),
		"status", status,
	)
}
