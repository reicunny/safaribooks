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
	"sync/atomic"
	"testing"
)

// TestRunBookCoverChapter exercises a book whose spine contains a real cover
// page. The API lists it after a chapter; the downloader must move it first,
// use it for the OPF cover, and never fetch the synthetic fallback cover.
func TestRunBookCoverChapter(t *testing.T) {
	const bookID = "456"
	filesBase := "/api/v2/epubs/urn:orm:book:" + bookID + "/files"

	coverHTML := `<html><body><div id="sbo-rt-content">` +
		`<img id="cover-image" src="assets/cover.jpg"></div></body></html>`
	ch1HTML := `<html><body><div id="sbo-rt-content"><h1>Chapter 1</h1></div></body></html>`

	var defaultCoverHits atomic.Int64

	mux := http.NewServeMux()
	mux.HandleFunc("/profile/", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"user_type":"Member"}`)
	})
	mux.HandleFunc("/api/v2/epubs/urn:orm:book:"+bookID+"/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"title":            "Cover Book",
			"identifier":       bookID,
			"isbn":             "9780000000456",
			"publication_date": "2026-02-02",
			"descriptions":     map[string]any{"text/plain": "cover test"},
		})
	})
	mux.HandleFunc("/api/v2/metadata/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"results": []any{map[string]any{
				"talent": map[string]any{"contributors": []any{
					map[string]any{"name": "Author"},
				}},
				"web_url": "/library/view/-/" + bookID + "/",
			}},
		})
	})
	mux.HandleFunc("/api/v2/epubs/urn:orm:book:"+bookID+"/spine/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"results": []any{
				map[string]any{
					"ourn":         "urn:orm:book:456:chapter:Text%2fch1.html",
					"reference_id": "456-/Text/ch1.html",
					"title":        "Chapter 1",
				},
				map[string]any{
					"ourn":         "urn:orm:book:456:chapter:Text%2fcover.html",
					"reference_id": "456-/Text/cover.html",
					"title":        "Cover",
				},
			},
			"next": nil,
		})
	})
	mux.HandleFunc("/api/v2/epub-chapters/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"results": []any{
				map[string]any{
					"ourn":        "urn:orm:book:456:chapter:Text%2fch1.html",
					"content_url": filesBase + "/Text/ch1.html",
				},
				map[string]any{
					"ourn":        "urn:orm:book:456:chapter:Text%2fcover.html",
					"content_url": filesBase + "/Text/cover.html",
					"related_assets": map[string]any{
						"images": []any{"assets/cover.jpg"},
					},
				},
			},
			"next": nil,
		})
	})
	mux.HandleFunc("/api/v2/epubs/urn:orm:book:"+bookID+"/table-of-contents/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"results": []any{map[string]any{
				"depth":        1,
				"reference_id": "456-/Text/ch1.html",
				"title":        "Chapter 1",
				"children":     []any{},
			}},
		})
	})
	mux.HandleFunc(filesBase+"/Text/cover.html", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, coverHTML)
	})
	mux.HandleFunc(filesBase+"/Text/ch1.html", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, ch1HTML)
	})
	mux.HandleFunc(filesBase+"/assets/cover.jpg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("JPGDATA"))
	})
	mux.HandleFunc(filesBase+"/assets/cover.png", func(w http.ResponseWriter, r *http.Request) {
		defaultCoverHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("DEFAULT"))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	home := t.TempDir()
	cookiesPath := filepath.Join(home, "cookies.json")
	if err := os.WriteFile(cookiesPath, []byte(`{"orm-jwt":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := Config{
		HomeDir:     home,
		CookiesPath: cookiesPath,
		BaseURL:     server.URL,
		Workers:     4,
		Stdout:      io.Discard,
		Stderr:      io.Discard,
	}
	if err := RunBook(context.Background(), cfg, bookID); err != nil {
		t.Fatalf("RunBook: %v", err)
	}
	if got := defaultCoverHits.Load(); got != 0 {
		t.Fatalf("default cover fetched %d times for a real cover", got)
	}

	bookPath := filepath.Join(home, "Books", "Cover Book (456)")
	coverPage, err := os.ReadFile(filepath.Join(bookPath, "OEBPS", "cover.xhtml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(coverPage), `<div id="Cover"><img src="Images/cover.jpg"/></div>`) {
		t.Fatalf("unexpected cover page:\n%s", coverPage)
	}
	if strings.Contains(string(coverPage), "Chapter 1") {
		t.Fatalf("cover page contains chapter content:\n%s", coverPage)
	}
	for _, missing := range []string{"OEBPS/default_cover.xhtml", "OEBPS/Images/default_cover.png"} {
		if _, err := os.Stat(filepath.Join(bookPath, missing)); !os.IsNotExist(err) {
			t.Fatalf("%s should not exist, stat err: %v", missing, err)
		}
	}
	if _, err := os.Stat(filepath.Join(bookPath, "OEBPS", "Images", "cover.jpg")); err != nil {
		t.Fatalf("cover image missing: %v", err)
	}

	opf, err := os.ReadFile(filepath.Join(bookPath, "OEBPS", "content.opf"))
	if err != nil {
		t.Fatal(err)
	}
	opfText := string(opf)
	for _, check := range []string{
		`<meta name="cover" content="Images/cover.jpg"/>`,
		`<item id="cover" href="cover.xhtml" media-type="application/xhtml+xml" />`,
		"<spine toc=\"ncx\">\n<itemref idref=\"cover\"/>",
	} {
		if !strings.Contains(opfText, check) {
			t.Fatalf("content.opf missing %q:\n%s", check, opfText)
		}
	}
	if got := strings.Count(opfText, `<item id="cover"`); got != 1 {
		t.Fatalf("cover manifest item appears %d times:\n%s", got, opfText)
	}
}
