package main

import (
	"fmt"
	"strings"
)

const tocNCXTemplate = `<?xml version="1.0" encoding="utf-8" standalone="no" ?>
<!DOCTYPE ncx PUBLIC "-//NISO//DTD ncx 2005-1//EN" "http://www.daisy.org/z3986/2005/ncx-2005-1.dtd">
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">
<head>
<meta content="ID:ISBN:%s" name="dtb:uid"/>
<meta content="%d" name="dtb:depth"/>
<meta content="0" name="dtb:totalPageCount"/>
<meta content="0" name="dtb:maxPageNumber"/>
</head>
<docTitle><text>%s</text></docTitle>
<docAuthor><text>%s</text></docAuthor>
<navMap>%s</navMap>
</ncx>`

func parseTOC(entries []any) (navmap string, count, maxDepth int) {
	var b strings.Builder
	walkTOC(entries, &b, &count, &maxDepth)
	return b.String(), count, maxDepth
}

func walkTOC(entries []any, b *strings.Builder, count, maxDepth *int) {
	for _, raw := range entries {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if _, hasLabel := entry["label"]; !hasLabel {
			entry = normalizeTOCEntry(entry)
		}
		*count = *count + 1

		depth := intFromAny(entry["depth"], 1)
		if depth > *maxDepth {
			*maxDepth = depth
		}

		nodeID := firstTruthy(entry["fragment"], entry["id"])
		nodeIDStr := ""
		if nodeID != nil {
			nodeIDStr = pythonStr(nodeID)
		}
		if nodeIDStr == "" {
			nodeIDStr = fmt.Sprintf("ch%d", *count)
		}

		href := asString(entry["href"])
		filename := basename(strings.ReplaceAll(href, ".html", ".xhtml"))
		fragment := asString(entry["fragment"])
		contentSrc := filename
		if fragment != "" && !strings.Contains(filename, "#") {
			if filename != "" {
				contentSrc = filename + "#" + fragment
			} else {
				contentSrc = "#" + fragment
			}
		}

		fmt.Fprintf(b, "<navPoint id=\"%s\" playOrder=\"%d\">"+
			"<navLabel><text>%s</text></navLabel>"+
			"<content src=\"%s\"/>",
			htmlEscape(nodeIDStr), *count,
			htmlEscape(asString(entry["label"])), htmlEscape(contentSrc))

		if children := asSlice(entry["children"]); len(children) > 0 {
			walkTOC(children, b, count, maxDepth)
		}
		b.WriteString("</navPoint>\n")
	}
}

// normalizeTOCEntry converts v2 (title/reference_id/ourn) entries to the
// label/href/id shape used by the NCX writer. v1 entries pass through.
func normalizeTOCEntry(entry map[string]any) map[string]any {
	if _, ok := entry["label"]; ok {
		return entry
	}
	if _, ok := entry["href"]; ok {
		return entry
	}
	if _, ok := entry["id"]; ok {
		return entry
	}

	referenceID := asString(entry["reference_id"])
	filename := referenceID
	if strings.Contains(referenceID, "/") {
		filename = basename(referenceID)
	}
	if filename == "" {
		if ourn := asString(entry["ourn"]); ourn != "" {
			parts := strings.Split(ourn, ":")
			filename = parts[len(parts)-1]
		}
	}

	label := filename
	if v, ok := entry["title"]; ok {
		label = asString(v)
	}
	href := filename
	if href == "" {
		href = "index.html"
	}
	nodeID := asString(entry["ourn"])
	if nodeID == "" {
		nodeID = asString(entry["fragment"])
	}
	if nodeID == "" {
		nodeID = filename
	}

	children := make([]any, 0)
	for _, child := range asSlice(entry["children"]) {
		if childMap, ok := child.(map[string]any); ok {
			children = append(children, normalizeTOCEntry(childMap))
		}
	}

	depth := entry["depth"]
	if depth == nil {
		depth = 1
	}
	return map[string]any{
		"depth":    depth,
		"label":    label,
		"href":     href,
		"fragment": asString(entry["fragment"]),
		"id":       nodeID,
		"children": children,
	}
}
