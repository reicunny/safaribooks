# SafariBooks

Download and generate *EPUB* files from your [O'Reilly](https://learning.oreilly.com) (Safari Books Online) library.

[![Build executables](https://github.com/reicunny/safaribooks/actions/workflows/build.yml/badge.svg)](https://github.com/reicunny/safaribooks/actions/workflows/build.yml)

> **Fork notice:** This is the [reicunny/safaribooks](https://github.com/reicunny/safaribooks) fork of
> [lorenzodifuccia/safaribooks](https://github.com/lorenzodifuccia/safaribooks). The upstream project is no
> longer actively maintained, so this fork continues it with an O'Reilly **v2 API** migration, cookie-based
> authentication, batch downloads, Windows/Unicode fixes, and a native **Go port** in [`safaribooks-go/`](safaribooks-go/).

**Disclaimer:** This program is intended for *personal* and *educational* use only. You are responsible for
how you use it. Please read O'Reilly's [Terms of Service](https://learning.oreilly.com/terms/) before use.

## Overview

- [What changed in this fork](#what-changed-in-this-fork)
- [Python or Go?](#python-or-go)
- [Requirements & setup](#requirements--setup)
- [Authentication](#authentication)
- [Usage: Python](#usage-python)
- [Usage: Go](#usage-go)
- [Output and resume behavior](#output-and-resume-behavior)
- [Standalone builds and CI](#standalone-builds-and-ci)
- [Calibre EPUB conversion](#calibre-epub-conversion)
- [Troubleshooting](#troubleshooting)
- [Development and tests](#development-and-tests)
- [Project layout](#project-layout)
- [Credits and license](#credits-and-license)

## What changed in this fork

- **O'Reilly v2 API support.** Book metadata, spine, table of contents, chapter files, stylesheets, and images
  now use the current `/api/v2/` endpoints. The old v1 API and credential login no longer work.
- **Cookie-only authentication.** Authentication uses a `cookies.json` session exported from a logged-in
  browser. The `--cred` / `--login` password flow has been removed. `retrieve_cookies.py` automates the export.
- **Flexible cookie formats.** `cookies.json` may be either a `{"name": "value"}` object or a cookie-exporter
  list shaped like `[{"name": "...", "value": "..."}]`. Truncated or malformed files produce actionable errors.
- **Batch downloads.** Pass multiple book IDs in one run, or a text file with one ID per line. Blank lines and
  duplicate IDs are skipped, and `LF`, `CRLF`, and `CR` line endings are handled.
- **New `--cookies` option.** Point at a session file anywhere instead of always using the default location.
- **Windows and Unicode fixes.** Logs are written as UTF-8, console output degrades gracefully on legacy code
  pages, and non-ASCII author/title names no longer break directory creation.
- **Correct v2 asset paths.** Chapter and image URLs keep their archive subdirectory (for example
  `.../files/Text/titlepage.xhtml`), so assets are downloaded from the right location.
- **Reliable frozen executables.** PyInstaller builds resolve `cookies.json`, `Books/`, and logs next to the
  executable instead of inside the temporary extraction directory.
- **Go port.** [`safaribooks-go/`](safaribooks-go/) rebuilds the downloader for Go with bounded concurrency,
  streaming downloads, deterministic EPUB output, resume support, live multi-book progress, and one-time
  session verification per run.
- **Tests and CI.** A Python `unittest` regression suite, Go unit/integration tests, and GitHub Actions builds
  for Linux and Windows.

## Python or Go?

Both implementations download the same books and produce the same `Books/<Title> (<ID>)/<ID>.epub` layout.

| | Python (`safaribooks.py`) | Go (`safaribooks-go/`) |
| --- | --- | --- |
| Runtime | Python 3 + `lxml` / `requests` | Single native binary |
| API | O'Reilly v2 | O'Reilly v2 |
| Authentication | `cookies.json` | `cookies.json` |
| Multiple books / ID files | Yes | Yes |
| Resume existing downloads | Yes | Yes |
| Kindle CSS (`--kindle`) | Yes | Yes |
| Concurrent downloads | No | Yes (`--workers`) |
| Live progress | Per-phase | Unified per-book progress, multi-book display |
| Install | `pip3 install -r requirements.txt` | `go build` or CI artifact |

Use the Python version if you already have Python set up or want the original implementation. Use the Go
version for faster downloads, a single executable with no runtime dependencies, and concurrent fetching.

## Requirements & setup

### Python

Requires `python3` and `pip3`.

```shell
git clone https://github.com/reicunny/safaribooks.git
cd safaribooks
pip3 install -r requirements.txt
```

The Python implementation depends on:

```text
lxml>=4.1.1
requests>=2.20.0
browser-cookie3>=0.19.1   # only needed for retrieve_cookies.py
```

Chrome or Firefox is needed if you use `retrieve_cookies.py` to export cookies.

### Go

Requires Go 1.22 or newer.

```shell
cd safaribooks-go
go build -trimpath -ldflags="-s -w" -o safaribooks .
```

Or use the Makefile:

```shell
cd safaribooks-go
make build      # builds safaribooks-go/safaribooks
```

Both implementations honor the standard `HTTPS_PROXY` environment variable for outbound HTTP(S) requests.

## Authentication

The downloader no longer accepts an email and password. It uses the session cookies from a browser where you
are already logged in.

1. Open Chrome or Firefox and log in at <https://learning.oreilly.com/login/>.
2. Confirm you can open <https://learning.oreilly.com/home2/>.
3. Export the cookies:

```shell
python3 retrieve_cookies.py
```

This writes `cookies.json` next to the script. To write it elsewhere:

```shell
python3 retrieve_cookies.py --output ~/oreilly-cookies.json
```

If automatic export is blocked by your browser, use one of these alternatives:

- Run the browser-console snippet from
  [issue #358](https://github.com/lorenzodifuccia/safaribooks/issues/358) on a logged-in
  `learning.oreilly.com` page and save the printed JSON as `cookies.json`.
- Export cookies with a browser extension. The accepted list format is
  `[{"name": "...", "value": "..."}]`.
- `retrieve_cookies.py` only exports O'Reilly cookies (`orm-jwt`, `orm-rt`, and related session values).

`cookies.json` is your session: do not share it, and do not commit it. It is git-ignored. Sessions are
short-lived; if a download reports `Out-of-Session`, repeat the export step. The Python program writes rotated
cookies back after each successful download, and the Go port does the same after each successful book.

See [INSTRUCTIONS.md](INSTRUCTIONS.md) for a step-by-step walkthrough.

## Usage: Python

Choose a book and use the digits from its URL:

```text
https://learning.oreilly.com/library/view/book-name/XXXXXXXXXXXXX/
```

For example, `.../test-driven-development-with/9781491958698/` means the book ID is `9781491958698`.

```shell
python3 safaribooks.py 9781491958698
```

Download several books at once, or read IDs from a file:

```shell
python3 safaribooks.py 0642572230302 9798341623590 9781836207474
python3 safaribooks.py IDs.txt
```

Options:

| Option | Description |
| --- | --- |
| `--cookies <PATH>` | Path to the `cookies.json` session file. Defaults to `cookies.json` next to the program (or next to the executable for frozen builds). |
| `--kindle` | Add CSS rules that prevent overflow on `table` and `pre` elements. Use this when converting for Kindle or other e-readers. |
| `--preserve-log` | Keep `info_<ID>.log` even when the download succeeds. |
| `--help` | Show the full help message. |

Examples:

```shell
python3 safaribooks.py --kindle 9781491958698
python3 safaribooks.py --cookies ~/oreilly-cookies.json 9781491958698
```

When downloading multiple books, the program prints a `=== Book X/Y: <ID> ===` header before each book and
continues with the remaining books if one fails. At the end it reports any failed IDs.

## Usage: Go

Build the binary first (see [Requirements & setup](#requirements--setup)). The Go binary uses the current
working directory for `Books/`, `cookies.json`, and `info_<ID>.log`. These examples run from the repository
root, where `retrieve_cookies.py` writes `cookies.json` by default:

```shell
./safaribooks-go/safaribooks 9781491958698
./safaribooks-go/safaribooks 0642572230302 9798341623590 9781836207474
./safaribooks-go/safaribooks IDs.txt
./safaribooks-go/safaribooks --kindle 9781491958698
./safaribooks-go/safaribooks --workers 24 9781491958698
./safaribooks-go/safaribooks --rate 3 9781491958698
./safaribooks-go/safaribooks --cookies /path/to/cookies.json 9781491958698
```

Options:

| Option | Description |
| --- | --- |
| `--cookies <PATH>` | Path to the session file. Defaults to `./cookies.json` in the current directory. |
| `--kindle` | Add overflow fixes for `table` and `pre` elements. |
| `--preserve-log` | Keep `info_<ID>.log` on success. |
| `--workers <N>` | Concurrent download/parse workers. Defaults to `clamp(2 × GOMAXPROCS, 4, 16)`. |
| `--rate <N>` | Max outbound HTTP requests per second across all workers. Defaults to `5`. |
| `--help` | Show the full help message. |

To keep the output inside `safaribooks-go/` instead, run the binary from that directory and pass
`--cookies ../cookies.json` (or place a copy of the session file there).

A text-file argument is detected when the path exists (or ends in `.txt` / contains a path separator). IDs are
deduplicated while preserving first-seen order. `LF`, `CRLF`, bare `CR`, and a UTF-8 BOM are accepted. The Go
port also supports the same two `cookies.json` formats as the Python version.

For implementation details, benchmarks, and design notes, see [`safaribooks-go/README.md`](safaribooks-go/README.md).

## Output and resume behavior

Both implementations write:

```text
Books/<Title> (<ID>)/<ID>.epub
```

Existing chapter, CSS, and image files are reused, so an interrupted download can be resumed by running the
same command again. To force a completely clean download, delete the `Books/<Title> (<ID>)` directory.

On success, `info_<ID>.log` is removed unless `--preserve-log` is used. Log files are written as UTF-8, and
console output falls back to replacement characters when the terminal cannot encode a character.

## Standalone builds and CI

The [build workflow](.github/workflows/build.yml) runs on every push and can also be started manually. It
produces downloadable workflow artifacts:

| Artifact | Contents |
| --- | --- |
| `safaribooks-linux` | PyInstaller `safaribooks` and `retrieve-cookies` executables |
| `safaribooks-windows` | Windows `.exe` versions of the same tools |
| `safaribooks-go-linux` | Native Go `safaribooks-go` binary |
| `safaribooks-go-windows` | Native Go `safaribooks-go.exe` binary |

To build the Python executables locally:

```shell
pip3 install -r requirements.txt pyinstaller
python3 -m PyInstaller --onefile --name safaribooks safaribooks.py
python3 -m PyInstaller --onefile --name retrieve-cookies retrieve_cookies.py
```

Frozen builds keep `cookies.json`, `Books/`, and log files next to the executable.

To build the Go binary locally:

```shell
cd safaribooks-go
go build -trimpath -ldflags="-s -w" -o safaribooks .
```

## Calibre EPUB conversion

The script downloads HTML pages and creates a raw EPUB. Many CSS and XML/HTML directives are not ideal for
e-readers, so converting the result with [Calibre](https://calibre-ebook.com/) is recommended:

```shell
ebook-convert "Books/<Title> (<ID>)/<ID>.epub" "Books/<Title> (<ID>)/<ID>_CLEAR.epub"
```

After conversion, `_CLEAR.epub` is the file to read on your e-reader; the other files can be deleted.

For Kindle, use `--kindle` and consider converting the EPUB to `AZW3` or `MOBI`. When converting to `MOBI`,
select **Ignore margins** in Calibre's conversion options.

## Troubleshooting

| Message | Fix |
| --- | --- |
| `Login: unable to find cookies file` | Export `cookies.json` first (see [Authentication](#authentication)). |
| `Login: invalid JSON ... Unterminated string` | The cookie file was truncated while copying. Re-export it with `retrieve_cookies.py` or re-copy the full console output. Validate with `python3 -m json.tool cookies.json`. |
| `Authentication issue: unable to access profile page` | The session is invalid, **or** the CDN is temporarily blocking the client. If the log shows `Server: AkamaiGHost` / `Access Denied`, wait a few minutes and retry; the cookies are still valid. |
| `API: Out-of-Session` | The session expired. Re-export `cookies.json` and retry. |
| `403` / `Access Denied` / `AkamaiGHost` | O'Reilly's CDN rate limit. The Go client now paces requests and retries automatically; lower `--rate` if it persists. Progress is kept, so a rerun resumes. |
| `API: book's not present ...` | The ID is wrong, or the book is not included in your subscription. |
| Images or CSS missing after a resume | Delete the book's output directory and run the download again. |

## Development and tests

### Python

The regression suite covers Unicode handling, v2 URL paths, TOC parsing, cookie loading, and related helpers.
It uses only the standard library's `unittest`:

```shell
python3 -m unittest discover -s tests -v
```

### Go

```shell
cd safaribooks-go
go test ./...          # unit tests + httptest end-to-end coverage
go test -race ./...
go vet ./...
make bench             # benchmarks
```

The GitHub Actions workflow runs the Go tests and `go vet` before building the binaries.

## Project layout

| Path | Purpose |
| --- | --- |
| `safaribooks.py` | Python CLI downloader and EPUB builder |
| `retrieve_cookies.py` | Exports O'Reilly cookies from a browser to `cookies.json` |
| `safaribooks-go/` | Go port with its own README, Makefile, and tests |
| `tests/` | Python regression tests |
| `INSTRUCTIONS.md` | Step-by-step login, cookie export, and download guide |
| `.github/workflows/build.yml` | Linux/Windows builds for the Python and Go executables |
| `Books/` | Generated output (git-ignored) |

## Credits and license

This fork is based on [lorenzodifuccia/safaribooks](https://github.com/lorenzodifuccia/safaribooks) by
Lorenzo Di Fuccia. Thanks to the original author and all upstream contributors. The original author's Ko-fi
page is <https://ko-fi.com/Y8Y0MPEGU>.

The project is distributed under the same license as the original: [WTFPL](LICENSE.md).

For bugs or feature requests specific to this fork, open an issue at
<https://github.com/reicunny/safaribooks/issues>.
