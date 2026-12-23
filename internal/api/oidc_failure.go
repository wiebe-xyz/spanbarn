package api

import (
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	oidcRetryCookie = "spanbarn_oidc_retry"
	oidcRetryTTL    = 2 * time.Minute
)

// Fixed codes the sign-in page maps to a message. Nothing from the provider or
// the URL is ever shown.
const (
	oidcCodeExpired     = "expired"
	oidcCodeFailed      = "failed"
	oidcCodeUnavailable = "unavailable"
	oidcCodeDenied      = "access_denied"
)

// wantsHTML reports whether the request is a browser navigation. API clients
// keep their JSON answers.
func wantsHTML(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

// clearOIDCFlowCookies expires the named short-lived flow cookies.
func clearOIDCFlowCookies(w http.ResponseWriter, secure bool, names ...string) {
	for _, name := range names {
		http.SetCookie(w, oidcShortLivedCookie(name, "", secure))
	}
}

// oidcFailure ends a failed sign-in step. A browser lands on the dashboard
// sign-in page with a fixed error code; any other client gets the JSON answer.
// The reason stays in the log.
func (s *Server) oidcFailure(w http.ResponseWriter, r *http.Request, code, reason, plain string, status int) {
	s.logger.Warn("oidc: sign-in failed", "code", code, "reason", reason)
	if !wantsHTML(r) {
		writeError(w, status, plain, "")
		return
	}
	clearOIDCFlowCookies(w, isSecureRequest(r), oidcStateCookie, oidcNonceCookie, oidcNextCookie, oidcRetryCookie)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/login?error="+url.QueryEscape(code), http.StatusFound)
}

// oidcStaleFlow answers a callback whose state or nonce no longer matches (an
// expired flow, a second tab, the back button). A browser with a live session
// goes to the page it wanted. Otherwise sign-in restarts once, keeping that
// page; a short-lived cookie stops a second restart, so a failing flow ends on
// the sign-in page with the "expired" code instead of looping.
func (s *Server) oidcStaleFlow(w http.ResponseWriter, r *http.Request, reason, plain string) {
	if !wantsHTML(r) {
		s.oidcFailure(w, r, oidcCodeExpired, reason, plain, http.StatusBadRequest)
		return
	}
	secure := isSecureRequest(r)
	next := "/"
	if c, err := r.Cookie(oidcNextCookie); err == nil {
		next = safeNextPath(c.Value)
	}
	if s.hasLiveSession(r) {
		s.logger.Info("oidc: stale callback with a live session", "reason", reason)
		clearOIDCFlowCookies(w, secure, oidcStateCookie, oidcNonceCookie, oidcNextCookie, oidcRetryCookie)
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, next, http.StatusFound)
		return
	}
	if _, err := r.Cookie(oidcRetryCookie); err == nil {
		s.oidcFailure(w, r, oidcCodeExpired, reason+" (after restart)", plain, http.StatusBadRequest)
		return
	}
	s.logger.Warn("oidc: stale callback, restarting sign-in", "reason", reason)
	retry := oidcShortLivedCookie(oidcRetryCookie, "1", secure)
	retry.MaxAge = int(oidcRetryTTL.Seconds())
	http.SetCookie(w, retry)
	target := "/api/v1/oidc/login"
	if next != "/" {
		target += "?next=" + url.QueryEscape(next)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target, http.StatusFound)
}

// hasLiveSession reports whether the request carries a valid session cookie.
func (s *Server) hasLiveSession(r *http.Request) bool {
	if s.sessions == nil {
		return false
	}
	c, err := r.Cookie("session")
	if err != nil || c.Value == "" {
		return false
	}
	_, err = s.sessions.Authenticate(r.Context(), c.Value)
	return err == nil
}

// oidcProviderErrorCode maps an error the provider returned to a fixed code.
func oidcProviderErrorCode(providerErr string) string {
	switch providerErr {
	case "access_denied":
		return oidcCodeDenied
	case "server_error", "temporarily_unavailable":
		return oidcCodeUnavailable
	default:
		return oidcCodeFailed
	}
}
