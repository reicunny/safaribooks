package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoadChapterRawUsesCache(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "<html>network</html>")
	}))
	defer server.Close()

	client := newRetryTestClient(t, Config{BaseURL: server.URL})
	cachePath := filepath.Join(t.TempDir(), "ch1.xhtml")
	if err := os.WriteFile(cachePath, []byte("<html>cached</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	ch := Chapter{Filename: "ch1.html", Title: "Chapter 1", ContentURL: server.URL + "/ch1.html"}

	raw, cached, err := loadChapterRaw(context.Background(), client, client.display, ch, cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if !cached {
		t.Fatal("expected a cache hit")
	}
	if string(raw) != "<html>cached</html>" {
		t.Fatalf("raw = %q", raw)
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("server hits = %d, want 0", got)
	}
}

func TestLoadChapterRawFetchesAndCanBeCached(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "<html>network</html>")
	}))
	defer server.Close()

	client := newRetryTestClient(t, Config{BaseURL: server.URL, RetryBase: time.Millisecond, Cooldown: time.Millisecond})
	cachePath := filepath.Join(t.TempDir(), "ch1.xhtml")
	ch := Chapter{Filename: "ch1.html", Title: "Chapter 1", ContentURL: server.URL + "/ch1.html"}

	raw, cached, err := loadChapterRaw(context.Background(), client, client.display, ch, cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if cached {
		t.Fatal("expected a network fetch")
	}
	if string(raw) != "<html>network</html>" {
		t.Fatalf("raw = %q", raw)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("server hits = %d, want 1", got)
	}

	if err := writeFileAtomic(cachePath, raw); err != nil {
		t.Fatal(err)
	}
	if _, cached, err = loadChapterRaw(context.Background(), client, client.display, ch, cachePath); err != nil {
		t.Fatal(err)
	}
	if !cached {
		t.Fatal("expected the second call to use the cache")
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("server hits after cache write = %d, want 1", got)
	}
}
