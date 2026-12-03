package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const akamai403Body = `<HTML><HEAD>
<TITLE>Access Denied</TITLE>
</HEAD><BODY>
<H1>Access Denied</H1>
You don't have permission to access this server.
<P>https&#58;&#47;&#47;errors&#46;edgesuite&#46;net&#47;reference</P>
</BODY>
</HTML>`

func newRetryTestClient(t *testing.T, cfg Config) *Client {
	t.Helper()
	if cfg.Retries == 0 {
		cfg.Retries = 2
	}
	if cfg.RetryBase == 0 {
		cfg.RetryBase = 5 * time.Millisecond
	}
	if cfg.Cooldown == 0 {
		cfg.Cooldown = 5 * time.Millisecond
	}
	d := newTestDisplay(t)
	c, err := newClient(cfg, d, map[string]string{"orm-jwt": "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestClientRetriesAkamai403(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) <= 2 {
			w.Header().Set("Server", "AkamaiGHost")
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, akamai403Body)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()

	client := newRetryTestClient(t, Config{BaseURL: server.URL})
	resp, err := client.Get(context.Background(), server.URL+"/chapter.xhtml", acceptDefault, false)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("got status %d body %q", resp.StatusCode, body)
	}
	if got := hits.Load(); got != 3 {
		t.Fatalf("server hits = %d, want 3", got)
	}
}

func TestClientDoesNotRetryApplication403(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"detail":"forbidden"}`)
	}))
	defer server.Close()

	client := newRetryTestClient(t, Config{BaseURL: server.URL})
	resp, err := client.Get(context.Background(), server.URL+"/api", acceptJSON, false)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusForbidden || string(body) != `{"detail":"forbidden"}` {
		t.Fatalf("got status %d body %q", resp.StatusCode, body)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("server hits = %d, want 1", got)
	}
}

func TestClientRetriesServerError(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, "busy")
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()

	client := newRetryTestClient(t, Config{BaseURL: server.URL})
	resp, err := client.Get(context.Background(), server.URL+"/x", "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("got status %d body %q", resp.StatusCode, body)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("server hits = %d, want 2", got)
	}
}

func TestClientGivesUpAfterAkamaiRetries(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Server", "AkamaiGHost")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, akamai403Body)
	}))
	defer server.Close()

	client := newRetryTestClient(t, Config{BaseURL: server.URL, Retries: 2})
	resp, err := client.Get(context.Background(), server.URL+"/chapter.xhtml", acceptDefault, false)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	if !isAkamaiHTML(string(body)) {
		t.Fatalf("body is missing the Akamai marker: %q", body)
	}
	if got := hits.Load(); got != 3 {
		t.Fatalf("server hits = %d, want 3 (initial + 2 retries)", got)
	}
}

func TestRequestPacerSpacesRequests(t *testing.T) {
	p := newRequestPacer(50) // 20ms nominal, 15ms minimum with jitter
	if p == nil {
		t.Fatal("pacer is nil")
	}
	start := time.Now()
	for i := 0; i < 3; i++ {
		if err := p.wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	// The first request is immediate; the next two wait at least 15ms each.
	if elapsed := time.Since(start); elapsed < 25*time.Millisecond {
		t.Fatalf("three paced requests took %s, want at least 25ms", elapsed)
	}
}
