package github

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Deca2242/skillhub/internal/shared/ports"
)

const (
	// MaxCurlResponseBytes caps the HTTP response body accepted when reading
	// GitHub through curl.
	MaxCurlResponseBytes = 16 * 1024 * 1024

	maxCurlRedirects = 2
	githubAPIBase    = "https://api.github.com/"
	curlUserAgent    = "skillhub"
)

// scrubbedCurlEnv blanks credential and config variables so curl never
// inherits tokens or netrc/curlrc overrides from the parent environment.
var scrubbedCurlEnv = []string{
	"GH_TOKEN=",
	"GITHUB_TOKEN=",
	"GH_ENTERPRISE_TOKEN=",
	"GITHUB_ENTERPRISE_TOKEN=",
	"GH_CONFIG_DIR=",
	"GITHUB_API_URL=",
	"NETRC=",
	"CURL_HOME=",
}

// curlBaseArgs bounds every unauthenticated GitHub request: -q must come
// first to disable ~/.curlrc, only https is allowed, redirects are never
// followed automatically (--max-redirs 0 with --location turns them into
// exit code 47), --fail is omitted so 3xx/4xx headers and bodies remain
// readable, --suppress-connect-headers hides proxy CONNECT blocks, and
// --globoff treats URLs literally.
var curlBaseArgs = []string{
	"-q", "--silent", "--show-error", "--max-time", "30",
	"--proto", "=https", "--location", "--max-redirs", "0",
	"--max-filesize", strconv.Itoa(MaxCurlResponseBytes),
	"--globoff", "-i", "--suppress-connect-headers",
	"-H", "User-Agent: " + curlUserAgent,
}

// ErrNoGitHubTool reports that neither gh nor curl could be executed.
var ErrNoGitHubTool = errors.New("github: neither gh nor curl is installed")

// ErrRedirectRefused reports a redirect that exceeded the hop limit, looped,
// or pointed outside https://api.github.com/.
var ErrRedirectRefused = errors.New("github: redirect refused")

// ErrResponseTooLarge reports a curl response that exceeded MaxCurlResponseBytes.
var ErrResponseTooLarge = errors.New("github: response exceeded size limit")

// ErrBlobSHAMismatch reports a downloaded blob whose content does not match
// the requested git blob SHA-1.
var ErrBlobSHAMismatch = errors.New("github: blob content SHA mismatch")

// NoToolError wraps ErrNoGitHubTool and lets upper layers recognize it
// without importing this package.
type NoToolError struct {
	Err error
}

func (e *NoToolError) Error() string {
	if e.Err == nil {
		return ErrNoGitHubTool.Error()
	}
	return fmt.Sprintf("%s: %s", ErrNoGitHubTool, e.Err)
}

func (e *NoToolError) Unwrap() []error {
	if e.Err == nil {
		return []error{ErrNoGitHubTool}
	}
	return []error{ErrNoGitHubTool, e.Err}
}

// GitHubToolMissing marks the failure as missing both gh and curl.
func (e *NoToolError) GitHubToolMissing() bool { return true }

// RateLimitError wraps ports.ErrRateLimited for unauthenticated curl
// responses, carrying the reset time (only when x-ratelimit-remaining is 0),
// the Retry-After wait for secondary limits, and whether the request ran
// without a signed-in gh session.
type RateLimitError struct {
	ResetAt         time.Time
	RetryAfter      time.Duration
	Unauthenticated bool
	Err             error
}

func (e *RateLimitError) Error() string { return e.Err.Error() }
func (e *RateLimitError) Unwrap() error { return e.Err }

// RateLimitReset returns the reset timestamp reported by GitHub when
// x-ratelimit-remaining was 0, or the zero time otherwise.
func (e *RateLimitError) RateLimitReset() time.Time { return e.ResetAt }

// RateLimitRetryAfter returns the Retry-After wait for secondary rate limits,
// or 0 when absent.
func (e *RateLimitError) RateLimitRetryAfter() time.Duration { return e.RetryAfter }

// RateLimitUnauthenticated reports whether the exhausted quota was the
// unauthenticated curl limit.
func (e *RateLimitError) RateLimitUnauthenticated() bool { return e.Unauthenticated }

// UnauthNotFoundError wraps ports.ErrRepoNotFound when an unauthenticated curl
// request received HTTP 404 for a repository root.
type UnauthNotFoundError struct {
	Err error
}

func (e *UnauthNotFoundError) Error() string { return e.Err.Error() }
func (e *UnauthNotFoundError) Unwrap() error { return e.Err }

// UnauthenticatedNotFound marks the 404 as coming from a request without a gh session.
func (e *UnauthNotFoundError) UnauthenticatedNotFound() bool { return true }

// RedirectError wraps ErrRedirectRefused with the rejected target URL.
type RedirectError struct {
	URL string
	Err error
}

func (e *RedirectError) Error() string {
	return fmt.Sprintf("%s (%s): %s", ErrRedirectRefused, e.URL, e.Err)
}

func (e *RedirectError) Unwrap() []error { return []error{ErrRedirectRefused, e.Err} }

// TooLargeError wraps ErrResponseTooLarge.
type TooLargeError struct {
	URL   string
	Limit int64
	Err   error
}

func (e *TooLargeError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s (%s, limit %d): %s", ErrResponseTooLarge, e.URL, e.Limit, e.Err)
	}
	return fmt.Sprintf("%s (%s, limit %d)", ErrResponseTooLarge, e.URL, e.Limit)
}

func (e *TooLargeError) Unwrap() error { return ErrResponseTooLarge }

// BlobSHAMismatchError wraps ErrBlobSHAMismatch with the expected and actual
// git blob SHA-1 digests.
type BlobSHAMismatchError struct {
	Repo string
	Want string
	Got  string
}

func (e *BlobSHAMismatchError) Error() string {
	return fmt.Sprintf("%s for %s: want %s, got %s", ErrBlobSHAMismatch, e.Repo, e.Want, e.Got)
}

func (e *BlobSHAMismatchError) Unwrap() error { return ErrBlobSHAMismatch }

// BlobSHAMismatch marks the failure as a blob digest mismatch.
func (e *BlobSHAMismatchError) BlobSHAMismatch() bool { return true }

func (c *Client) shouldUseCurl() bool {
	c.curlMu.Lock()
	v := c.useCurl
	c.curlMu.Unlock()
	return v
}

func (c *Client) enableCurl() {
	c.curlMu.Lock()
	c.useCurl = true
	c.rateLimitUntil = time.Time{}
	c.lastRateLimit = nil
	c.curlMu.Unlock()
}

func (c *Client) disableCurl() {
	c.curlMu.Lock()
	c.useCurl = false
	c.curlMu.Unlock()
}

func (c *Client) clearRateLimit() {
	c.curlMu.Lock()
	c.rateLimitUntil = time.Time{}
	c.lastRateLimit = nil
	c.curlMu.Unlock()
}

func (c *Client) recordUnauthRateLimit(err error) {
	var rl *RateLimitError
	if !errors.As(err, &rl) || !rl.Unauthenticated {
		return
	}
	now := time.Now()
	var until time.Time
	switch {
	case rl.RetryAfter > 0:
		until = now.Add(rl.RetryAfter)
	case !rl.ResetAt.IsZero() && rl.ResetAt.After(now):
		until = rl.ResetAt
	}
	c.curlMu.Lock()
	c.useCurl = false
	if !until.IsZero() {
		c.rateLimitUntil = until
		c.lastRateLimit = rl
	}
	c.curlMu.Unlock()
}

func shouldReprobeGH(err error) bool {
	if err == nil {
		return false
	}
	if isUnauthRateLimit(err) {
		return true
	}
	var unf *UnauthNotFoundError
	if errors.As(err, &unf) && unf.UnauthenticatedNotFound() {
		return true
	}
	return errors.Is(err, ports.ErrNotAuthenticated)
}

func (c *Client) activeRateLimit() *RateLimitError {
	c.curlMu.Lock()
	defer c.curlMu.Unlock()
	if c.lastRateLimit == nil || c.rateLimitUntil.IsZero() {
		return nil
	}
	if time.Now().Before(c.rateLimitUntil) {
		return c.lastRateLimit
	}
	c.rateLimitUntil = time.Time{}
	c.lastRateLimit = nil
	return nil
}

func isUnauthRateLimit(err error) bool {
	var rl *RateLimitError
	return errors.As(err, &rl) && rl.Unauthenticated
}

func isToolMissing(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ports.ErrInvalidCommand) {
		return false
	}
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "executable file not found") ||
		strings.Contains(msg, "no such file or directory") ||
		strings.Contains(msg, "not installed")
}

func isNoSessionCLI(lower string) bool {
	return strings.Contains(lower, "gh auth login") ||
		strings.Contains(lower, "not logged in") ||
		strings.Contains(lower, "set gh_token") ||
		strings.Contains(lower, "set the gh_token")
}

func isTooLargeRunnerErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "exceeded") && strings.Contains(msg, "bytes")
}

func isRedirectStatus(status int) bool {
	switch status {
	case 301, 302, 303, 307, 308:
		return true
	default:
		return false
	}
}

func isValidHeaderValue(v string) bool {
	return !strings.ContainsAny(v, "\r\n\x00")
}

func parseRateLimitReset(headers map[string]string) time.Time {
	raw := strings.TrimSpace(headers["x-ratelimit-reset"])
	if raw == "" {
		return time.Time{}
	}
	sec, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || sec <= 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}

func parseRetryAfter(headers map[string]string) time.Duration {
	raw := strings.TrimSpace(headers["retry-after"])
	if raw == "" {
		return 0
	}
	sec, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || sec <= 0 {
		return 0
	}
	return time.Duration(sec) * time.Second
}

func checkGitHubAPIURL(raw string) error {
	if raw == "" {
		return errors.New("empty URL")
	}
	if strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) || r == '\\' }) {
		return errors.New("the URL holds a space, a backslash or a control character")
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return fmt.Errorf("parse URL: %w", err)
	case u.Scheme != "https":
		return errors.New("the URL is not https")
	case u.Host != "api.github.com":
		return fmt.Errorf("host %q is not api.github.com", u.Host)
	case u.User != nil:
		return errors.New("the URL holds credentials")
	case u.Fragment != "" || strings.Contains(raw, "#"):
		return errors.New("the URL holds a fragment")
	case !strings.HasPrefix(raw, githubAPIBase):
		return errors.New("the URL is outside https://api.github.com/")
	}
	return nil
}

func resolveRedirect(currentURL, location string, visited map[string]bool, redirects int) (string, error) {
	if redirects >= maxCurlRedirects {
		return "", &RedirectError{URL: currentURL, Err: fmt.Errorf("exceeded maximum of %d redirects", maxCurlRedirects)}
	}
	loc := strings.TrimSpace(location)
	if loc == "" {
		return "", &RedirectError{URL: currentURL, Err: errors.New("missing Location header")}
	}
	if strings.ContainsFunc(loc, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) || r == '\\' }) {
		return "", &RedirectError{URL: loc, Err: errors.New("the Location header holds a space, a backslash or a control character")}
	}
	target := loc
	if strings.HasPrefix(loc, "/") && !strings.HasPrefix(loc, "//") {
		base, err := url.Parse(currentURL)
		if err != nil {
			return "", &RedirectError{URL: loc, Err: err}
		}
		ref, err := url.Parse(loc)
		if err != nil {
			return "", &RedirectError{URL: loc, Err: err}
		}
		target = base.ResolveReference(ref).String()
	}
	if err := checkGitHubAPIURL(target); err != nil {
		return "", &RedirectError{URL: target, Err: err}
	}
	if visited[target] {
		return "", &RedirectError{URL: target, Err: errors.New("redirect loop detected")}
	}
	return target, nil
}

func isConnectEstablished(headerBlock []byte) bool {
	line, _, _ := strings.Cut(strings.ReplaceAll(string(headerBlock), "\r\n", "\n"), "\n")
	return strings.Contains(strings.ToLower(line), "connection established")
}

func parseCurlResponse(raw []byte) (httpResponse, bool) {
	rest := raw
	for bytes.HasPrefix(rest, []byte("HTTP/")) {
		headerBlock, body, found := splitHeaderBody(rest)
		if !found {
			return httpResponse{}, false
		}
		status, headers, ok := parseHeaders(headerBlock)
		if !ok {
			return httpResponse{}, false
		}
		// Skip 1xx informational blocks (e.g. 103 Early Hints) and proxy
		// CONNECT responses that older curl versions or proxies may emit.
		if status >= 100 && status < 200 {
			rest = body
			continue
		}
		if status == 200 && isConnectEstablished(headerBlock) {
			if !bytes.HasPrefix(body, []byte("HTTP/")) {
				return httpResponse{}, false
			}
			rest = body
			continue
		}
		return httpResponse{
			status:  status,
			headers: headers,
			etag:    headers["etag"],
			body:    body,
		}, true
	}
	return httpResponse{}, false
}

func (c *Client) getCurl(ctx context.Context, endpoint, accept string, isRepoRoot bool) ([]byte, bool, error) {
	currentURL := githubAPIBase + endpoint
	if err := checkGitHubAPIURL(currentURL); err != nil {
		return nil, false, fmt.Errorf("github curl %s: %w", endpoint, err)
	}

	cacheable := isETagCachedEndpoint(endpoint)
	var cached cachedEntry
	var hasCached bool
	if cacheable {
		cached, hasCached = c.cache.get(endpoint)
	}

	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultRequestTimeout)
		defer cancel()
	}

	visited := map[string]bool{currentURL: true}
	redirects := 0

	for {
		args := append([]string(nil), curlBaseArgs...)
		if accept != "" && isValidHeaderValue(accept) {
			args = append(args, "-H", "Accept: "+accept)
		}
		if hasCached && cached.ETag != "" && isValidHeaderValue(cached.ETag) {
			args = append(args, "-H", "If-None-Match: "+cached.ETag)
		}
		args = append(args, "--url", currentURL)

		res, err := c.runner.Run(ctx, ports.Command{
			Name:       "curl",
			Args:       args,
			Dir:        "/",
			Env:        append([]string(nil), scrubbedCurlEnv...),
			NoTerminal: true,
		})
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, true, fmt.Errorf("curl %s: %w", endpoint, err)
			}
			if isToolMissing(err) {
				return nil, false, &NoToolError{Err: err}
			}
			if isTooLargeRunnerErr(err) {
				return nil, true, &TooLargeError{URL: currentURL, Limit: MaxCurlResponseBytes, Err: err}
			}
			return nil, false, fmt.Errorf("curl %s: %w", endpoint, err)
		}

		if res.ExitCode == 63 {
			return nil, true, &TooLargeError{URL: currentURL, Limit: MaxCurlResponseBytes, Err: errors.New(strings.TrimSpace(string(res.Stderr)))}
		}

		resp, hasHTTP := parseCurlResponse(res.Stdout)
		if res.ExitCode == 47 {
			if !hasHTTP || !isRedirectStatus(resp.status) {
				return nil, true, &RedirectError{URL: currentURL, Err: errors.New("curl refused redirect")}
			}
			next, rerr := resolveRedirect(currentURL, resp.headers["location"], visited, redirects)
			if rerr != nil {
				return nil, true, rerr
			}
			visited[next] = true
			currentURL = next
			redirects++
			continue
		}

		if res.ExitCode != 0 {
			return nil, true, fmt.Errorf("curl %s exited with %d: %s", endpoint, res.ExitCode, strings.TrimSpace(string(res.Stderr)))
		}
		if !hasHTTP {
			return nil, true, fmt.Errorf("curl %s: missing HTTP response headers", endpoint)
		}
		if int64(len(resp.body)) > MaxCurlResponseBytes {
			return nil, true, &TooLargeError{URL: currentURL, Limit: MaxCurlResponseBytes, Err: fmt.Errorf("%d bytes", len(resp.body))}
		}
		if isRedirectStatus(resp.status) {
			next, rerr := resolveRedirect(currentURL, resp.headers["location"], visited, redirects)
			if rerr != nil {
				return nil, true, rerr
			}
			visited[next] = true
			currentURL = next
			redirects++
			continue
		}
		if resp.status == 304 {
			if cacheable && hasCached {
				return append([]byte(nil), cached.Body...), true, nil
			}
			return nil, true, fmt.Errorf("curl %s: unexpected HTTP 304 without cached entry", endpoint)
		}
		if resp.status >= 200 && resp.status < 300 {
			if cacheable && resp.etag != "" {
				_ = c.cache.set(endpoint, resp.etag, resp.body)
			}
			return resp.body, true, nil
		}
		return nil, true, mapHTTPErrorFor(endpoint, resp, res.Stderr, isRepoRoot, true)
	}
}

func gitBlobSHA(content []byte) string {
	h := sha1.New() //nolint:gosec // Git blob object IDs are SHA-1 by specification.
	fmt.Fprintf(h, "blob %d\x00", len(content))
	h.Write(content)
	return hex.EncodeToString(h.Sum(nil))
}
