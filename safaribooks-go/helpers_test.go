package main

import (
	"strings"
	"testing"
)

func TestEscapeDirnameForbiddenChars(t *testing.T) {
	result := escapeDirname("A/B?D*E", false)
	for _, ch := range []string{"~", "#", "%", "&", "*", "{", "}", "\\", "<", ">", "?", "/", "`", "'", `"`, "|", "+"} {
		if strings.Contains(result, ch) {
			t.Fatalf("result %q still contains %q", result, ch)
		}
	}
}

func TestEscapeDirnameColonNeverSurvives(t *testing.T) {
	for _, title := range []string{"Short: Title", "A Very Long Title Prefix: Sub"} {
		if strings.Contains(escapeDirname(title, false), ":") {
			t.Fatalf("colon survived in %q", title)
		}
	}
}

func TestCleanBookTitle(t *testing.T) {
	if got := cleanBookTitle("A, B, C", "123"); got != "A B (123)" {
		t.Fatalf("got %q", got)
	}
	if got := cleanBookTitle("Test-Driven Development with Python, 2nd Edition", "978"); got != "Test-Driven Development with Python 2nd Edition (978)" {
		t.Fatalf("got %q", got)
	}
}

func TestPathFromReference(t *testing.T) {
	tests := []struct {
		ref, ourn, want string
	}{
		{"9781633436305-/Text/titlepage.xhtml", "", "Text/titlepage.xhtml"},
		{"9783112223772-/content/cover.xhtml", "", "content/cover.xhtml"},
		{"plain.html", "", "plain.html"},
		{"Text/copyright.html", "", "Text/copyright.html"},
		{"", "", ""},
	}
	for _, tc := range tests {
		if got := pathFromReference(tc.ref, tc.ourn); got != tc.want {
			t.Fatalf("pathFromReference(%q,%q) = %q, want %q", tc.ref, tc.ourn, got, tc.want)
		}
	}
}

func TestFilenameFromReference(t *testing.T) {
	tests := []struct {
		ref, ourn, want string
	}{
		{"9781633436305-/Text/titlepage.xhtml", "", "titlepage.xhtml"},
		{"9783112223772-/content/cover.xhtml", "", "cover.xhtml"},
		{"plain.html", "", "plain.html"},
		{"Text/copyright.html", "", "copyright.html"},
		{"", "", ""},
	}
	for _, tc := range tests {
		if got := filenameFromReference(tc.ref, tc.ourn); got != tc.want {
			t.Fatalf("filenameFromReference(%q,%q) = %q, want %q", tc.ref, tc.ourn, got, tc.want)
		}
	}
}

func TestLinkReplace(t *testing.T) {
	const id = "9781633436305"
	tests := map[string]string{
		"cover.jpg":                           "Images/cover.jpg",
		"chapter-1.html":                      "chapter-1.xhtml",
		"mailto:a@b.c":                        "mailto:a@b.c",
		"https://example.com/other/page.html": "https://example.com/other/page.html",
		"chapter-1.html?x=1#frag":             "chapter-1.xhtml",
		"images/fig1.png?x=1":                 "Images/fig1.png",
		"/api/v2/epubs/urn:orm:book:9781633436305/files/assets/x.png":                              "Images/x.png",
		"https://learning.oreilly.com/api/v2/epubs/urn:orm:book:9781633436305/files/Text/ch1.html": "/files/Text/ch1.xhtml",
	}
	for input, want := range tests {
		if got := linkReplace(input, id); got != want {
			t.Fatalf("linkReplace(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestURLHelpers(t *testing.T) {
	if !isAbsoluteURL("https://x.com/y") || isAbsoluteURL("/rel/path") {
		t.Fatal("isAbsoluteURL returned wrong result")
	}
	if !isImageLink("a.JPG") || isImageLink("a.html") || isImageLink("a.jpg?x=1") {
		t.Fatal("isImageLink returned wrong result")
	}
}

func TestImageNameFromURL(t *testing.T) {
	tests := map[string]string{
		"https://x/y/foo.png?x=1#z": "foo.png",
		"foo.png":                   "foo.png",
		"https://x/y/":              "",
	}
	for input, want := range tests {
		if got := imageNameFromURL(input); got != want {
			t.Fatalf("imageNameFromURL(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCollectImageURLsV2(t *testing.T) {
	chapters := []Chapter{{
		ContentURL:   "https://learning.oreilly.com/api/v2/epubs/urn:orm:book:1/spine/",
		AssetBaseURL: "https://learning.oreilly.com/api/v2/epubs/urn:orm:book:1/files",
		Images:       []string{"assets/a.png", "Text/b.png", "https://cdn.example/c.png"},
	}}
	got := collectImageURLs(chapters, "1", "https://learning.oreilly.com")
	want := []string{
		"https://learning.oreilly.com/api/v2/epubs/urn:orm:book:1/files/assets/a.png",
		"https://learning.oreilly.com/api/v2/epubs/urn:orm:book:1/files/Text/b.png",
		"https://cdn.example/c.png",
	}
	assertStrings(t, got, want)
}

func TestOrderChaptersMovesCoversFirstWithoutDuplicates(t *testing.T) {
	in := []Chapter{
		{Filename: "ch1.html", Title: "One"},
		{Filename: "cover.html", Title: "Cover"},
		{Filename: "ch2.html", Title: "Two"},
		{Filename: "front-cover.html", Title: "Front"},
	}
	got := orderChapters(in)
	want := []Chapter{
		{Filename: "cover.html", Title: "Cover"},
		{Filename: "front-cover.html", Title: "Front"},
		{Filename: "ch1.html", Title: "One"},
		{Filename: "ch2.html", Title: "Two"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d chapters: %#v", len(got), got)
	}
	for i := range want {
		if got[i].Filename != want[i].Filename {
			t.Fatalf("chapter %d = %q, want %q", i, got[i].Filename, want[i].Filename)
		}
	}
}

func TestUniqueStylesheetsFirstSeenOrder(t *testing.T) {
	results := []chapterResult{
		{Page: &pageResult{CSSRefs: []string{"a.css", "b.css"}}},
		{Page: nil},
		{Page: &pageResult{CSSRefs: []string{"b.css", "c.css"}}},
	}
	assertStrings(t, uniqueStylesheets(results), []string{"a.css", "b.css", "c.css"})

	// A synthetic cover has no refs of its own so prepending it cannot
	// renumber styles discovered by the last real chapter.
	cover := chapterResult{Page: &pageResult{CSSRefs: nil}}
	assertStrings(t, uniqueStylesheets([]chapterResult{cover, results[0]}), []string{"a.css", "b.css"})
}
