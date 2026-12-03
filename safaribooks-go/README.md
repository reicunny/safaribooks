# safaribooks (Go)

A performance-focused Go port of [`safaribooks.py`](../safaribooks.py): download
O'Reilly / Safari Books Online books and build an EPUB.

The original Python behaviour is preserved where it matters (API endpoints,
link rewriting, cover detection, resume-by-existing-file, TOC/NCX and
`content.opf` generation). The hot paths are rebuilt for Go:

- bounded concurrent downloads and HTML parsing (`--workers`, default
  `clamp(2×GOMAXPROCS, 4, 16)`);
- chapters are fetched/parsed in parallel, then written in spine order so
  stylesheet numbering stays deterministic;
- assets stream to disk through a pooled 64 KiB buffer, with temp-file +
  rename so an interrupted run never leaves a half file that resume skips;
- one `net/http` client with tuned keep-alive/HTTP/2 transport and a cookie
  jar that persists rotated tokens back to `cookies.json`;
- `x/net/html` parses each page once; a small XHTML serializer emits XML-safe
  markup (`<img/>`, `<br/>`, escaped text/attributes);
- the EPUB is written as a stream, with `mimetype` first and stored
  uncompressed as required by the OCF spec;
- resumable: existing chapter/CSS/image files are skipped.

## Build

Requires Go 1.22+.

```sh
cd safaribooks-go
go build -trimpath -ldflags="-s -w" -o safaribooks .
```

## Authentication

Generate `cookies.json` next to where you run the program. The easiest path is
still the existing Python helper in the parent directory:

```sh
python3 retrieve_cookies.py
```

Alternatively export the `orm-jwt` / `orm-rt` cookies from a logged-in browser
and save them as a JSON object or a `[{ "name": ..., "value": ... }]` list.
The Go port intentionally does not reimplement browser cookie-database
extraction/decryption; cookie export is a one-time browser-specific chore and
the Python helper already handles it.

## Usage

```sh
./safaribooks 9781491958698
./safaribooks 0642572230302 9798341623590 9781836207474
./safaribooks IDs.txt          # one ID per line; blanks/duplicates ignored
./safaribooks --kindle 9781491958698
./safaribooks --workers 24 9781491958698
./safaribooks --cookies /path/to/cookies.json 9781491958698
./safaribooks --preserve-log 9781491958698
```

Options:

| Flag | Meaning |
| --- | --- |
| `--cookies <PATH>` | Session file (default `./cookies.json`). |
| `--kindle` | Add overflow fixes for `table` / `pre`. |
| `--preserve-log` | Keep `info_<ID>.log` on success. |
| `--workers <N>` | Concurrent HTTP/parse workers. |
| `--rate <N>` | Max outbound HTTP requests per second across all workers (default `5`). |
| `--help` | Usage. |

Output:

```
Books/<Title> (<ID>)/<ID>.epub
```

A text file argument is used when the path exists (or ends in `.txt` / contains
a path separator). IDs are de-duplicated while preserving first-seen order.
`LF`, `CRLF` and bare `CR` files and a UTF-8 BOM are accepted.

Unlike the Python script, the Go binary treats the current working directory as
the program directory: `Books/`, `cookies.json` and `info_<ID>.log` are
resolved there. Pass `--cookies` to point at an existing session file.

## Development

```sh
go test ./...          # unit + httptest end-to-end coverage
go test -race ./...
go vet ./...
go test -run '^$' -bench . -benchmem
```

Benchmarks on the development machine (AMD EPYC, Go 1.27):

```
BenchmarkParseChapterPage-2    ~23 µs/op   19 MB/s
BenchmarkLinkReplace-2         ~0.64 µs/op
BenchmarkRenderXHTML-2         ~3.3 µs/op
```

## Notes / deliberate changes

- Concurrent asset downloads can reorder per-book log lines, but file names,
  stylesheet indices and EPUB spine order are deterministic.
- The logo is printed once per run. Each book gets one live progress bar that
  folds chapters, stylesheets, images and EPUB packaging into a single
  percentage; when stdout is not a terminal, progress falls back to one line
  per phase instead of redrawing in place.
- The session is verified once per run and reused for the remaining books.
  Cookies, including rotated tokens, are written back to `cookies.json` after
  each successful book.
- Outbound requests are paced (default 5/s across all workers) and transient
  `403`/`429`/`5xx` responses are retried with backoff. An Akamai
  `Access Denied` page pauses all workers before retrying, so a CDN rate limit
  no longer aborts a large book after a few seconds. If the block outlasts the
  retries, the run stops with a clear message; fetched chapters are cached in
  `.chapter-cache/` so a rerun resumes instead of starting over.
- `--workers` controls parsing concurrency; `--rate` controls network
  concurrency. Lower `--rate` if the CDN still returns 403, or raise it for
  faster downloads when the connection is stable.
- The previous `<ID>.epub` is excluded from the new archive (the Python
  implementation could zip the old EPUB into the new one).
- `toc.ncx` titles/authors and `content.opf` values are XML-escaped.
- If an API call reports an expired session, `cookies.json` is removed, as in
  the original; re-export it and retry.

## License

Same as the parent project: WTFPL.
