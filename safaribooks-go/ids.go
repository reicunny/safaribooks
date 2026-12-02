package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// loadIDsFromFile reads one book ID per line. Universal newlines and a UTF-8
// BOM are accepted; blank lines are skipped.
func loadIDsFromFile(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("unable to read IDs file `%s`: %w", path, err)
	}
	text := strings.TrimPrefix(string(raw), "\ufeff")
	// bufio.Scanner with ScanLines handles \n and \r\n; normalize bare \r too.
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	var ids []string
	for _, line := range strings.Split(text, "\n") {
		token := strings.TrimSpace(strings.Trim(strings.TrimSpace(line), "\ufeff"))
		if token != "" {
			ids = append(ids, token)
		}
	}
	return ids, nil
}

// collectBookIDs expands command-line values into an ordered, de-duplicated
// list. A value that names an existing file is read as an IDs file; a value
// that looks like a path but does not exist is an error, to catch typos.
func collectBookIDs(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, fmt.Errorf("no book IDs provided")
	}

	var ids []string
	seen := make(map[string]struct{})
	for _, value := range values {
		var candidates []string
		if info, err := os.Stat(value); err == nil && !info.IsDir() {
			var err error
			candidates, err = loadIDsFromFile(value)
			if err != nil {
				return nil, err
			}
			if len(candidates) == 0 {
				return nil, fmt.Errorf("IDs file `%s` contains no book IDs", value)
			}
		} else if strings.HasSuffix(strings.ToLower(value), ".txt") ||
			strings.ContainsRune(value, os.PathSeparator) || strings.Contains(value, "/") {
			return nil, fmt.Errorf("IDs file not found: `%s`", value)
		} else {
			token := strings.TrimSpace(strings.Trim(strings.TrimSpace(value), "\ufeff"))
			if token != "" {
				candidates = []string{token}
			}
		}

		for _, candidate := range candidates {
			token := strings.TrimSpace(strings.Trim(strings.TrimSpace(candidate), "\ufeff"))
			if token == "" {
				continue
			}
			if _, ok := seen[token]; ok {
				continue
			}
			seen[token] = struct{}{}
			ids = append(ids, token)
		}
	}

	if len(ids) == 0 {
		return nil, fmt.Errorf("no book IDs provided")
	}
	return ids, nil
}

// safeFilename keeps IDs from escaping the output directory while leaving
// ordinary numeric IDs untouched.
func safeFilename(name string) string {
	name = filepath.Base(name)
	name = strings.ReplaceAll(name, string(filepath.Separator), "_")
	name = strings.ReplaceAll(name, "/", "_")
	if name == "" || name == "." || name == ".." {
		return "book"
	}
	return name
}
