package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client is a thin HTTP client for the SpanBarn read API. It authenticates with
// a read-scoped API key and, when a project slug is configured, scopes queries
// to that project's numeric ID.
type Client struct {
	base      string
	http      *http.Client
	cfg       Config
	project   string // resolved project slug ("" → no scoping)
	projectID int64  // cached resolved ID (0 → not yet resolved / unknown)
	renewErr  error  // why the last attempt to renew the access token failed
}

func newClient() (*Client, error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, err
	}
	return &Client{
		base: strings.TrimRight(cfg.URL, "/"),
		http: &http.Client{Timeout: 30 * time.Second},
		cfg:  cfg,
	}, nil
}

// get performs a raw GET and returns the response body as JSON.
func (c *Client) get(path string) (json.RawMessage, error) {
	return c.send(http.MethodGet, path, nil)
}

// send performs one request with the configured credentials and returns the
// response body as JSON. A 401 re-authenticates once and retries.
func (c *Client) send(method, path string, body []byte) (json.RawMessage, error) {
	return c.sendRetry(method, path, body, false)
}

func (c *Client) sendRetry(method, path string, body []byte, retried bool) (json.RawMessage, error) {
	if !retried {
		c.refreshIfExpired()
	}

	var reqBody io.Reader
	if body != nil {
		reqBody = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, c.base+path, reqBody)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c.setAuthHeader(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	// Expired credentials? Re-authenticate once and retry.
	if resp.StatusCode == http.StatusUnauthorized && !retried && c.cfg.APIKey == "" && c.reauthenticate() {
		return c.sendRetry(method, path, body, true)
	}

	if resp.StatusCode >= 400 {
		err := httpStatusError(resp.StatusCode, respBody)
		if resp.StatusCode == http.StatusUnauthorized && c.renewErr != nil {
			// The stored credentials could have renewed the token and the
			// renewal failed: say why, or the 401 reads as a login nobody can fix.
			err = fmt.Errorf("%w (renewing the access token failed: %v)", err, c.renewErr)
		}
		return nil, err
	}
	return json.RawMessage(respBody), nil
}

// refreshIfExpired proactively refreshes an OIDC access token that is known to
// be expired.
func (c *Client) refreshIfExpired() {
	if c.cfg.APIKey != "" || c.cfg.AccessToken == "" || c.cfg.TokenExpiry <= 0 {
		return
	}
	if time.Now().Unix() < c.cfg.TokenExpiry {
		return
	}
	if c.renew(refreshOIDCToken) {
		_ = saveConfig(c.cfg)
	}
}

// renew runs one way of renewing the credentials, remembers why it failed and
// reports whether it worked.
func (c *Client) renew(do func(*Config) error) bool {
	c.renewErr = do(&c.cfg)
	return c.renewErr == nil
}

// setAuthHeader applies the credentials by precedence: API key, then OIDC
// access token, then session token.
func (c *Client) setAuthHeader(req *http.Request) {
	switch {
	case c.cfg.APIKey != "":
		req.Header.Set("X-SpanBarn-Api-Key", c.cfg.APIKey)
	case c.cfg.AccessToken != "":
		req.Header.Set("Authorization", "Bearer "+c.cfg.AccessToken)
	case c.cfg.SessionToken != "":
		req.Header.Set("Authorization", "Bearer "+c.cfg.SessionToken)
	}
}

// reauthenticate renews the credentials after a 401 and saves them. It reports
// whether the request is worth retrying.
func (c *Client) reauthenticate() bool {
	switch {
	case c.cfg.AuthType == "oidc-device" || c.cfg.AuthType == "oidc-m2m":
		if !c.renew(refreshOIDCToken) {
			return false
		}
	case c.cfg.Username != "" && c.cfg.Password != "":
		if !c.renew(func(cfg *Config) error {
			token, err := loginWithPassword(c.base, cfg.Username, cfg.Password)
			if err == nil {
				cfg.SessionToken = token
			}
			return err
		}) {
			return false
		}
	default:
		return false
	}
	_ = saveConfig(c.cfg)
	return true
}

// httpStatusError formats an error response, truncating the body to 300 bytes.
func httpStatusError(status int, body []byte) error {
	msg := strings.TrimSpace(string(body))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return fmt.Errorf("HTTP %d: %s", status, msg)
}

// query performs a GET against a project-scoped endpoint, injecting project_id
// (resolved from the configured slug) when not already set by the caller.
func (c *Client) query(path string, params url.Values) (json.RawMessage, error) {
	if params == nil {
		params = url.Values{}
	}
	if params.Get("project_id") == "" {
		id, err := c.resolveProjectID()
		if err != nil {
			return nil, err
		}
		if id != 0 {
			params.Set("project_id", strconv.FormatInt(id, 10))
		}
	}
	if enc := params.Encode(); enc != "" {
		path += "?" + enc
	}
	return c.get(path)
}

// resolveProjectID looks up the configured project slug's numeric ID via the
// projects endpoint, caching the result. Returns 0 when no project is set.
func (c *Client) resolveProjectID() (int64, error) {
	if c.projectID != 0 {
		return c.projectID, nil
	}
	if c.project == "" {
		return 0, nil
	}
	data, err := c.get("/api/v1/projects")
	if err != nil {
		return 0, err
	}
	var projects []struct {
		ID   int64  `json:"id"`
		Slug string `json:"slug"`
	}
	if err := json.Unmarshal(data, &projects); err != nil {
		return 0, fmt.Errorf("parse projects: %w", err)
	}
	for _, p := range projects {
		if p.Slug == c.project {
			c.projectID = p.ID
			return p.ID, nil
		}
	}
	if len(projects) == 1 {
		// A key bound to one project lists only that project. Reading it as
		// the asked project's data is the mistake this refuses.
		return 0, fmt.Errorf("project %q differs from the project of this API key (%q): use a key bound to %q, or drop --project", c.project, projects[0].Slug, c.project)
	}
	return 0, fmt.Errorf("project %q not found — run 'sb projects' to list available projects", c.project)
}
