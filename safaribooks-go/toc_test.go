package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func decodeJSON(t *testing.T, raw string) any {
	t.Helper()
	var v any
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestNormalizePassesV1Through(t *testing.T) {
	entry := map[string]any{"label": "L", "href": "f.html", "id": "1", "depth": 2, "children": []any{}}
	got := normalizeTOCEntry(entry)
	if got["href"] != "f.html" || got["label"] != "L" {
		t.Fatalf("unexpected normalized entry: %#v", got)
	}
}

func TestNormalizeConvertsV2ReferenceID(t *testing.T) {
	entry := map[string]any{
		"depth":        json.Number("1"),
		"reference_id": "9781633436305-/Text/chapter-1.html",
		"ourn":         "urn:orm:book:9781633436305:chapter:Text%2fchapter-1.html",
		"fragment":     "",
		"title":        "Ch 1",
		"children":     []any{},
	}
	got := normalizeTOCEntry(entry)
	if got["href"] != "chapter-1.html" || got["label"] != "Ch 1" {
		t.Fatalf("unexpected normalized entry: %#v", got)
	}
}

func TestParseTOCKeepsFragmentAnchor(t *testing.T) {
	entry := map[string]any{
		"depth":        json.Number("1"),
		"reference_id": "9781633436305-/Text/chapter-1.html",
		"ourn":         "urn:orm:book:9781633436305:chapter:Text%2fchapter-1.html",
		"fragment":     "sec1",
		"title":        "Ch 1",
		"children":     []any{},
	}
	navmap, count, maxDepth := parseTOC([]any{entry})
	if !strings.Contains(navmap, "chapter-1.xhtml#sec1") {
		t.Fatalf("navmap missing fragment: %s", navmap)
	}
	if count != 1 || maxDepth != 1 {
		t.Fatalf("count=%d depth=%d", count, maxDepth)
	}
}

func TestParseTOCEscapesXML(t *testing.T) {
	entry := map[string]any{"label": "A&B <C>", "href": "f.html", "id": "1", "depth": 1, "children": []any{}}
	navmap, _, _ := parseTOC([]any{entry})
	if !strings.Contains(navmap, "A&amp;B") || strings.Contains(navmap, "A&B ") {
		t.Fatalf("navmap not escaped: %s", navmap)
	}
}

func TestParseTOCChildrenAndDepth(t *testing.T) {
	child := map[string]any{"label": "Child", "href": "c.html", "id": "c", "depth": 2}
	parent := map[string]any{"label": "Parent", "href": "p.html", "id": "p", "depth": 1, "children": []any{child}}
	navmap, count, maxDepth := parseTOC([]any{parent})
	if count != 2 || maxDepth != 2 {
		t.Fatalf("count=%d depth=%d", count, maxDepth)
	}
	if !strings.Contains(navmap, "playOrder=\"1\"") || !strings.Contains(navmap, "playOrder=\"2\"") {
		t.Fatalf("playOrder missing: %s", navmap)
	}
}
