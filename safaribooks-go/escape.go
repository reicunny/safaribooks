package main

import (
	"runtime"
	"strings"
)

// htmlEscape matches Python's html.escape(..., quote=True).
func htmlEscape(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&#x27;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// xmlEscapeText is the text-node escaping used by the XHTML serializer.
func xmlEscapeText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '\r':
			b.WriteString("&#13;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// xmlEscapeAttr escapes an attribute value for XHTML.
func xmlEscapeAttr(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\n':
			b.WriteString("&#10;")
		case '\r':
			b.WriteString("&#13;")
		case '\t':
			b.WriteString("&#9;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// escapeDirname mirrors SafariBooks.escape_dirname. On Linux the ":" branch
// does not replace the colon with a comma; the generic replacement below
// still turns it into an underscore, which is the behavior of the original.
func escapeDirname(dirname string, cleanSpace bool) string {
	if i := strings.IndexByte(dirname, ':'); i >= 0 {
		if i > 15 {
			dirname = dirname[:i]
		} else if runtime.GOOS == "windows" {
			dirname = strings.ReplaceAll(dirname, ":", ",")
		}
	}
	const forbidden = "~#%&*{}\\<>?/`'\"|+:"
	var b strings.Builder
	b.Grow(len(dirname))
	for _, r := range dirname {
		if strings.ContainsRune(forbidden, r) {
			b.WriteByte('_')
		} else {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if cleanSpace {
		out = strings.ReplaceAll(out, " ", "")
	}
	return out
}

// cleanBookTitle reproduces:
//
//	"".join(escape_dirname(title).split(",")[:2]) + " (id)"
func cleanBookTitle(title, id string) string {
	parts := strings.Split(escapeDirname(title, false), ",")
	if len(parts) > 2 {
		parts = parts[:2]
	}
	return strings.Join(parts, "") + " (" + id + ")"
}

// pathSuffix mirrors pathlib.Path(url).suffix[1:] closely enough for the
// image-extension checks used by link rewriting.
func pathSuffix(raw string) string {
	cut := strings.LastIndexAny(raw, "/\\")
	name := raw
	if cut >= 0 {
		name = raw[cut+1:]
	}
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 || dot == len(name)-1 {
		return ""
	}
	return name[dot+1:]
}

func isImageLink(raw string) bool {
	switch strings.ToLower(pathSuffix(raw)) {
	case "jpg", "jpeg", "png", "gif":
		return true
	}
	return false
}
