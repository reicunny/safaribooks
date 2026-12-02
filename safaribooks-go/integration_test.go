package main

import (
	"archive/zip"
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

func TestRunBookIntegration(t *testing.T) {
	const bookID = "123"
	filesBase := "/api/v2/epubs/urn:orm:book:" + bookID + "/files"

	titleHTML := `<html><head><link rel="stylesheet" href="` + filesBase + `/styles/extra.css"></head>` +
		`<body><div id="sbo-rt-content"><h1>Title &amp; Page</h1><a href="ch1.html">go</a></div></body></html>`
	ch1HTML := `<html><body><div id="sbo-rt-content"><h1>Chapter 1</h1>` +
		`<img src="assets/fig.png"><svg><g><image xlink:href="assets/fig.png"/></g></svg></div></body></html>`

	var profileHits, defaultCoverHits, titleHits, ch1Hits, figHits, mainCSSHits, extraCSSHits atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/profile/", func(w http.ResponseWriter, r *http.Request) {
		profileHits.Add(1)
		http.SetCookie(w, &http.Cookie{Name: "orm-rt", Value: "updated", Path: "/"})
		io.WriteString(w, `{"user_type":"Member"}`)
	})
	mux.HandleFunc("/api/v2/epubs/urn:orm:book:"+bookID+"/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"title":            "Test Book",
			"identifier":       bookID,
			"isbn":             "9780000000001",
			"publication_date": "2026-01-01",
			"language":         "en",
			"descriptions":     map[string]any{"text/html": "<p>Book description</p>"},
		})
	})
	mux.HandleFunc("/api/v2/metadata/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"results": []any{map[string]any{
				"description": map[string]any{"text/html": "<p>Metadata description</p>"},
				"talent": map[string]any{"contributors": []any{
					map[string]any{"name": "Władysław Homenda"},
				}},
				"publishers": []any{map[string]any{"name": "Test Publisher"}},
				"topics":     []any{map[string]any{"name": "Testing"}},
				"web_url":    "/library/view/-/" + bookID + "/",
			}},
		})
	})
	mux.HandleFunc("/api/v2/epubs/urn:orm:book:"+bookID+"/spine/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"results": []any{
				map[string]any{
					"ourn":         "urn:orm:book:123:chapter:Text%2ftitlepage.html",
					"reference_id": "123-/Text/titlepage.html",
					"title":        "Title Page",
				},
				map[string]any{
					"ourn":         "urn:orm:book:123:chapter:Text%2fch1.html",
					"reference_id": "123-/Text/ch1.html",
					"title":        "Chapter 1",
				},
			},
			"next": nil,
		})
	})
	mux.HandleFunc("/api/v2/epub-chapters/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"results": []any{
				map[string]any{
					"ourn":        "urn:orm:book:123:chapter:Text%2ftitlepage.html",
					"content_url": filesBase + "/Text/titlepage.html",
					"related_assets": map[string]any{
						"images":      []any{"assets/fig.png"},
						"stylesheets": []any{filesBase + "/styles/main.css"},
					},
				},
				map[string]any{
					"ourn":        "urn:orm:book:123:chapter:Text%2fch1.html",
					"content_url": filesBase + "/Text/ch1.html",
					"related_assets": map[string]any{
						"images":      []any{"assets/fig.png"},
						"stylesheets": []any{filesBase + "/styles/main.css"},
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
				"reference_id": "123-/Text/ch1.html",
				"ourn":         "urn:orm:book:123:chapter:Text%2fch1.html",
				"fragment":     "",
				"title":        "Chapter 1",
				"children":     []any{},
			}},
		})
	})
	mux.HandleFunc(filesBase+"/Text/titlepage.html", func(w http.ResponseWriter, r *http.Request) {
		titleHits.Add(1)
		io.WriteString(w, titleHTML)
	})
	mux.HandleFunc(filesBase+"/Text/ch1.html", func(w http.ResponseWriter, r *http.Request) {
		ch1Hits.Add(1)
		io.WriteString(w, ch1HTML)
	})
	mux.HandleFunc(filesBase+"/assets/cover.png", func(w http.ResponseWriter, r *http.Request) {
		defaultCoverHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("PNGDATA"))
	})
	mux.HandleFunc(filesBase+"/assets/fig.png", func(w http.ResponseWriter, r *http.Request) {
		figHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("FIGDATA"))
	})
	mux.HandleFunc(filesBase+"/styles/main.css", func(w http.ResponseWriter, r *http.Request) {
		mainCSSHits.Add(1)
		io.WriteString(w, "body{color:black}")
	})
	mux.HandleFunc(filesBase+"/styles/extra.css", func(w http.ResponseWriter, r *http.Request) {
		extraCSSHits.Add(1)
		io.WriteString(w, "p{color:blue}")
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	home := t.TempDir()
	cookiesPath := filepath.Join(home, "cookies.json")
	cookies, _ := json.Marshal(map[string]string{"orm-jwt": "initial"})
	if err := os.WriteFile(cookiesPath, cookies, 0o644); err != nil {
		t.Fatal(err)
	}

	auth := &AuthState{}
	cfg := Config{
		HomeDir:     home,
		CookiesPath: cookiesPath,
		BaseURL:     server.URL,
		Workers:     4,
		Stdout:      io.Discard,
		Stderr:      io.Discard,
		Auth:        auth,
	}
	if err := RunBook(context.Background(), cfg, bookID); err != nil {
		t.Fatalf("RunBook: %v", err)
	}
	if !auth.Authenticated() {
		t.Fatal("successful run did not mark the session authenticated")
	}

	bookPath := filepath.Join(home, "Books", "Test Book (123)")
	for _, rel := range []string{
		"mimetype",
		"META-INF/container.xml",
		"OEBPS/content.opf",
		"OEBPS/toc.ncx",
		"OEBPS/default_cover.xhtml",
		"OEBPS/titlepage.xhtml",
		"OEBPS/ch1.xhtml",
		"OEBPS/Styles/Style00.css",
		"OEBPS/Styles/Style01.css",
		"OEBPS/Images/fig.png",
		"OEBPS/Images/default_cover.png",
		"123.epub",
	} {
		if _, err := os.Stat(filepath.Join(bookPath, rel)); err != nil {
			t.Fatalf("missing %s: %v", rel, err)
		}
	}
	if defaultCoverHits.Load() != 1 {
		t.Fatalf("default cover hit %d times", defaultCoverHits.Load())
	}

	ch1, err := os.ReadFile(filepath.Join(bookPath, "OEBPS", "ch1.xhtml"))
	if err != nil {
		t.Fatal(err)
	}
	ch1Text := string(ch1)
	for _, check := range []string{
		"Chapter 1",
		`src="Images/fig.png"`,
		`href="Styles/Style00.css"`,
	} {
		if !strings.Contains(ch1Text, check) {
			t.Fatalf("ch1.xhtml missing %q:\n%s", check, ch1Text)
		}
	}

	title, err := os.ReadFile(filepath.Join(bookPath, "OEBPS", "titlepage.xhtml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []string{
		"Title &amp; Page",
		`href="ch1.xhtml"`,
		`href="Styles/Style01.css"`,
	} {
		if !strings.Contains(string(title), check) {
			t.Fatalf("titlepage.xhtml missing %q:\n%s", check, title)
		}
	}

	opf, _ := os.ReadFile(filepath.Join(bookPath, "OEBPS", "content.opf"))
	for _, check := range []string{
		"<dc:title>Test Book</dc:title>",
		"Władysław Homenda",
		"<dc:publisher>Test Publisher</dc:publisher>",
		`<meta name="cover" content="Images/default_cover.png"/>`,
		`<item id="default_cover" href="default_cover.xhtml" media-type="application/xhtml+xml" />`,
		`<item id="img_default_cover" href="Images/default_cover.png" media-type="image/png" />`,
	} {
		if !strings.Contains(string(opf), check) {
			t.Fatalf("content.opf missing %q:\n%s", check, opf)
		}
	}

	toc, _ := os.ReadFile(filepath.Join(bookPath, "OEBPS", "toc.ncx"))
	if !strings.Contains(string(toc), `<content src="ch1.xhtml"/>`) {
		t.Fatalf("toc.ncx missing chapter: %s", toc)
	}

	// Cookie updates must be persisted.
	saved, err := loadCookiesFile(cookiesPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved["orm-jwt"] != "initial" || saved["orm-rt"] != "updated" {
		t.Fatalf("cookies not saved correctly: %#v", saved)
	}

	// The log is removed after a clean run.
	if _, err := os.Stat(filepath.Join(home, "info_123.log")); !os.IsNotExist(err) {
		t.Fatalf("log file should have been removed, stat err: %v", err)
	}

	// The EPUB must be readable and contain the first stored mimetype entry.
	zr, err := zip.OpenReader(filepath.Join(bookPath, "123.epub"))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, f := range zr.File {
		found[f.Name] = true
	}
	for _, name := range []string{"mimetype", "OEBPS/ch1.xhtml", "OEBPS/Images/fig.png"} {
		if !found[name] {
			t.Fatalf("EPUB missing %s: %#v", name, found)
		}
	}
	if err := zr.Close(); err != nil {
		t.Fatal(err)
	}

	// A second run must resume: existing chapter/CSS/image files are skipped
	// and only the default cover (re)download happens.
	beforeTitle := titleHits.Load()
	beforeCh1 := ch1Hits.Load()
	beforeFig := figHits.Load()
	beforeMain := mainCSSHits.Load()
	beforeExtra := extraCSSHits.Load()
	if err := RunBook(context.Background(), cfg, bookID); err != nil {
		t.Fatalf("second RunBook: %v", err)
	}
	if got := profileHits.Load(); got != 1 {
		t.Fatalf("profile checked %d times, want 1 (session reused)", got)
	}
	if got := titleHits.Load(); got != beforeTitle {
		t.Fatalf("title page re-fetched on resume: %d -> %d", beforeTitle, got)
	}
	if got := ch1Hits.Load(); got != beforeCh1 {
		t.Fatalf("chapter re-fetched on resume: %d -> %d", beforeCh1, got)
	}
	if got := figHits.Load(); got != beforeFig {
		t.Fatalf("image re-fetched on resume: %d -> %d", beforeFig, got)
	}
	if got := mainCSSHits.Load(); got != beforeMain {
		t.Fatalf("CSS re-fetched on resume: %d -> %d", beforeMain, got)
	}
	if got := extraCSSHits.Load(); got != beforeExtra {
		t.Fatalf("page CSS re-fetched on resume: %d -> %d", beforeExtra, got)
	}
	if got := defaultCoverHits.Load(); got != 2 {
		t.Fatalf("default cover hits = %d, want 2", got)
	}
	if _, err := os.Stat(filepath.Join(bookPath, "123.epub")); err != nil {
		t.Fatalf("resumed EPUB missing: %v", err)
	}
}
