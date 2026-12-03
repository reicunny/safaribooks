package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type cliArgs struct {
	cookies     string
	kindle      bool
	preserveLog bool
	workers     int
	rate        float64
	help        bool
	rawIDs      []string
}

func defaultWorkers() int {
	n := runtime.GOMAXPROCS(0) * 2
	if n < 4 {
		n = 4
	}
	if n > 16 {
		n = 16
	}
	return n
}

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr))
}

func runCLI(args []string, stdout, stderr io.Writer) int {
	opts, err := parseCLI(args)
	if err != nil {
		fmt.Fprintf(stderr, "safaribooks: error: %v\n\n", err)
		printUsage(stderr)
		return 2
	}
	if opts.help {
		printHelp(stdout)
		return 0
	}

	ids, err := collectBookIDs(opts.rawIDs)
	if err != nil {
		fmt.Fprintf(stderr, "safaribooks: error: %v\n\n", err)
		printUsage(stderr)
		return 2
	}

	home, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "safaribooks: error: unable to determine working directory: %v\n", err)
		return 1
	}

	console := newConsole(stdout, stderr)
	defer console.Finish()
	console.Intro()

	auth := &AuthState{}

	slots := make([]*ProgressSlot, len(ids))
	for i, id := range ids {
		prefix := ""
		if len(ids) > 1 {
			prefix = fmt.Sprintf("Book %d/%d: ", i+1, len(ids))
		}
		slots[i] = console.AddBook(prefix, id)
	}

	rate := opts.rate
	if rate <= 0 {
		rate = 5
	}

	cfg := Config{
		HomeDir:     home,
		CookiesPath: opts.cookies,
		Kindle:      opts.kindle,
		PreserveLog: opts.preserveLog,
		Workers:     opts.workers,
		Rate:        rate,
		Timeout:     60 * time.Second,
		Stdout:      stdout,
		Stderr:      stderr,
		Console:     console,
		Auth:        auth,
	}
	if cfg.CookiesPath != "" {
		cfg.CookiesPath = expandPath(cfg.CookiesPath)
		if abs, err := filepath.Abs(cfg.CookiesPath); err == nil {
			cfg.CookiesPath = abs
		}
	}

	failures := make([]string, 0)
	for i, id := range ids {
		cfg.Progress = slots[i]
		if err := RunBook(context.Background(), cfg, id); err != nil {
			failures = append(failures, id)
			if !isDisplayed(err) {
				console.PrintErr(fmt.Sprintf("Error downloading book `%s`: %v", id, err))
			}
		}
	}

	if len(failures) > 0 {
		console.PrintErr(fmt.Sprintf("Failed downloads (%d/%d): %s", len(failures), len(ids), strings.Join(failures, ", ")))
		return 1
	}
	return 0
}

func expandPath(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return home + path[1:]
		}
	}
	return path
}

func parseCLI(args []string) (cliArgs, error) {
	var opts cliArgs
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			opts.rawIDs = append(opts.rawIDs, args[i+1:]...)
			return opts, nil
		case arg == "--help" || arg == "-h":
			opts.help = true
		case arg == "--kindle":
			opts.kindle = true
		case arg == "--preserve-log":
			opts.preserveLog = true
		case arg == "--cookies":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("argument --cookies: expected one argument")
			}
			i++
			opts.cookies = args[i]
		case strings.HasPrefix(arg, "--cookies="):
			opts.cookies = strings.TrimPrefix(arg, "--cookies=")
		case arg == "--workers":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("argument --workers: expected one argument")
			}
			i++
			n, err := parseWorkers(args[i])
			if err != nil {
				return opts, err
			}
			opts.workers = n
		case strings.HasPrefix(arg, "--workers="):
			n, err := parseWorkers(strings.TrimPrefix(arg, "--workers="))
			if err != nil {
				return opts, err
			}
			opts.workers = n
		case arg == "--rate":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("argument --rate: expected one argument")
			}
			i++
			r, err := parseRate(args[i])
			if err != nil {
				return opts, err
			}
			opts.rate = r
		case strings.HasPrefix(arg, "--rate="):
			r, err := parseRate(strings.TrimPrefix(arg, "--rate="))
			if err != nil {
				return opts, err
			}
			opts.rate = r
		case strings.HasPrefix(arg, "-") && arg != "-":
			return opts, fmt.Errorf("unrecognized argument: %s", arg)
		default:
			opts.rawIDs = append(opts.rawIDs, arg)
		}
	}
	if !opts.help && len(opts.rawIDs) == 0 {
		return opts, fmt.Errorf("the following arguments are required: <BOOK ID>")
	}
	return opts, nil
}

func parseWorkers(raw string) (int, error) {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("argument --workers: invalid value %q (expected a positive integer)", raw)
	}
	return n, nil
}

func parseRate(raw string) (float64, error) {
	r, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(r) || math.IsInf(r, 0) || r <= 0 {
		return 0, fmt.Errorf("argument --rate: invalid value %q (expected a positive number of requests per second)", raw)
	}
	return r, nil
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `usage: safaribooks [--cookies <PATH>] [--kindle] [--preserve-log]
                   [--workers <N>] [--rate <N>] [--help]
                   <BOOK ID> [<BOOK ID> ...]
`)
}

func printHelp(w io.Writer) {
	printUsage(w)
	fmt.Fprint(w, `
Download and generate an EPUB of your favorite books from Safari Books Online.

positional arguments:
  <BOOK ID>            One or more book digits IDs that you want to download.
                       You can find them in the URL (X-es):
                       `+defaultBaseURL+`/library/view/book-
                       name/XXXXXXXXXXXXX/
                       Alternatively, pass a text file with one ID per line
                       (e.g. `+"`safaribooks IDs.txt`"+`).

optional arguments:
  --cookies <PATH>     Path to the `+"`cookies.json`"+` session file. Defaults to
                       `+"`cookies.json`"+` in the current directory.
  --kindle             Add some CSS rules that block overflow on `+"`table`"+` and
                       `+"`pre`"+` elements. Use this option if you're going to
                       export the EPUB to E-Readers like Amazon Kindle.
  --preserve-log       Leave the `+"`info_XXXXXXXXXXXXX.log`"+` file even if there
                       isn't any error.
  --workers <N>        Concurrent download/parse workers (default: CPU-based,
                       capped at 16).
  --rate <N>           Maximum outbound HTTP requests per second across all
                       workers (default: 5). Lower this if the CDN starts
                       returning 403; raise it for faster downloads.
  --help               Show this help message.
`)
}
