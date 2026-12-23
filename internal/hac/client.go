package hac

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/publicsuffix"
)

// ErrNoHAC means the aspect answers, but has no HAC web app (typical for api).
var ErrNoHAC = errors.New("no HAC")

// ErrIPFilter means the endpoint refuses our address. A filter may be closed for the VPN too, so one such aspect
// says nothing about the VPN.
var ErrIPFilter = errors.New("HTTP 403, closed by the IP filter of this aspect (the VPN is off or not on its list)")

// ErrNoConnection means the endpoint gives no HTTP answer at all: DNS, TCP or TLS fails.
var ErrNoConnection = errors.New("no connection")

// Client is an authenticated HAC HTTP client.
type Client struct {
	http    *http.Client
	baseURL string
	csrf    string
	Debug   bool
}

// routeTransport injects a ROUTE cookie into every request so that all traffic
// (login, CSRF refresh, script execution) is pinned to the same cluster node.
type routeTransport struct {
	base  http.RoundTripper
	route string // full cookie value, e.g. ".api-8477ccd75c-jwxwn"
}

func (t *routeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r2 := req.Clone(req.Context())
	r2.AddCookie(&http.Cookie{Name: "ROUTE", Value: t.route})
	return t.base.RoundTrip(r2)
}

// SetRoute pins all subsequent requests to a specific cluster node.
// The cookie value is set to ".<route>" as expected by the load balancer.
func (c *Client) SetRoute(route string) {
	c.http.Transport = &routeTransport{
		base:  c.http.Transport,
		route: "." + route,
	}
}

// NewClient creates a HAC client targeting the given base URL
// (e.g. "https://backoffice.xxx.com/hac").
func NewClient(baseURL string) (*Client, error) {
	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
		Proxy:           http.ProxyFromEnvironment,
	}
	httpClient := &http.Client{
		Transport: transport,
		Jar:       jar,
		Timeout:   300 * time.Second,
	}
	return &Client{
		http:    httpClient,
		baseURL: strings.TrimRight(baseURL, "/"),
	}, nil
}

// Login authenticates with HAC using Spring Security form login.
func (c *Client) Login(username, password string) error {
	// Fetch login page to obtain CSRF token.
	resp, err := c.http.Get(c.baseURL + "/login")
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoConnection, err)
	}
	defer resp.Body.Close()
	switch code := resp.StatusCode; {
	case code == http.StatusNotFound:
		return fmt.Errorf("%w at %s (HTTP 404)", ErrNoHAC, c.baseURL)
	case code == http.StatusForbidden:
		return fmt.Errorf("%s/login: %w", c.baseURL, ErrIPFilter)
	case code >= 400:
		return fmt.Errorf("%s/login: %s", c.baseURL, httpError(code))
	}

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return fmt.Errorf("parsing login page: %w", err)
	}

	csrf, _ := doc.Find("input[name='_csrf']").Attr("value")
	if csrf == "" {
		csrf, _ = doc.Find("meta[name='_csrf']").Attr("content")
	}
	// Some HAC setups use CookieCsrfTokenRepository: token arrives as XSRF-TOKEN cookie.
	if csrf == "" {
		csrf = c.cookie("XSRF-TOKEN")
	}
	if c.Debug {
		fmt.Fprintf(os.Stderr, "[DEBUG] HAC login CSRF: %q\n", csrf)
	}

	form := url.Values{}
	form.Set("j_username", username)
	form.Set("j_password", password)
	if csrf != "" {
		form.Set("_csrf", csrf)
	}

	req, err := http.NewRequest(http.MethodPost, c.baseURL+"/j_spring_security_check", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if csrf != "" {
		req.Header.Set("X-CSRF-TOKEN", csrf)
		req.Header.Set("X-XSRF-TOKEN", csrf)
	}

	loginResp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("login POST: %w", err)
	}
	defer loginResp.Body.Close()
	io.Copy(io.Discard, loginResp.Body) //nolint:errcheck

	// Spring Security redirects to /login?error on bad credentials.
	if strings.Contains(loginResp.Request.URL.RawQuery, "error") {
		return fmt.Errorf("HAC authentication failed: invalid credentials")
	}

	return c.refreshCSRF()
}

// refreshCSRF fetches the HAC home page and updates the stored CSRF token.
// It checks both the HTML (session-based) and the XSRF-TOKEN cookie
// (CookieCsrfTokenRepository).
func (c *Client) refreshCSRF() error {
	resp, err := c.http.Get(c.baseURL + "/")
	if err != nil {
		return fmt.Errorf("refreshing CSRF: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return err
	}

	// Still being served the login form means the session was not established
	// (e.g. wrong HAC path, so the POST missed the Spring Security filter).
	if doc.Find("input[name='j_password']").Length() > 0 {
		return fmt.Errorf("HAC authentication failed: login page returned after login (check HAC URL %s)", c.baseURL)
	}

	csrf, _ := doc.Find("meta[name='_csrf']").Attr("content")
	if csrf == "" {
		csrf, _ = doc.Find("input[name='_csrf']").Attr("value")
	}
	// Fall back to cookie-based CSRF (Spring CookieCsrfTokenRepository).
	if csrf == "" {
		csrf = c.cookie("XSRF-TOKEN")
	}
	c.csrf = csrf

	if c.Debug {
		fmt.Fprintf(os.Stderr, "[DEBUG] HAC CSRF (post-login): %q\n", csrf)
	}
	return nil
}

// cookie returns the value of a cookie from the jar, or "".
func (c *Client) cookie(name string) string {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return ""
	}
	for _, cookie := range c.http.Jar.Cookies(u) {
		if cookie.Name == name {
			return cookie.Value
		}
	}
	return ""
}

// post sends a form (nil = empty body) to a HAC endpoint and returns the response body. Anything but success
// is an error without the HTML of the page: a status outside 2xx, or the login page, which HAC sends with
// status 200 instead of doing the request when there is no session.
func (c *Client) post(path string, form url.Values) ([]byte, error) {
	var reqBody io.Reader
	if form != nil {
		if c.csrf != "" {
			form.Set("_csrf", c.csrf)
		}
		reqBody = strings.NewReader(form.Encode())
	}
	if c.Debug {
		c.debugRequest(path, form)
	}

	req, err := http.NewRequest(http.MethodPost, c.baseURL+path, reqBody)
	if err != nil {
		return nil, err
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
		req.Header.Set("Accept", "application/json")
	}
	req.Header.Set("X-Requested-With", "XMLHttpRequest") // as HAC's own pages do
	if c.csrf != "" {
		// Support both session-based (X-CSRF-TOKEN) and cookie-based (X-XSRF-TOKEN) CSRF.
		req.Header.Set("X-CSRF-TOKEN", c.csrf)
		req.Header.Set("X-XSRF-TOKEN", c.csrf)
	}

	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("HAC request: %w", err)
	}
	defer resp.Body.Close()
	elapsed := time.Since(start)
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading HAC response: %w", err)
	}
	contentType := resp.Header.Get("Content-Type")
	if c.Debug {
		fmt.Fprintf(os.Stderr, "[DEBUG] HTTP %d, Content-Type: %s, wall-clock: %s\nresponse: %s\n",
			resp.StatusCode, contentType, elapsed.Round(time.Millisecond), snippet(body, 4096))
	}

	switch code := resp.StatusCode; {
	case code == http.StatusForbidden:
		return nil, fmt.Errorf("HAC %s: HTTP 403, this HAC user may not use it or the session expired", path)
	case code < 200 || code > 299:
		msg := httpError(code)
		if !strings.HasPrefix(contentType, "text/html") {
			msg += ": " + snippet(body, 300)
		}
		return nil, fmt.Errorf("HAC %s: %s", path, msg)
	case strings.Contains(resp.Request.URL.Path, "/login"): // Tomcat may add ;jsessionid=...
		return nil, fmt.Errorf("HAC %s: got the login page (no valid session), nothing was executed", path)
	}
	return body, nil
}

// postJSON is post for the consoles: their JSON answer is decoded into out.
func (c *Client) postJSON(path string, form url.Values, out any) error {
	body, err := c.post(path, form)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("HAC %s: the answer is not JSON: %w", path, err)
	}
	return nil
}

// httpError names an HTTP error status and, where it is typical for CCv2, its usual cause.
func httpError(code int) string {
	if code == http.StatusServiceUnavailable {
		return "HTTP 503, no pod is ready (starting or redeploying) or maintenance mode"
	}
	return fmt.Sprintf("HTTP %d %s", code, http.StatusText(code))
}

func snippet(body []byte, maxLen int) string {
	body = bytes.TrimSpace(body)
	if len(body) > maxLen {
		return string(body[:maxLen]) + "...(truncated)"
	}
	return string(body)
}

func (c *Client) debugRequest(path string, form url.Values) {
	fmt.Fprintf(os.Stderr, "\n[DEBUG] POST %s%s\n", c.baseURL, path)
	for key, vals := range form {
		v := vals[0]
		switch key {
		case "_csrf", "val": // val: a property value can be a secret
			v = "***"
		case "script":
			v = fmt.Sprintf("(%d bytes)", len(v))
		}
		fmt.Fprintf(os.Stderr, "  %s=%s\n", key, v)
	}
}
