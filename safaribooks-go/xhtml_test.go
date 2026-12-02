package main

import (
	"strings"
	"testing"
)

const sampleChapter = `<html><head>
<link rel="stylesheet" href="Styles/site.css">
<link rel="stylesheet" href="//cdn.example/x.css">
<style data-template="body{color:red}"></style>
</head><body>
<div id="sbo-rt-content">
<img id="cover" src="cover.jpg">
<a href="chapter-1.html?x=1#frag">c</a>
<img src="/api/v2/epubs/urn:orm:book:123/files/assets/fig.png">
<svg><g><image xlink:href="images/pic.png"/></g></svg>
<style>.x{}</style>
</div></body></html>`

func TestParseChapterPageRewritesAndSerializes(t *testing.T) {
	page, err := parseChapterPage(strings.NewReader(sampleChapter), "123",
		"https://learning.oreilly.com/library/view/-/123/",
		[]string{"https://learning.oreilly.com/api/v2/epubs/urn:orm:book:123/files/styles/main.css"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if page.IsCover {
		t.Fatal("expected a non-cover page")
	}
	content := string(page.ContentXHTML)
	checks := []string{
		`<a href="chapter-1.xhtml">`,
		`<img src="Images/fig.png"/>`,
		`<img src="Images/pic.png"/>`,
		`<img id="cover" src="Images/cover.jpg"/>`,
		`<style>.x{}</style>`,
	}
	for _, check := range checks {
		if !strings.Contains(content, check) {
			t.Fatalf("content missing %q:\n%s", check, content)
		}
	}
	if strings.Contains(content, "xlink:href") {
		t.Fatalf("SVG image was not converted:\n%s", content)
	}

	if len(page.CSSRefs) != 3 {
		t.Fatalf("expected 3 CSS refs, got %#v", page.CSSRefs)
	}
	if page.CSSRefs[0] != "https://learning.oreilly.com/api/v2/epubs/urn:orm:book:123/files/styles/main.css" {
		t.Fatalf("chapter stylesheet not first: %#v", page.CSSRefs)
	}
	if page.CSSRefs[1] != "https://learning.oreilly.com/library/view/-/123/Styles/site.css" {
		t.Fatalf("relative stylesheet not resolved: %#v", page.CSSRefs)
	}
	if page.CSSRefs[2] != "https://cdn.example/x.css" {
		t.Fatalf("protocol-relative stylesheet not resolved: %#v", page.CSSRefs)
	}
	if len(page.InlineStyles) != 2 {
		t.Fatalf("expected 2 inline styles, got %#v", page.InlineStyles)
	}
	if !strings.Contains(page.InlineStyles[0], "body{color:red}") ||
		strings.Contains(page.InlineStyles[0], "data-template") {
		t.Fatalf("data-template style mishandled: %q", page.InlineStyles[0])
	}
}

func TestParseChapterPageCover(t *testing.T) {
	page, err := parseChapterPage(strings.NewReader(sampleChapter), "123",
		"https://learning.oreilly.com/library/view/-/123/", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if !page.IsCover || page.CoverSrc != "Images/cover.jpg" {
		t.Fatalf("cover not detected: %+v", page)
	}
	if got := string(page.ContentXHTML); got != `<div id="Cover"><img src="Images/cover.jpg"/></div>` {
		t.Fatalf("unexpected cover content: %s", got)
	}
}

func TestParseChapterPageCoverInDiv(t *testing.T) {
	raw := `<html><body><div id="sbo-rt-content"><div class="cover-wrap"><img src="coverimage.png"></div><p>x</p></div></body></html>`
	page, err := parseChapterPage(strings.NewReader(raw), "123", "https://learning.oreilly.com/", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if !page.IsCover || page.CoverSrc != "Images/coverimage.png" {
		t.Fatalf("cover in div not detected: %+v", page)
	}
}

func TestParseChapterPageMissingContent(t *testing.T) {
	_, err := parseChapterPage(strings.NewReader(`<html><body><p>nope</p></body></html>`), "1", "https://x/", nil, false)
	if err != errNoBookContent {
		t.Fatalf("expected errNoBookContent, got %v", err)
	}
}

func TestRenderXHTMLVoidAndEscaping(t *testing.T) {
	page, err := parseChapterPage(strings.NewReader(
		`<html><body><div id="sbo-rt-content"><p>A &amp; B<br><img src="x.png"></p></div></body></html>`),
		"1", "https://x/", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	got := string(page.ContentXHTML)
	if !strings.Contains(got, "A &amp; B") {
		t.Fatalf("text not escaped: %s", got)
	}
	if !strings.Contains(got, "<br/>") || !strings.Contains(got, `<img src="Images/x.png"/>`) {
		t.Fatalf("void elements not self-closed: %s", got)
	}
}

func TestParseChapterPageKeepsContentTail(t *testing.T) {
	// lxml's tostring() includes the selected element's tail, so trailing
	// text after #sbo-rt-content must survive serialization too.
	page, err := parseChapterPage(strings.NewReader(
		`<html><body><div id="sbo-rt-content"><p>x</p></div>trailing &amp; text<p>outside</p></body></html>`),
		"1", "https://x/", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	got := string(page.ContentXHTML)
	if !strings.HasSuffix(got, "trailing &amp; text") {
		t.Fatalf("content tail lost: %q", got)
	}
	if strings.Contains(got, "outside") {
		t.Fatalf("serializer included sibling elements: %q", got)
	}
}

func TestDescriptionText(t *testing.T) {
	got := descriptionText(`<p>Hello <b>world</b></p><p>next</p>`)
	if got != "Hello worldnext" {
		t.Fatalf("got %q", got)
	}
	if descriptionText("") != "" {
		t.Fatal("empty description should stay empty")
	}
}
