package api

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// parseTimeRange extracts from/to query params as time.Time values.
// Supports ISO 8601 (RFC 3339) and Unix timestamps (seconds).
func parseTimeRange(r *http.Request) (from, to time.Time, err error) {
	fromStr := r.URL.Query().Get("from")
	toStr := r.URL.Query().Get("to")

	if fromStr != "" {
		from, err = parseTimeParam(fromStr)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
	}

	if toStr != "" {
		to, err = parseTimeParam(toStr)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
	}

	return from, to, nil
}

// parseTimeParam parses a single time parameter as either RFC 3339 or Unix seconds.
func parseTimeParam(s string) (time.Time, error) {
	// Try RFC 3339 first.
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	// Try Unix timestamp.
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(n, 0), nil
}

// parseIntParam extracts an integer query parameter with a default value.
func parseIntParam(r *http.Request, name string, defaultVal int) int {
	s := r.URL.Query().Get(name)
	if s == "" {
		return defaultVal
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return defaultVal
	}
	return n
}

// parseInt64Param extracts an int64 query parameter with a default value.
func parseInt64Param(r *http.Request, name string, defaultVal int64) int64 {
	s := r.URL.Query().Get(name)
	if s == "" {
		return defaultVal
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return defaultVal
	}
	return n
}

// pathParam extracts a path segment by name from a URL path.
// For a pattern like /api/v1/services/{service}/operations/{operation}/timeseries,
// this function extracts values between known path segments.
func pathParam(path, name string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	// Extract by position based on known route patterns:
	// /api/v1/services/{service}/operations/{operation...}/timeseries
	// 0   1   2        3         4           5..n-1        n
	// /api/v1/traces/{traceId}
	// 0   1   2      3
	switch name {
	case "service":
		if len(parts) > 3 {
			v, _ := url.PathUnescape(parts[3])
			return v
		}
	case "operation":
		if len(parts) > 5 {
			// Operation name may contain encoded slashes (%2F), producing
			// extra path segments. Join everything between "operations/" and
			// the trailing "/timeseries" (or end of path).
			end := len(parts)
			if parts[end-1] == "timeseries" {
				end--
			}
			raw := strings.Join(parts[5:end], "/")
			v, _ := url.PathUnescape(raw)
			return v
		}
	case "traceId":
		if len(parts) > 3 {
			v, _ := url.PathUnescape(parts[3])
			return v
		}
	}
	return ""
}

// parseInterval parses an interval string like "1m", "5m", "15m", "1h".
func parseInterval(s string) time.Duration {
	switch s {
	case "5m":
		return 5 * time.Minute
	case "15m":
		return 15 * time.Minute
	case "1h":
		return time.Hour
	default:
		return time.Minute // default 1m
	}
}

// queryScope is what every dashboard query names in its URL: the project, the
// time range and the service filter. A zero ProjectID reads every project, an
// empty Service every service, and a zero From or To leaves that end open.
type queryScope struct {
	ProjectID int64
	From, To  time.Time
	Service   string
}

// parseQueryScope reads ?project_id, ?from, ?to and ?service. It fails on a
// from or to that is neither RFC 3339 nor Unix seconds; an unreadable
// project_id reads as 0, as it did at every handler before.
func parseQueryScope(r *http.Request) (queryScope, error) {
	from, to, err := parseTimeRange(r)
	if err != nil {
		return queryScope{}, err
	}
	return queryScope{
		ProjectID: parseInt64Param(r, "project_id", 0),
		From:      from,
		To:        to,
		Service:   r.URL.Query().Get("service"),
	}, nil
}

// parseGetScope runs the preamble shared by the GET query handlers: it enforces
// the GET method and parses the scope, writing the appropriate error response
// and returning ok=false on failure.
func parseGetScope(w http.ResponseWriter, r *http.Request) (queryScope, bool) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", "")
		return queryScope{}, false
	}
	scope, err := parseQueryScope(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid time range", err.Error())
		return queryScope{}, false
	}
	return scope, true
}

// parseGetTimeRange is parseGetScope for the handlers that read only the time
// range and take the rest of their scope from their own parameters.
func parseGetTimeRange(w http.ResponseWriter, r *http.Request) (from, to time.Time, ok bool) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", "")
		return
	}
	f, t, err := parseTimeRange(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid time range", err.Error())
		return
	}
	return f, t, true
}
