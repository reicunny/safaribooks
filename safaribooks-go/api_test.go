package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestDisplay(t *testing.T) *Display {
	t.Helper()
	d, err := newDisplay(filepath.Join(t.TempDir(), "info_test.log"), io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

func newTestClient(t *testing.T, baseURL string) (*Client, *Display) {
	t.Helper()
	d := newTestDisplay(t)
	cfg := Config{BaseURL: baseURL, CookiesPath: filepath.Join(t.TempDir(), "cookies.json")}
	c, err := newClient(cfg, d, map[string]string{"orm-jwt": "x"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c, d
}

func TestFetchPaginatedFollowsRelativeNext(t *testing.T) {
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/spine/":
			pages++
			json.NewEncoder(w).Encode(map[string]any{
				"results": []any{map[string]any{"title": "one"}},
				"next":    "/spine/page2",
			})
		case "/spine/page2":
			pages++
			json.NewEncoder(w).Encode(map[string]any{
				"results": []any{map[string]any{"title": "two"}},
				"next":    nil,
			})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c, d := newTestClient(t, srv.URL)
	api := newAPI(c, d, "123")
	got, err := api.fetchPaginated(context.Background(), srv.URL+"/spine/", "book chapters")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0]["title"] != "one" || got[1]["title"] != "two" {
		t.Fatalf("unexpected pages: %#v", got)
	}
	if pages != 2 {
		t.Fatalf("fetched %d pages", pages)
	}
}

func TestAPIErrorBookNotFoundKeepsCookies(t *testing.T) {
	cookiesPath := filepath.Join(t.TempDir(), "cookies.json")
	if err := os.WriteFile(cookiesPath, []byte(`{"orm-jwt":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	d := newTestDisplay(t)
	c := &Client{display: d, cookiesPath: cookiesPath}
	msg := c.apiError(map[string]any{"detail": "Not found."})
	if !strings.Contains(msg, "book's not present in Safari Books Online") {
		t.Fatalf("unexpected message: %s", msg)
	}
	if _, err := os.Stat(cookiesPath); err != nil {
		t.Fatalf("cookies file should remain: %v", err)
	}
}

func TestAPIErrorExpiredSessionRemovesCookies(t *testing.T) {
	cookiesPath := filepath.Join(t.TempDir(), "cookies.json")
	if err := os.WriteFile(cookiesPath, []byte(`{"orm-jwt":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	d := newTestDisplay(t)
	c := &Client{display: d, cookiesPath: cookiesPath}
	msg := c.apiError(map[string]any{"detail": "Invalid token"})
	if !strings.Contains(msg, "Out-of-Session") || !strings.Contains(msg, "Invalid token") {
		t.Fatalf("unexpected message: %s", msg)
	}
	if _, err := os.Stat(cookiesPath); !os.IsNotExist(err) {
		t.Fatalf("cookies file should have been removed, stat err: %v", err)
	}
}

func TestAPIErrorHTTPStatusSuffix(t *testing.T) {
	c := &Client{cookiesPath: filepath.Join(t.TempDir(), "cookies.json")}
	msg := c.apiError(map[string]any{"detail": "HTTP 503"})
	if !strings.Contains(msg, "Out-of-Session (HTTP 503)") {
		t.Fatalf("unexpected message: %s", msg)
	}
}

func TestBookInfoDefaultsFromEPUBPayload(t *testing.T) {
	const bookID = "321"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v2/epubs/urn:orm:book:"+bookID+"/":
			json.NewEncoder(w).Encode(map[string]any{
				"title":        "Title Only",
				"descriptions": map[string]any{"text/plain": "plain desc"},
			})
		case r.URL.Path == "/api/v2/metadata/":
			json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
		case r.URL.Path == "/api/v1/talent/work/urn:orm:book:"+bookID:
			json.NewEncoder(w).Encode([]any{map[string]any{"name": "Talent Author"}})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c, d := newTestClient(t, srv.URL)
	api := newAPI(c, d, bookID)
	info, err := api.BookInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "Title Only" || info.ISBN != bookID || info.Identifier != bookID {
		t.Fatalf("unexpected defaults: %+v", info)
	}
	if len(info.Authors) != 1 || info.Authors[0].Name != "Talent Author" {
		t.Fatalf("talent fallback failed: %+v", info.Authors)
	}
	if len(info.Publishers) != 1 || info.Publishers[0].Name != "n/a" {
		t.Fatalf("publisher fallback failed: %+v", info.Publishers)
	}
	if info.Description != "plain desc" {
		t.Fatalf("description fallback failed: %q", info.Description)
	}
	if info.Cover == "" {
		t.Fatal("cover URL missing")
	}
}
