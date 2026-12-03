package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

var copyBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 64*1024)
		return &b
	},
}

// cdnBlockedError marks a request that ultimately failed because Akamai was
// rate-limiting the client. RunBook keeps downloaded files in that case.
type cdnBlockedError struct{ msg string }

func (e *cdnBlockedError) Error() string { return e.msg }

// RunBook downloads one book and writes its EPUB.
func RunBook(ctx context.Context, cfg Config, bookID string) error {
	if cfg.HomeDir == "" {
		if wd, err := os.Getwd(); err == nil {
			cfg.HomeDir = wd
		} else {
			cfg.HomeDir = "."
		}
	}
	if cfg.CookiesPath == "" {
		cfg.CookiesPath = filepath.Join(cfg.HomeDir, "cookies.json")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	if cfg.Stdout == nil {
		cfg.Stdout = os.Stdout
	}
	if cfg.Stderr == nil {
		cfg.Stderr = os.Stderr
	}
	console := cfg.Console
	if console == nil && cfg.Progress != nil {
		console = cfg.Progress.console
	}
	if console == nil {
		console = newConsole(cfg.Stdout, cfg.Stderr)
	}

	slot := cfg.Progress
	if slot == nil {
		slot = console.AddBook("", bookID)
	}

	logPath := filepath.Join(cfg.HomeDir, "info_"+safeFilename(htmlEscape(bookID))+".log")
	d, err := newDisplayWithConsole(logPath, cfg.Stdout, cfg.Stderr, console)
	if err != nil {
		slot.Finish(false)
		return fmt.Errorf("unable to open log file `%s`: %w", logPath, err)
	}
	d.slot = slot
	success := false
	defer func() {
		d.FinishProgress(success)
		d.Close()
		if success {
			d.removeLogIfClean(cfg.PreserveLog)
		}
	}()

	d.Intro()

	if _, err := os.Stat(cfg.CookiesPath); err != nil {
		return d.Fatal(fmt.Sprintf("Login: unable to find cookies file `%s`.\n"+
			"    Export it from your logged-in browser — see INSTRUCTIONS.md"+
			" (or run `python3 retrieve_cookies.py`).", cfg.CookiesPath))
	}
	cookies, err := loadCookiesFile(cfg.CookiesPath)
	if err != nil {
		return d.Fatal("Login: " + err.Error())
	}

	client, err := newClient(cfg, d, cookies)
	if err != nil {
		return d.Fatal("Login: " + err.Error())
	}
	defer client.Close()

	api := newAPI(client, d, bookID)
	if cfg.Auth == nil || !cfg.Auth.Authenticated() {
		if err := api.CheckLogin(ctx); err != nil {
			return err
		}
	}

	d.Info("Retrieving book info...", false)
	info, err := api.BookInfo(ctx)
	if err != nil {
		return err
	}
	d.SetBookTitle(info.Title)
	d.BookInfo(info)

	d.Info("Retrieving book chapters...", false)
	chapters, err := api.Chapters(ctx)
	if err != nil {
		return err
	}

	booksDir := filepath.Join(cfg.HomeDir, "Books")
	bookPath := filepath.Join(booksDir, cleanBookTitle(info.Title, bookID))
	if err := os.MkdirAll(bookPath, 0o755); err != nil {
		return d.Fatal(fmt.Sprintf("unable to create output directory `%s`: %v", bookPath, err))
	}
	d.SetOutputDir(bookPath)

	oebpsPath := filepath.Join(bookPath, "OEBPS")
	cssPath := filepath.Join(oebpsPath, "Styles")
	imagesPath := filepath.Join(oebpsPath, "Images")
	for _, dir := range []string{oebpsPath, cssPath, imagesPath} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return d.Fatal(fmt.Sprintf("unable to create directory `%s`: %v", dir, err))
		}
	}
	// Raw chapter HTML is cached until every page is written. Chapter pages
	// cannot be written as they arrive because their CSS indices are only
	// final after all chapters are parsed, so this cache is what makes a run
	// interrupted by a CDN block resume without re-downloading the book.
	chapterCacheDir := filepath.Join(bookPath, ".chapter-cache")

	workers := cfg.workers()
	d.Info(fmt.Sprintf("Downloading book contents... (%d chapters)", len(chapters)), true)
	d.StartPhase("chapters", len(chapters))

	imageURLs := collectImageURLs(chapters, bookID, client.baseStr)
	results := make([]chapterResult, len(chapters))
	var completed atomic.Int64
	chapterErr := forEachConcurrent(ctx, workers, len(chapters), func(ctx context.Context, i int) error {
		ch := chapters[i]
		results[i] = chapterResult{Chapter: ch}
		filename := chapterFile(ch.Filename)
		target := filepath.Join(oebpsPath, filename)
		if _, err := os.Stat(target); err == nil {
			d.Log("File already exists: " + filename)
			d.State(len(chapters), int(completed.Add(1)))
			return nil
		}

		cachePath := filepath.Join(chapterCacheDir, filename)
		raw, cached, err := loadChapterRaw(ctx, client, d, ch, cachePath)
		if err != nil {
			return err
		}
		page, parseErr := parseChapterPage(bytes.NewReader(raw), bookID, info.WebURL, chapterStylesheets(ch), i == 0)
		if parseErr != nil {
			if parseErr == errNoBookContent {
				return fmt.Errorf("Parser: book content's corrupted or not present: %s (%s)",
					ch.Filename, ch.Title)
			}
			return fmt.Errorf("Parser: error trying to parse HTML of this page: %s (%s): %v",
				ch.Filename, ch.Title, parseErr)
		}
		if !cached {
			if err := writeFileAtomic(cachePath, raw); err != nil {
				d.Log(fmt.Sprintf("Unable to cache chapter %s: %v", filename, err))
			}
		}
		results[i].Page = page
		d.State(len(chapters), int(completed.Add(1)))
		return nil
	})
	if chapterErr != nil {
		if _, ok := chapterErr.(*cdnBlockedError); ok {
			return d.FatalKeep(chapterErr.Error())
		}
		return d.Fatal(chapterErr.Error())
	}

	// Cover handling: the first parsed page wins; otherwise fetch the
	// default cover and synthesize a cover page like the original does.
	cover := ""
	if len(results) > 0 && results[0].Page != nil && results[0].Page.IsCover {
		cover = results[0].Page.CoverSrc
	} else if info.Cover != "" {
		coverName, coverErr := fetchDefaultCover(ctx, client, info.Cover, imagesPath)
		if coverErr != nil {
			d.Errorf(fmt.Sprintf("Error trying to retrieve the cover: %s", info.Cover))
		} else if coverName != "" {
			synthetic := fmt.Sprintf(`<div id="sbo-rt-content"><img src="Images/%s"></div>`, coverName)
			lastStyles := []string{}
			if len(chapters) > 0 {
				lastStyles = chapterStylesheets(chapters[len(chapters)-1])
			}
			page, parseErr := parseChapterPage(strings.NewReader(synthetic), bookID, info.WebURL, lastStyles, true)
			if parseErr != nil {
				d.Errorf("Parser: error trying to parse cover page: " + parseErr.Error())
			} else {
				// Python's default-cover parse reuses the last chapter's
				// stylesheets, which are already in the global CSS list. Drop
				// them here so prepending the cover cannot reorder StyleNN.
				page.CSSRefs = nil
				coverChapter := Chapter{Filename: "default_cover.xhtml", Title: "Cover"}
				chapters = append([]Chapter{coverChapter}, chapters...)
				results = append([]chapterResult{{Chapter: coverChapter, Page: page}}, results...)
				cover = page.CoverSrc
			}
		}
	}
	if cover == "" {
		d.Log("No cover found; continuing without default cover.")
	}

	// Assemble the global CSS order in chapter order (deterministic even
	// though parsing happens concurrently).
	cssList := uniqueStylesheets(results)
	cssIndex := make(map[string]int, len(cssList))
	for i, ref := range cssList {
		cssIndex[ref] = i
	}

	// Write all chapter pages now that stylesheet indices are known.
	pageErr := forEachConcurrent(ctx, workers, len(results), func(_ context.Context, i int) error {
		result := results[i]
		if result.Page == nil {
			return nil
		}
		filename := chapterFile(result.Chapter.Filename)
		pageCSS := pageCSS(result.Page.CSSRefs, cssIndex, result.Page.InlineStyles, result.Page.IsCover)
		if err := savePageHTML(bookPath, filename, pageCSS, result.Page.ContentXHTML, cfg.Kindle); err != nil {
			return err
		}
		d.Log("Created: " + filename)
		return nil
	})
	if pageErr != nil {
		return d.Fatal("Parser: unable to write chapter page: " + pageErr.Error())
	}
	// Every page is on disk, so the raw cache is no longer needed. If this run
	// is interrupted before this point, the cache lets the rerun skip network
	// requests for chapters that were already fetched.
	_ = os.RemoveAll(chapterCacheDir)

	d.Info(fmt.Sprintf("Downloading book CSSs... (%d files)", len(cssList)), true)
	d.StartPhase("styles", len(cssList))
	completed.Store(0)
	cssErr := forEachConcurrent(ctx, workers, len(cssList), func(ctx context.Context, i int) error {
		url := cssList[i]
		target := filepath.Join(cssPath, fmt.Sprintf("Style%02d.css", i))
		if _, err := os.Stat(target); err == nil {
			d.State(len(cssList), int(completed.Add(1)))
			return nil
		}
		if err := client.DownloadFile(ctx, url, target); err != nil {
			d.Errorf(fmt.Sprintf("Error trying to retrieve this CSS: %s\n    From: %s", target, url))
		}
		d.State(len(cssList), int(completed.Add(1)))
		return nil
	})
	if cssErr != nil {
		return d.Fatal("API: unable to download stylesheets: " + cssErr.Error())
	}

	// Group images by destination filename. The first URL wins, which is
	// what the sequential original effectively does on collisions.
	type imageJob struct {
		URL  string
		Name string
	}
	imageJobs := make([]imageJob, 0, len(imageURLs))
	seenImages := make(map[string]struct{})
	for _, url := range imageURLs {
		name := imageNameFromURL(url)
		if name == "" {
			d.Errorf("Error trying to retrieve this image (empty name): " + url)
			continue
		}
		if _, ok := seenImages[name]; ok {
			continue
		}
		seenImages[name] = struct{}{}
		imageJobs = append(imageJobs, imageJob{URL: url, Name: name})
	}

	d.Info(fmt.Sprintf("Downloading book images... (%d files)", len(imageJobs)), true)
	d.StartPhase("images", len(imageJobs))
	completed.Store(0)
	imageErr := forEachConcurrent(ctx, workers, len(imageJobs), func(ctx context.Context, i int) error {
		job := imageJobs[i]
		target := filepath.Join(imagesPath, job.Name)
		if _, err := os.Stat(target); err == nil {
			d.State(len(imageJobs), int(completed.Add(1)))
			return nil
		}
		if err := client.DownloadFile(ctx, job.URL, target); err != nil {
			d.Errorf(fmt.Sprintf("Error trying to retrieve this image: %s\n    From: %s", job.Name, job.URL))
		}
		d.State(len(imageJobs), int(completed.Add(1)))
		return nil
	})
	if imageErr != nil {
		return d.Fatal("API: unable to download images: " + imageErr.Error())
	}

	d.Info("Creating EPUB file...", true)
	d.StartPhase("epub", -1)

	imageNames := make([]string, 0, len(imageJobs))
	if entries, err := os.ReadDir(imagesPath); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				imageNames = append(imageNames, entry.Name())
			}
		}
	}
	cssCount := 0
	if entries, err := os.ReadDir(cssPath); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				cssCount++
			}
		}
	}
	opf := createContentOPF(info, chapters, cover, cssCount, imageNames)
	toc, err := api.TableOfContents(ctx, info)
	if err != nil {
		return err
	}

	if err := writeTextAtomic(filepath.Join(bookPath, "mimetype"), mimetypeContent); err != nil {
		return d.Fatal("unable to write mimetype: " + err.Error())
	}
	if err := writeTextAtomic(filepath.Join(bookPath, "META-INF", "container.xml"), containerXML); err != nil {
		return d.Fatal("unable to write container.xml: " + err.Error())
	}
	if err := writeTextAtomic(filepath.Join(oebpsPath, "content.opf"), opf); err != nil {
		return d.Fatal("unable to write content.opf: " + err.Error())
	}
	if err := writeTextAtomic(filepath.Join(oebpsPath, "toc.ncx"), toc); err != nil {
		return d.Fatal("unable to write toc.ncx: " + err.Error())
	}

	epubPath, err := writeEPUB(bookPath, bookID)
	if err != nil {
		return d.Fatal("unable to create EPUB: " + err.Error())
	}

	cookiesSaved := true
	if data, err := json.Marshal(client.Cookies()); err == nil {
		if err := writeFileAtomic(cfg.CookiesPath, data); err != nil {
			d.Errorf("unable to save cookies: " + err.Error())
			cookiesSaved = false
		}
	} else {
		cookiesSaved = false
	}

	d.FinishProgress(true)
	d.Done(epubPath)
	if cookiesSaved && cfg.Auth != nil {
		cfg.Auth.MarkAuthenticated()
	}
	success = true
	return nil
}

// loadChapterRaw returns a chapter's raw HTML, preferring cachePath so a run
// interrupted during the chapter phase does not re-download completed
// chapters. cached reports whether the bytes came from disk.
func loadChapterRaw(ctx context.Context, client *Client, d *Display, ch Chapter, cachePath string) (raw []byte, cached bool, err error) {
	if data, readErr := os.ReadFile(cachePath); readErr == nil {
		d.Log("Using cached chapter: " + ch.Filename)
		return data, true, nil
	}

	resp, err := client.Get(ctx, ch.ContentURL, acceptDefault, true)
	if err != nil {
		return nil, false, fmt.Errorf("Crawler: error trying to retrieve this page: %s (%s)\n    From: %s: %v",
			ch.Filename, ch.Title, ch.ContentURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		preview, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		d.SetLastRequest(RequestRecord{
			URL:     ch.ContentURL,
			Status:  resp.StatusCode,
			Headers: headersString(resp.Header),
			Body:    string(preview),
		})
		if resp.StatusCode == 403 && isAkamaiBlock(resp, preview) {
			return nil, false, &cdnBlockedError{msg: fmt.Sprintf("Crawler: %s while retrieving %s (%s).\n"+
				"    Wait a few minutes and rerun; do not delete the output directory.",
				cdnBlockedMsg, ch.Filename, ch.Title)}
		}
		return nil, false, fmt.Errorf("Crawler: error trying to retrieve this page: %s (%s)\n    From: %s (HTTP %d)",
			ch.Filename, ch.Title, ch.ContentURL, resp.StatusCode)
	}
	raw, err = io.ReadAll(io.LimitReader(resp.Body, 128<<20))
	if err != nil {
		return nil, false, fmt.Errorf("Crawler: error reading this page: %s (%s)\n    From: %s: %v",
			ch.Filename, ch.Title, ch.ContentURL, err)
	}
	return raw, false, nil
}

func chapterFile(name string) string {
	name = strings.ReplaceAll(name, ".html", ".xhtml")
	name = filepath.Base(name)
	if name == "" || name == "." || name == ".." {
		return "chapter.xhtml"
	}
	return name
}

func chapterStylesheets(ch Chapter) []string {
	out := make([]string, 0, len(ch.Stylesheets)+len(ch.SiteStyles))
	out = append(out, ch.Stylesheets...)
	out = append(out, ch.SiteStyles...)
	return out
}

// uniqueStylesheets flattens the per-chapter stylesheet references in spine
// order, keeping first occurrences. Parsing is concurrent, so doing this in a
// deterministic pass after all parses finish keeps StyleNN numbering stable.
func uniqueStylesheets(results []chapterResult) []string {
	out := make([]string, 0, 8)
	seen := make(map[string]struct{})
	for _, result := range results {
		if result.Page == nil {
			continue
		}
		for _, ref := range result.Page.CSSRefs {
			if _, ok := seen[ref]; ok {
				continue
			}
			seen[ref] = struct{}{}
			out = append(out, ref)
		}
	}
	return out
}

func collectImageURLs(chapters []Chapter, bookID, baseURL string) []string {
	var out []string
	for _, ch := range chapters {
		apiV2 := strings.Contains(ch.ContentURL, "v2")
		for _, img := range ch.Images {
			if img == "" {
				continue
			}
			if isAbsoluteURL(img) {
				out = append(out, img)
				continue
			}
			if apiV2 {
				base := baseURL + "/api/v2/epubs/urn:orm:book:" + bookID + "/files"
				if strings.HasPrefix(img, "assets/") || !strings.Contains(img, "/") {
					out = append(out, base+"/"+strings.TrimLeft(img, "/"))
				} else {
					out = append(out, joinURL(base+"/", img))
				}
			} else {
				out = append(out, joinURL(ch.AssetBaseURL, img))
			}
		}
	}
	return out
}

func imageNameFromURL(raw string) string {
	name := raw
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.IndexByte(name, '?'); i >= 0 {
		name = name[:i]
	}
	if i := strings.IndexByte(name, '#'); i >= 0 {
		name = name[:i]
	}
	if name == "" || name == "." || name == ".." {
		return ""
	}
	return name
}

func fetchDefaultCover(ctx context.Context, client *Client, url, imagesPath string) (string, error) {
	resp, err := client.Get(ctx, url, "", true)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "image/png"
	}
	parts := strings.Split(contentType, "/")
	ext := parts[len(parts)-1]
	if i := strings.IndexByte(ext, ';'); i >= 0 {
		ext = ext[:i]
	}
	ext = strings.TrimSpace(ext)
	if ext == "jpeg" {
		ext = "jpg"
	}
	if ext == "" || len(ext) > 4 || strings.Contains(ext, "/") {
		ext = "png"
	}
	name := "default_cover." + ext
	target := filepath.Join(imagesPath, name)

	tmp, err := os.CreateTemp(imagesPath, ".safaribooks-cover-*")
	if err != nil {
		return "", err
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
	if _, err := io.CopyBuffer(tmp, resp.Body, *buf); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return "", err
	}
	_ = os.Remove(target)
	if err := os.Rename(tmpName, target); err != nil {
		return "", err
	}
	ok = true
	return name, nil
}

// forEachConcurrent runs fn for indices 0..n-1 using bounded workers and
// cancels remaining work on the first error.
func forEachConcurrent(ctx context.Context, workers, n int, fn func(context.Context, int) error) error {
	if n == 0 {
		return nil
	}
	if workers > n {
		workers = n
	}
	if workers < 1 {
		workers = 1
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan int)
	var wg sync.WaitGroup
	var firstErr error
	var errOnce sync.Once

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if runCtx.Err() != nil {
					return
				}
				if err := fn(runCtx, idx); err != nil {
					errOnce.Do(func() {
						firstErr = err
						cancel()
					})
					return
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for i := 0; i < n; i++ {
			select {
			case jobs <- i:
			case <-runCtx.Done():
				return
			}
		}
	}()

	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}

// Log writes to the per-book log without touching the console.
func (d *Display) Log(msg string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.logLine(msg)
}
