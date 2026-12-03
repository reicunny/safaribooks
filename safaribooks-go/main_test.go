package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseCLIOptionsAndIDs(t *testing.T) {
	opts, err := parseCLI([]string{
		"--cookies", "/tmp/c.json", "--kindle", "--preserve-log",
		"--workers", "8", "--rate", "2.5", "111", "--", "-222",
	})
	if err != nil {
		t.Fatal(err)
	}
	if opts.cookies != "/tmp/c.json" || !opts.kindle || !opts.preserveLog || opts.workers != 8 || opts.rate != 2.5 {
		t.Fatalf("unexpected options: %+v", opts)
	}
	assertStrings(t, opts.rawIDs, []string{"111", "-222"})
}

func TestParseCLIEqualsForms(t *testing.T) {
	opts, err := parseCLI([]string{"--cookies=/x/c.json", "--workers=3", "--rate=1.5", "123"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.cookies != "/x/c.json" || opts.workers != 3 || opts.rate != 1.5 {
		t.Fatalf("unexpected options: %+v", opts)
	}
}

func TestParseCLIErrors(t *testing.T) {
	cases := map[string][]string{
		"no ids":          {},
		"unknown":         {"--bogus", "123"},
		"missing cookies": {"--cookies"},
		"missing workers": {"--workers"},
		"bad workers":     {"--workers", "0", "123"},
		"missing rate":    {"--rate"},
		"bad rate":        {"--rate", "0", "123"},
		"NaN rate":        {"--rate", "NaN", "123"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := parseCLI(args); err == nil {
				t.Fatalf("expected an error for %v", args)
			}
		})
	}
}

func TestRunCLIHelp(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runCLI([]string{"--help"}, &out, &errOut); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if !strings.Contains(out.String(), "usage: safaribooks") ||
		!strings.Contains(out.String(), "--workers") ||
		!strings.Contains(out.String(), "--rate") {
		t.Fatalf("unexpected help output:\n%s", out.String())
	}
	if errOut.Len() != 0 {
		t.Fatalf("unexpected stderr: %s", errOut.String())
	}
}

func TestRunCLIRequiresIDs(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runCLI(nil, &out, &errOut); code != 2 {
		t.Fatalf("exit code = %d", code)
	}
	if !strings.Contains(errOut.String(), "required: <BOOK ID>") {
		t.Fatalf("unexpected stderr: %s", errOut.String())
	}
}

func TestDefaultWorkersBounds(t *testing.T) {
	if n := defaultWorkers(); n < 4 || n > 16 {
		t.Fatalf("defaultWorkers() = %d, want 4..16", n)
	}
}
