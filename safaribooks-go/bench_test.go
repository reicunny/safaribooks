package main

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func BenchmarkParseChapterPage(b *testing.B) {
	raw := sampleChapter
	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	for i := 0; i < b.N; i++ {
		if _, err := parseChapterPage(strings.NewReader(raw), "123",
			"https://learning.oreilly.com/library/view/-/123/", nil, false); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLinkReplace(b *testing.B) {
	links := []string{
		"chapter-1.html",
		"images/fig1.png?x=1",
		"https://learning.oreilly.com/api/v2/epubs/urn:orm:book:123/files/Text/ch1.html",
		"https://example.com/other/page.html",
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		linkReplace(links[i%len(links)], "123")
	}
}

func BenchmarkRenderXHTML(b *testing.B) {
	root, err := html.Parse(strings.NewReader(sampleChapter))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		var sb strings.Builder
		if err := renderXHTML(&sb, root); err != nil {
			b.Fatal(err)
		}
	}
}
