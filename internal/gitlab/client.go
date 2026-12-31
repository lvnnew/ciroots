package gitlab

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const defaultUserAgent = "ciroots/0.1 (+https://github.com/lvnnew/ciroots)"

// Client is a minimal GitLab REST API client. Reads need read_api; MR notes need api.
type Client struct {
	BaseURL     string // e.g. https://gitlab.com
	Token       string
	HTTP        *http.Client
	UserAgent   string
	MaxRetries  int
	PerPage     int
	MaxRateWait time.Duration // give up if Retry-After exceeds this (default 1m)
	OnRateLimit func(wait time.Duration)

	mu        sync.Mutex
	remaining int
	resetAt   time.Time
	rateGate  rateLimitGate
}

func New(baseURL, token string) *Client {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		baseURL = "https://gitlab.com"
	}
	c := &Client{
		BaseURL:     baseURL,
		Token:       token,
		HTTP:        &http.Client{Timeout: 60 * time.Second},
		UserAgent:   defaultUserAgent,
		MaxRetries:  5,
		PerPage:     100,
		MaxRateWait: DefaultMaxRateWait,
		remaining:   1000,
	}
	c.rateGate.MaxWait = c.MaxRateWait
	return c
}

func (c *Client) syncRateGate() {
	c.rateGate.MaxWait = c.MaxRateWait
	if c.MaxRateWait <= 0 {
		c.rateGate.MaxWait = DefaultMaxRateWait
	}
	c.rateGate.OnNotice = c.OnRateLimit
}

func (c *Client) apiURL(path string, q url.Values) string {
	u := c.BaseURL + "/api/v4" + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

func (c *Client) do(ctx context.Context, method, path string, q url.Values) ([]byte, http.Header, error) {
	var lastErr error
	for attempt := 0; attempt <= c.MaxRetries; attempt++ {
		if err := c.waitRate(ctx); err != nil {
			return nil, nil, err
		}
		req, err := http.NewRequestWithContext(ctx, method, c.apiURL(path, q), nil)
		if err != nil {
			return nil, nil, err
		}
		if c.Token != "" {
			req.Header.Set("PRIVATE-TOKEN", c.Token)
		}
		ua := c.UserAgent
		if ua == "" {
			ua = defaultUserAgent
		}
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Accept", "application/json")

		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		c.noteRate(resp.Header)

		switch {
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == 429:
			c.syncRateGate()
			if err := c.rateGate.handle(ctx, resp.Header, path); err != nil {
				return nil, resp.Header, err
			}
			lastErr = fmt.Errorf("rate limited: %s", resp.Status)
			continue
		case resp.StatusCode >= 500:
			wait := time.Duration(attempt+1) * time.Second
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(wait):
			}
			lastErr = fmt.Errorf("gitlab %s: %s", path, resp.Status)
			continue
		case resp.StatusCode >= 400:
			return nil, resp.Header, &APIError{Status: resp.StatusCode, Body: string(body), Path: path}
		default:
			return body, resp.Header, nil
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("request failed")
	}
	return nil, nil, lastErr
}

func (c *Client) waitRate(ctx context.Context) error {
	c.mu.Lock()
	rem := c.remaining
	reset := c.resetAt
	c.mu.Unlock()
	if rem > 5 || reset.IsZero() || time.Now().After(reset) {
		return nil
	}
	d := time.Until(reset) + 100*time.Millisecond
	if d < 0 {
		return nil
	}
	c.syncRateGate()
	c.rateGate.notice(d)
	max := c.rateGate.maxWait()
	if deadline, ok := ctx.Deadline(); ok {
		rem := time.Until(deadline)
		if rem < 0 {
			rem = 0
		}
		if rem < max {
			max = rem
		}
	}
	if d > max {
		return &RateLimitError{RetryAfter: d, Path: "rate-limit-remaining"}
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (c *Client) noteRate(h http.Header) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v := h.Get("RateLimit-Remaining"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			c.remaining = n
		}
	}
	if v := h.Get("RateLimit-Reset"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			c.resetAt = time.Unix(n, 0)
		}
	}
}

func retryAfter(h http.Header, fallback time.Duration) time.Duration {
	if v := h.Get("Retry-After"); v != "" {
		if sec, err := strconv.Atoi(v); err == nil {
			return time.Duration(sec) * time.Second
		}
	}
	return fallback
}

// APIError is a non-retryable GitLab API error.
type APIError struct {
	Status int
	Body   string
	Path   string
}

func (e *APIError) Error() string {
	msg := strings.TrimSpace(e.Body)
	if len(msg) > 200 {
		msg = msg[:200] + "…"
	}
	if msg == "" {
		return fmt.Sprintf("gitlab API %s: HTTP %d", e.Path, e.Status)
	}
	return fmt.Sprintf("gitlab API %s: HTTP %d: %s", e.Path, e.Status, msg)
}

func (e *APIError) NotFound() bool { return e.Status == 404 }

// Project is a subset of GitLab project fields.
type Project struct {
	ID                int64  `json:"id"`
	PathWithNamespace string `json:"path_with_namespace"`
	Name              string `json:"name"`
	DefaultBranch     string `json:"default_branch"`
	CIConfigPath      string `json:"ci_config_path"`
	Archived          bool   `json:"archived"`
	WebURL            string `json:"web_url"`
	Description       string `json:"description"`
}

func (c *Client) ListGroupProjects(ctx context.Context, group string, includeArchived bool) ([]Project, error) {
	enc := url.PathEscape(group)
	var all []Project
	page := 1
	for {
		q := url.Values{}
		q.Set("per_page", strconv.Itoa(c.PerPage))
		q.Set("page", strconv.Itoa(page))
		q.Set("include_subgroups", "true")
		q.Set("with_shared", "false")
		if !includeArchived {
			q.Set("archived", "false")
		}
		body, hdr, err := c.do(ctx, http.MethodGet, "/groups/"+enc+"/projects", q)
		if err != nil {
			return nil, err
		}
		var batch []Project
		if err := json.Unmarshal(body, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if next := hdr.Get("X-Next-Page"); next == "" || next == "0" {
			break
		} else {
			page, _ = strconv.Atoi(next)
			if page == 0 {
				page++
			}
		}
		if len(batch) == 0 {
			break
		}
	}
	return all, nil
}

func (c *Client) GetProject(ctx context.Context, pathOrID string) (*Project, error) {
	enc := url.PathEscape(pathOrID)
	body, _, err := c.do(ctx, http.MethodGet, "/projects/"+enc, nil)
	if err != nil {
		return nil, err
	}
	var p Project
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// FileContent fetches a repository file (decoded).
func (c *Client) FileContent(ctx context.Context, project, filePath, ref string) (content []byte, blobSHA string, err error) {
	encProj := url.PathEscape(project)
	encFile := EncodeRepoFilePath(filePath)
	q := url.Values{}
	if ref != "" {
		q.Set("ref", ref)
	}
	body, _, err := c.do(ctx, http.MethodGet, "/projects/"+encProj+"/repository/files/"+encFile, q)
	if err != nil {
		if ae, ok := err.(*APIError); ok {
			if ae.NotFound() {
				return nil, "", notFoundErr(project, filePath, ref, ae.Error())
			}
			if ae.Status == 403 {
				return nil, "", forbiddenErr(project, filePath, ae.Error())
			}
		}
		return nil, "", err
	}
	var raw struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
		BlobID   string `json:"blob_id"`
		SHA      string `json:"content_sha256"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, "", err
	}
	if raw.Encoding != "" && raw.Encoding != "base64" {
		return nil, "", fmt.Errorf("unsupported file encoding %q", raw.Encoding)
	}
	decoded, err := decodeBase64(raw.Content)
	if err != nil {
		return nil, "", err
	}
	sha := raw.BlobID
	if sha == "" {
		sha = raw.SHA
	}
	return decoded, sha, nil
}

// ListTree lists repository tree entries under path (recursive optional).
func (c *Client) ListTree(ctx context.Context, project, path, ref string, recursive bool) ([]TreeEntry, error) {
	encProj := url.PathEscape(project)
	var all []TreeEntry
	page := 1
	for {
		q := url.Values{}
		q.Set("per_page", strconv.Itoa(c.PerPage))
		q.Set("page", strconv.Itoa(page))
		if path != "" {
			q.Set("path", path)
		}
		if ref != "" {
			q.Set("ref", ref)
		}
		if recursive {
			q.Set("recursive", "true")
		}
		body, hdr, err := c.do(ctx, http.MethodGet, "/projects/"+encProj+"/repository/tree", q)
		if err != nil {
			return nil, err
		}
		var batch []TreeEntry
		if err := json.Unmarshal(body, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if next := hdr.Get("X-Next-Page"); next == "" || next == "0" {
			break
		} else {
			page, _ = strconv.Atoi(next)
			if page == 0 {
				page++
			}
		}
		if len(batch) == 0 {
			break
		}
	}
	return all, nil
}

type TreeEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"` // tree|blob
	Path string `json:"path"`
	Mode string `json:"mode"`
}

// Compare returns changed file paths between two refs.
func (c *Client) Compare(ctx context.Context, project, from, to string) ([]string, error) {
	encProj := url.PathEscape(project)
	q := url.Values{}
	q.Set("from", from)
	q.Set("to", to)
	q.Set("straight", "true")
	body, _, err := c.do(ctx, http.MethodPost, "/projects/"+encProj+"/repository/compare", q)
	// GitLab compare is GET in newer APIs; try GET if POST fails method.
	if err != nil {
		body, _, err = c.do(ctx, http.MethodGet, "/projects/"+encProj+"/repository/compare", q)
		if err != nil {
			return nil, err
		}
	}
	var raw struct {
		Diffs []struct {
			OldPath string `json:"old_path"`
			NewPath string `json:"new_path"`
		} `json:"diffs"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	seen := map[string]struct{}{}
	var paths []string
	for _, d := range raw.Diffs {
		for _, p := range []string{d.NewPath, d.OldPath} {
			if p == "" {
				continue
			}
			if _, ok := seen[p]; ok {
				continue
			}
			seen[p] = struct{}{}
			paths = append(paths, p)
		}
	}
	return paths, nil
}

// GetRefKind classifies a ref via repository commits/tags APIs (best-effort).
func (c *Client) GetRefKind(ctx context.Context, project, ref string) (kind string, sha string, err error) {
	if looksLikeSHA(ref) {
		return "sha", ref, nil
	}
	encProj := url.PathEscape(project)
	// Try tag
	body, _, err := c.do(ctx, http.MethodGet, "/projects/"+encProj+"/repository/tags/"+url.PathEscape(ref), nil)
	if err == nil {
		var tag struct {
			Name   string `json:"name"`
			Commit struct {
				ID string `json:"id"`
			} `json:"commit"`
		}
		if json.Unmarshal(body, &tag) == nil && tag.Name != "" {
			return "tag", tag.Commit.ID, nil
		}
	}
	// Branch
	body, _, err = c.do(ctx, http.MethodGet, "/projects/"+encProj+"/repository/branches/"+url.PathEscape(ref), nil)
	if err == nil {
		var br struct {
			Name   string `json:"name"`
			Commit struct {
				ID string `json:"id"`
			} `json:"commit"`
		}
		if json.Unmarshal(body, &br) == nil && br.Name != "" {
			return "branch", br.Commit.ID, nil
		}
	}
	return "unknown", "", nil
}

func looksLikeSHA(s string) bool {
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// SetCACertFile appends a PEM CA bundle to the client's TLS trust store (env: CIROOTS_CA_CERT).
func (c *Client) SetCACertFile(path string) error {
	if path == "" {
		return nil
	}
	pem, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read CA cert %s: %w", path, err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return fmt.Errorf("CA cert %s: no certificates parsed", path)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	} else {
		tr.TLSClientConfig = tr.TLSClientConfig.Clone()
	}
	tr.TLSClientConfig.RootCAs = pool
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: 60 * time.Second}
	}
	c.HTTP.Transport = tr
	return nil
}

// GetProjectVariable returns one project CI/CD variable value (never lists all).
func (c *Client) GetProjectVariable(ctx context.Context, project, key string) (string, error) {
	encProj := url.PathEscape(project)
	body, _, err := c.do(ctx, http.MethodGet, "/projects/"+encProj+"/variables/"+url.PathEscape(key), nil)
	if err != nil {
		return "", err
	}
	var v struct {
		Value string `json:"value"`
		Key   string `json:"key"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return "", err
	}
	return v.Value, nil
}

// GetGroupVariable returns one group CI/CD variable value.
func (c *Client) GetGroupVariable(ctx context.Context, group, key string) (string, error) {
	enc := url.PathEscape(group)
	body, _, err := c.do(ctx, http.MethodGet, "/groups/"+enc+"/variables/"+url.PathEscape(key), nil)
	if err != nil {
		return "", err
	}
	var v struct {
		Value string `json:"value"`
		Key   string `json:"key"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return "", err
	}
	return v.Value, nil
}
