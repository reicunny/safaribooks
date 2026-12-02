package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCollectBookIDsMultiple(t *testing.T) {
	got, err := collectBookIDs([]string{"0642572230302", "9798341623590", "9781836207474"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"0642572230302", "9798341623590", "9781836207474"}
	assertStrings(t, got, want)
}

func TestCollectBookIDsDeduplicates(t *testing.T) {
	got, err := collectBookIDs([]string{"0642572230302", "9781836207474", "0642572230302"})
	if err != nil {
		t.Fatal(err)
	}
	assertStrings(t, got, []string{"0642572230302", "9781836207474"})
}

func TestIDsFileNewlines(t *testing.T) {
	for name, data := range map[string]string{
		"lf":   "0642572230302\n9781836207474\n9781836207474\n",
		"crlf": "0642572230302\r\n9781836207474\r\n9781836207474\r\n",
		"cr":   "0642572230302\r9781836207474\r9781836207474\r",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "IDs.txt")
			if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
			ids, err := loadIDsFromFile(path)
			if err != nil {
				t.Fatal(err)
			}
			assertStrings(t, ids, []string{"0642572230302", "9781836207474", "9781836207474"})
			deduped, err := collectBookIDs([]string{path})
			if err != nil {
				t.Fatal(err)
			}
			assertStrings(t, deduped, []string{"0642572230302", "9781836207474"})
		})
	}
}

func TestIDsFileBOMBlanksAndMixed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "IDs.txt")
	data := []byte("\ufeff  0642572230302  \r\n\n   \r\n9781836207474\r\n")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := collectBookIDs([]string{"0642572230302", path, "9798341623590", path})
	if err != nil {
		t.Fatal(err)
	}
	assertStrings(t, got, []string{"0642572230302", "9781836207474", "9798341623590"})
}

func TestCollectBookIDsRejectsMissingFile(t *testing.T) {
	if _, err := collectBookIDs([]string{filepath.Join(t.TempDir(), "missing.txt")}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestCollectBookIDsRejectsEmptyFileAndNoIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.txt")
	if err := os.WriteFile(path, []byte("  \n \r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := collectBookIDs([]string{path}); err == nil {
		t.Fatal("expected an error for an empty IDs file")
	}
	if _, err := collectBookIDs(nil); err == nil {
		t.Fatal("expected an error for no IDs")
	}
}

func assertStrings(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
