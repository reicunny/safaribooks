package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	acceptDefault = "application/json, text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,image/apng,*/*;q=0.8"
	acceptJSON    = "application/json"
)

type trackingJar struct {
	mu     sync.Mutex
	jar    *cookiejar.Jar
	values map[string]string
}

func newTrackingJar() (*trackingJar, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &trackingJar{jar: jar, values: make(map[string]string)}, nil
}

func (j *trackingJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	j.jar.SetCookies(u, cookies)
	j.mu.Lock()
	defer j.mu.Unlock()
	now := time.Now()
	for _, c := range cookies {
		if c.MaxAge < 0 || (!c.Expires.IsZero() && c.Expires.Before(now)) {
			delete(j.values, c.Name)
			continue
		}
		j.values[c.Name] = c.Value
	}
}

func (j *trackingJar) Cookies(u *url.URL) []*http.Cookie {
	return j.jar.Cookies(u)
}

func (j *trackingJar) snapshot() map[string]string {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make(map[string]string, len(j.values))
	for k, v := range j.values {
		out[k] = v
	}
	return out
}

func (j *trackingJar) setInitial(u *url.URL, cookies map[string]string, domain string) {
	list := make([]*http.Cookie, 0, len(cookies))
	for name, value := range cookies {
		list = append(list, &http.Cookie{Name: name, Value: value, Path: "/", Domain: domain})
	}
	j.SetCookies(u, list)
}

type Client struct {
	http        *http.Client
	base        *url.URL
	baseStr     string
	jar         *trackingJar
	display     *Display
	cookiesPath string
}

func newClient(cfg Config, d *Display, cookies map[string]string) (*Client, error) {
	baseStr := cfg.BaseURL
	if baseStr == "" {
		baseStr = defaultBaseURL
	}
	baseStr = strings.TrimRight(baseStr, "/")
	base, err := url.Parse(baseStr)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("invalid base URL `%s`", baseStr)
	}

	jar, err := newTrackingJar()
	if err != nil {
		return nil, err
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = 256
	transport.MaxIdleConnsPerHost = 64
	transport.MaxConnsPerHost = 0
	transport.IdleConnTimeout = 90 * time.Second
	transport.ForceAttemptHTTP2 = true
	transport.DisableCompression = false

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}

	c := &Client{
		http: &http.Client{
			Transport: transport,
			Timeout:   timeout,
			Jar:       jar,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		base:        base,
		baseStr:     baseStr,
		jar:         jar,
		display:     d,
		cookiesPath: cfg.CookiesPath,
	}

	// O'Reilly session cookies are set on .oreilly.com. Set them as a domain
	// cookie there so redirects between subdomains keep working; for any
	// other base URL (tests, self-hosted proxies) use a host-only cookie.
	cookieURL := &url.URL{Scheme: base.Scheme, Host: base.Host, Path: "/"}
	domain := ""
	if strings.HasSuffix(strings.ToLower(base.Hostname()), "oreilly.com") {
		domain = ".oreilly.com"
		cookieURL.Host = baseHost
		cookieURL.Scheme = "https"
	}
	jar.setInitial(cookieURL, cookies, domain)

	return c, nil
}

func (c *Client) Close() {
	c.http.CloseIdleConnections()
}

func (c *Client) Cookies() map[string]string {
	return c.jar.snapshot()
}

func (c *Client) resolve(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.IsAbs() || u.Host != "" {
		return u.String(), nil
	}
	return c.base.ResolveReference(u).String(), nil
}

// Get performs a GET and follows redirects manually, matching the original's
// allow_redirects=False + recursive follow behavior.
func (c *Client) Get(ctx context.Context, rawURL, accept string, performRedirect bool) (*http.Response, error) {
	target, err := c.resolve(rawURL)
	if err != nil {
		return nil, err
	}
	if accept == "" {
		accept = acceptDefault
	}

	for redirects := 0; ; redirects++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, err
		}
		setDefaultHeaders(req, accept)

		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		c.record(req, resp, "")

		if performRedirect && isRedirect(resp.StatusCode) {
			loc := resp.Header.Get("Location")
			if loc == "" {
				return resp, nil
			}
			if redirects >= 20 {
				_ = resp.Body.Close()
				return nil, fmt.Errorf("too many redirects")
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()

			next, err := req.URL.Parse(loc)
			if err != nil {
				return nil, err
			}
			target = next.String()
			continue
		}
		return resp, nil
	}
}

func setDefaultHeaders(req *http.Request, accept string) {
	req.Header.Set("Accept", accept)
	req.Header.Set("Referer", defaultBaseURL+"/")
	req.Header.Set("Upgrade-Insecure-Requests", "1")
	req.Header.Set("sec-ch-ua", `"Google Chrome";v="155", "Chromium";v="155", "Not(A:Brand";v="24"`)
	req.Header.Set("sec-ch-ua-mobile", "?0")
	req.Header.Set("sec-ch-ua-platform", `"Linux"`)
	req.Header.Set("User-Agent", userAgent)
}

func isRedirect(status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}

func (c *Client) record(req *http.Request, resp *http.Response, body string) {
	var headers strings.Builder
	for k, values := range resp.Header {
		for _, v := range values {
			fmt.Fprintf(&headers, "\t%s: %s\n", k, v)
		}
	}
	c.display.SetLastRequest(RequestRecord{
		URL:     req.URL.String(),
		Others:  req.Header.Get("Accept"),
		Status:  resp.StatusCode,
		Headers: headers.String(),
		Body:    body,
	})
}

func (c *Client) GetJSON(ctx context.Context, rawURL, what string) (any, error) {
	payload, status, body, err := c.getPayload(ctx, rawURL, acceptJSON)
	if err != nil {
		return nil, c.display.Fatal("API: unable to retrieve " + what + ".")
	}
	_ = body
	if status != http.StatusOK {
		obj := any(map[string]any{"detail": fmt.Sprintf("HTTP %d", status)})
		if payload != nil {
			obj = payload
		}
		return nil, c.display.Fatal(c.apiError(obj))
	}
	if payload == nil {
		c.display.Errorf("unable to decode JSON")
		return nil, c.display.Fatal("API: unable to parse " + what + " response.")
	}
	return payload, nil
}

// GetJSONRaw is used by the TOC endpoint, which inspects the response even
// on non-200 statuses the same way the Python code does.
func (c *Client) GetJSONRaw(ctx context.Context, rawURL string) (any, int, error) {
	payload, status, _, err := c.getPayload(ctx, rawURL, acceptJSON)
	return payload, status, err
}

func (c *Client) getPayload(ctx context.Context, rawURL, accept string) (any, int, string, error) {
	resp, err := c.Get(ctx, rawURL, accept, true)
	if err != nil {
		return nil, 0, "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 128<<20))
	if err != nil {
		return nil, resp.StatusCode, "", err
	}
	body := string(raw)
	preview := body
	if len(preview) > 4096 {
		preview = preview[:4096]
	}
	c.display.SetLastRequest(RequestRecord{
		URL:     resp.Request.URL.String(),
		Status:  resp.StatusCode,
		Headers: headersString(resp.Header),
		Body:    preview,
	})

	var payload any
	if err := decodeJSONValue(body, &payload); err != nil {
		return nil, resp.StatusCode, body, nil
	}
	return payload, resp.StatusCode, body, nil
}

func headersString(h http.Header) string {
	var b strings.Builder
	for k, values := range h {
		for _, v := range values {
			fmt.Fprintf(&b, "\t%s: %s\n", k, v)
		}
	}
	return b.String()
}

// DownloadFile streams a URL into path atomically.
func (c *Client) DownloadFile(ctx context.Context, rawURL, path string) error {
	resp, err := c.Get(ctx, rawURL, "", true)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		preview, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		c.display.SetLastRequest(RequestRecord{
			URL:     resp.Request.URL.String(),
			Status:  resp.StatusCode,
			Headers: headersString(resp.Header),
			Body:    string(preview),
		})
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".safaribooks-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		_ = tmp.Close()
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()

	buf := copyBufPool.Get().(*[]byte)
	defer copyBufPool.Put(buf)

	n, err := io.CopyBuffer(tmp, resp.Body, *buf)
	if err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	_ = os.Remove(path)
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	ok = true

	c.display.SetLastRequest(RequestRecord{
		URL:     resp.Request.URL.String(),
		Status:  resp.StatusCode,
		Headers: headersString(resp.Header),
		Body:    strconv.FormatInt(n, 10) + " bytes streamed",
	})
	return nil
}
