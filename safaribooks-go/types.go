package main

import (
	"io"
	"sync/atomic"
	"time"
)

const (
	baseHost       = "learning.oreilly.com"
	defaultBaseURL = "https://" + baseHost
	profilePath    = "/profile/"

	userAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) " +
		"Chrome/155.0.0.0 Safari/537.36"
)

// Config holds everything the downloader needs. Paths in it are absolute.
type Config struct {
	HomeDir     string
	CookiesPath string
	BaseURL     string
	Kindle      bool
	PreserveLog bool
	Workers     int
	Timeout     time.Duration
	Stdout      io.Writer
	Stderr      io.Writer

	// Rate limits outbound HTTP requests per second across all workers. Zero
	// disables pacing (used by tests and library callers).
	Rate float64
	// Retries, RetryBase and Cooldown tune transient-error handling. Zero
	// values select the defaults in newClient.
	Retries   int
	RetryBase time.Duration
	Cooldown  time.Duration

	// Console and Progress are optional. runCLI shares one Console across all
	// books so the logo and live progress bars are global to the run.
	Console  *Console
	Progress *ProgressSlot

	// Auth is optional. A CLI run shares it across books so a verified
	// session does not have to be checked again for every download.
	Auth *AuthState
}

// AuthState records whether the session has already been verified during the
// current run. Cookies themselves are persisted separately in cookies.json.
type AuthState struct {
	authenticated atomic.Bool
}

func (a *AuthState) Authenticated() bool {
	return a.authenticated.Load()
}

func (a *AuthState) MarkAuthenticated() {
	a.authenticated.Store(true)
}

func (c Config) workers() int {
	if c.Workers > 0 {
		return c.Workers
	}
	n := defaultWorkers()
	if n < 1 {
		return 1
	}
	return n
}

// Name is the shape used by authors, publishers and subjects in the API.
type Name struct {
	Name string
}

// BookInfo is the normalized book metadata used to build the EPUB.
type BookInfo struct {
	Title       string
	Authors     []Name
	Identifier  string
	ISBN        string
	Publishers  []Name
	Rights      string
	Description string
	Issued      string
	WebURL      string
	Subjects    []Name
	Language    string
	Cover       string
}

// Chapter is one spine entry enriched with the chapter-details response.
type Chapter struct {
	Filename     string
	Title        string
	ContentURL   string
	AssetBaseURL string
	Images       []string
	Stylesheets  []string
	SiteStyles   []string
}

// pageResult is the parsed, rewritten content of one chapter.
type pageResult struct {
	ContentXHTML []byte
	CSSRefs      []string
	InlineStyles []string
	CoverSrc     string
	IsCover      bool
}

// chapterResult couples a chapter with the optional parse result. A nil
// Page means the chapter already existed on disk and was skipped.
type chapterResult struct {
	Chapter Chapter
	Page    *pageResult
}
