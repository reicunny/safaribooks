package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadCookiesDict(t *testing.T) {
	path := writeTemp(t, "c.json", []byte(`{"orm-jwt":"a","orm-rt":"b"}`))
	got, err := loadCookiesFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got["orm-jwt"] != "a" || got["orm-rt"] != "b" {
		t.Fatalf("unexpected cookies: %#v", got)
	}
}

func TestLoadCookiesList(t *testing.T) {
	path := writeTemp(t, "c.json", []byte(`[{"name":"orm-jwt","value":"a"},{"name":"orm-rt","value":"b"}]`))
	got, err := loadCookiesFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got["orm-jwt"] != "a" || got["orm-rt"] != "b" {
		t.Fatalf("unexpected cookies: %#v", got)
	}
}

func TestLoadCookiesDoublyStringified(t *testing.T) {
	inner, _ := json.Marshal(map[string]string{"orm-jwt": "a"})
	outer, _ := json.Marshal(string(inner))
	path := writeTemp(t, "c.json", outer)
	got, err := loadCookiesFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got["orm-jwt"] != "a" {
		t.Fatalf("unexpected cookies: %#v", got)
	}
}

func TestLoadCookiesBOM(t *testing.T) {
	data := append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"orm-jwt":"a"}`)...)
	path := writeTemp(t, "c.json", data)
	got, err := loadCookiesFile(path)
	if err != nil || got["orm-jwt"] != "a" {
		t.Fatalf("got %#v, err %v", got, err)
	}
}

func TestLoadCookiesNormalizesValuesAndDropsEmptyNames(t *testing.T) {
	path := writeTemp(t, "c.json", []byte(`{"n":123,"":"dropped","orm-jwt":"a"}`))
	got, err := loadCookiesFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got["n"] != "123" || got["orm-jwt"] != "a" {
		t.Fatalf("unexpected cookies: %#v", got)
	}
	if _, ok := got[""]; ok {
		t.Fatal("empty cookie name was not dropped")
	}
}

func TestLoadCookiesMissingListValue(t *testing.T) {
	path := writeTemp(t, "c.json", []byte(`[{"name":"a"}]`))
	got, err := loadCookiesFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got["a"] != "" {
		t.Fatalf("expected empty value, got %q", got["a"])
	}
}

func TestLoadCookiesRejectsEmpty(t *testing.T) {
	path := writeTemp(t, "c.json", []byte("   "))
	if _, err := loadCookiesFile(path); err == nil {
		t.Fatal("expected an error")
	}
}

func TestLoadCookiesRejectsTruncated(t *testing.T) {
	path := writeTemp(t, "c.json", []byte(`{"orm-jwt": "abc`))
	_, err := loadCookiesFile(path)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !containsAll(err.Error(), "invalid JSON", "truncated") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoadCookiesRejectsBadListEntry(t *testing.T) {
	path := writeTemp(t, "c.json", []byte(`[{"oops":1}]`))
	if _, err := loadCookiesFile(path); err == nil {
		t.Fatal("expected an error")
	}
}

func containsAll(s string, parts ...string) bool {
	for _, part := range parts {
		if !contains(s, part) {
			return false
		}
	}
	return true
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
