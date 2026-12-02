package main

import (
	"errors"
	"io"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

var errNoBookContent = errors.New("book content's corrupted or not present")

// descriptionText extracts all text nodes from an HTML fragment, mirroring
// lxml's text_content().
func descriptionText(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	root, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return "n/d"
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return b.String()
}

// parseChapterPage parses one chapter, rewrites links and serializes the
// #sbo-rt-content subtree as XHTML.
func parseChapterPage(r io.Reader, bookID, baseURL string, chapterStylesheets []string, firstPage bool) (*pageResult, error) {
	root, err := html.Parse(r)
	if err != nil {
		return nil, err
	}

	content := findElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "div" && attr(n, "id") == "sbo-rt-content"
	})
	if content == nil {
		return nil, errNoBookContent
	}

	cssRefs := make([]string, 0, len(chapterStylesheets)+4)
	cssRefs = append(cssRefs, chapterStylesheets...)
	for _, link := range collectElements(root, "link") {
		if !strings.EqualFold(attr(link, "rel"), "stylesheet") {
			continue
		}
		href := attr(link, "href")
		if href == "" {
			continue
		}
		if strings.HasPrefix(href, "//") {
			cssRefs = append(cssRefs, "https:"+href)
		} else {
			cssRefs = append(cssRefs, joinURL(baseURL, href))
		}
	}

	inlineStyles := make([]string, 0, 2)
	for _, style := range collectElements(root, "style") {
		if template, ok := attrOK(style, "data-template"); ok && template != "" {
			setTextContent(style, template)
			removeAttr(style, "data-template")
		}
		var b strings.Builder
		if err := renderXHTML(&b, style); err != nil {
			return nil, err
		}
		// lxml's tostring() includes the element's tail by default; the
		// original code appends that whitespace to the page's <head> CSS.
		if tail := style.NextSibling; tail != nil && tail.Type == html.TextNode {
			b.WriteString(xmlEscapeText(tail.Data))
		}
		inlineStyles = append(inlineStyles, b.String()+"\n")
	}

	// Replace <svg><g><image .../></g></svg> with an <img src="...">.
	for _, image := range collectElements(root, "image") {
		href := ""
		for _, a := range image.Attr {
			if strings.Contains(strings.ToLower(a.Key), "href") {
				href = a.Val
				break
			}
		}
		parent := image.Parent
		if parent == nil || parent.Parent == nil {
			continue
		}
		grand := parent.Parent
		img := &html.Node{
			Type: html.ElementNode,
			Data: "img",
			Attr: []html.Attribute{{Key: "src", Val: href}},
		}
		grand.RemoveChild(parent)
		grand.AppendChild(img)
	}

	rewriteLinks(content, bookID)

	coverSrc := ""
	isCover := false
	if firstPage {
		if cover := findCover(root); cover != nil {
			if src := attr(cover, "src"); src != "" {
				coverSrc = src
				isCover = true
				content = coverNode(src)
			}
		}
	}

	var out strings.Builder
	if err := renderXHTML(&out, content); err != nil {
		return nil, err
	}
	// lxml's tostring() also emits the selected element's tail.
	if tail := content.NextSibling; tail != nil && tail.Type == html.TextNode {
		out.WriteString(xmlEscapeText(tail.Data))
	}
	return &pageResult{
		ContentXHTML: []byte(out.String()),
		CSSRefs:      cssRefs,
		InlineStyles: inlineStyles,
		CoverSrc:     coverSrc,
		IsCover:      isCover,
	}, nil
}

func coverNode(src string) *html.Node {
	div := &html.Node{
		Type: html.ElementNode,
		Data: "div",
		Attr: []html.Attribute{{Key: "id", Val: "Cover"}},
	}
	img := &html.Node{
		Type: html.ElementNode,
		Data: "img",
		Attr: []html.Attribute{{Key: "src", Val: src}},
	}
	div.AppendChild(img)
	return div
}

func findElement(root *html.Node, pred func(*html.Node) bool) *html.Node {
	if pred(root) {
		return root
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if found := findElement(c, pred); found != nil {
			return found
		}
	}
	return nil
}

func collectElements(root *html.Node, tag string) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == tag {
			out = append(out, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return out
}

func walkElements(root *html.Node, fn func(*html.Node)) {
	if root.Type == html.ElementNode {
		fn(root)
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		walkElements(c, fn)
	}
}

func attr(n *html.Node, key string) string {
	v, _ := attrOK(n, key)
	return v
}

func attrOK(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		full := a.Key
		if a.Namespace != "" {
			full = a.Namespace + ":" + a.Key
		}
		if strings.EqualFold(full, key) {
			return a.Val, true
		}
	}
	return "", false
}

func removeAttr(n *html.Node, key string) {
	out := n.Attr[:0]
	for _, a := range n.Attr {
		full := a.Key
		if a.Namespace != "" {
			full = a.Namespace + ":" + a.Key
		}
		if !strings.EqualFold(full, key) {
			out = append(out, a)
		}
	}
	n.Attr = out
}

func setTextContent(n *html.Node, text string) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		n.RemoveChild(c)
		c = next
	}
	if text != "" {
		n.AppendChild(&html.Node{Type: html.TextNode, Data: text})
	}
}

var linkAttrs = map[string]struct{}{
	"href": {}, "src": {}, "action": {}, "poster": {}, "background": {},
	"cite": {}, "longdesc": {}, "usemap": {}, "classid": {}, "codebase": {},
	"data": {}, "profile": {}, "formaction": {}, "xlink:href": {},
}

func rewriteLinks(content *html.Node, bookID string) {
	walkElements(content, func(n *html.Node) {
		for i := range n.Attr {
			a := &n.Attr[i]
			key := a.Key
			if a.Namespace != "" {
				key = a.Namespace + ":" + a.Key
			}
			if _, ok := linkAttrs[strings.ToLower(key)]; ok {
				a.Val = linkReplace(a.Val, bookID)
			}
		}
	})
}

func linkReplace(link, bookID string) string {
	return linkReplaceDepth(link, bookID, 0)
}

func linkReplaceDepth(link, bookID string, depth int) string {
	if depth > 16 || link == "" || strings.HasPrefix(link, "mailto") {
		return link
	}

	if !isAbsoluteURL(link) {
		if strings.Contains(link, "cover") ||
			strings.Contains(link, "images") ||
			strings.Contains(link, "graphics") ||
			strings.Contains(link, "assets") ||
			strings.Contains(link, "/api/v2/epubs/") ||
			isImageLink(link) {
			image := link
			if i := strings.LastIndexByte(image, '/'); i >= 0 {
				image = image[i+1:]
			}
			if i := strings.IndexByte(image, '?'); i >= 0 {
				image = image[:i]
			}
			if i := strings.IndexByte(image, '#'); i >= 0 {
				image = image[:i]
			}
			if image != "" {
				return "Images/" + image
			}
		}
		link = stripQueryFragment(link)
		return strings.ReplaceAll(link, ".html", ".xhtml")
	}

	if bookID != "" && strings.Contains(link, bookID) {
		idx := strings.LastIndex(link, bookID)
		return linkReplaceDepth(link[idx+len(bookID):], bookID, depth+1)
	}

	if u, err := url.Parse(link); err == nil &&
		strings.HasSuffix(strings.ToLower(u.Hostname()), "oreilly.com") &&
		strings.Contains(link, "/api/v2/epubs/") {
		return linkReplaceDepth(u.EscapedPath(), bookID, depth+1)
	}
	return link
}

func stripQueryFragment(link string) string {
	if i := strings.IndexByte(link, '?'); i >= 0 {
		link = link[:i]
	}
	if i := strings.IndexByte(link, '#'); i >= 0 {
		link = link[:i]
	}
	return link
}

// findCover mirrors get_cover()'s three XPath queries: an <img> whose
// id/class/name/src/alt mentions cover, then a matching <div>/<a> with an
// <img> descendant.
func findCover(root *html.Node) *html.Node {
	for _, img := range collectElements(root, "img") {
		if hasCoverAttr(img, []string{"id", "class", "name", "src", "alt"}) {
			return img
		}
	}
	for _, div := range collectElements(root, "div") {
		if hasCoverAttr(div, []string{"id", "class", "name", "src"}) {
			if img := firstDescendant(div, "img"); img != nil {
				return img
			}
		}
	}
	for _, a := range collectElements(root, "a") {
		if hasCoverAttr(a, []string{"id", "class", "name", "src"}) {
			if img := firstDescendant(a, "img"); img != nil {
				return img
			}
		}
	}
	return nil
}

func hasCoverAttr(n *html.Node, keys []string) bool {
	for _, key := range keys {
		if strings.Contains(strings.ToLower(attr(n, key)), "cover") {
			return true
		}
	}
	return false
}

func firstDescendant(root *html.Node, tag string) *html.Node {
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == tag {
			return c
		}
		if found := firstDescendant(c, tag); found != nil {
			return found
		}
	}
	return nil
}

var voidElements = map[string]struct{}{
	"area": {}, "base": {}, "br": {}, "col": {}, "embed": {}, "hr": {},
	"img": {}, "input": {}, "link": {}, "meta": {}, "param": {},
	"source": {}, "track": {}, "wbr": {},
}

// renderXHTML serializes a node as XML-flavored XHTML: void elements are
// self-closed and text/attributes are XML-escaped.
func renderXHTML(b *strings.Builder, n *html.Node) error {
	switch n.Type {
	case html.DocumentNode:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if err := renderXHTML(b, c); err != nil {
				return err
			}
		}
		return nil
	case html.DoctypeNode:
		b.WriteString("<!DOCTYPE ")
		b.WriteString(n.Data)
		b.WriteString(">")
		return nil
	case html.CommentNode:
		b.WriteString("<!--")
		b.WriteString(n.Data)
		b.WriteString("-->")
		return nil
	case html.TextNode:
		b.WriteString(xmlEscapeText(n.Data))
		return nil
	case html.RawNode:
		b.WriteString(n.Data)
		return nil
	case html.ElementNode:
		// Fall through to element serialization.
	default:
		return nil
	}

	b.WriteByte('<')
	b.WriteString(n.Data)
	for _, a := range n.Attr {
		b.WriteByte(' ')
		if a.Namespace != "" {
			b.WriteString(a.Namespace)
			b.WriteByte(':')
		}
		b.WriteString(a.Key)
		b.WriteString(`="`)
		b.WriteString(xmlEscapeAttr(a.Val))
		b.WriteByte('"')
	}
	if n.FirstChild == nil {
		b.WriteString("/>")
		return nil
	}
	if _, ok := voidElements[n.Data]; ok {
		b.WriteString("/>")
		return nil
	}
	b.WriteByte('>')
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if err := renderXHTML(b, c); err != nil {
			return err
		}
	}
	b.WriteString("</")
	b.WriteString(n.Data)
	b.WriteByte('>')
	return nil
}

func renderXHTMLBytes(n *html.Node) ([]byte, error) {
	var b strings.Builder
	if err := renderXHTML(&b, n); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}
