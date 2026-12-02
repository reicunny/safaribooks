package main

import (
	"archive/zip"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComposePage(t *testing.T) {
	page := string(composePage("<link href=\"Styles/Style00.css\" />\n", []byte("<p>hi</p>"), false))
	if !strings.Contains(page, "<body><p>hi</p></body>") {
		t.Fatalf("content missing: %s", page)
	}
	if !strings.Contains(page, "body{margin:1em;") {
		t.Fatalf("base CSS missing: %s", page)
	}
	kindle := string(composePage("", []byte("x"), true))
	if !strings.Contains(kindle, "word-wrap:break-word") {
		t.Fatalf("kindle CSS missing: %s", kindle)
	}
}

func TestCreateContentOPF(t *testing.T) {
	info := BookInfo{
		Title:       "A & B",
		Authors:     []Name{{Name: "Władysław Homenda"}},
		ISBN:        "9783112223772",
		Publishers:  []Name{{Name: "De Gruyter"}},
		Rights:      "Copyright",
		Description: "<p>desc</p>",
		Issued:      "2025-01-01",
		Subjects:    []Name{{Name: "Math"}},
	}
	chapters := []Chapter{{Filename: "chapter-1.html"}, {Filename: "chapter-2.html"}}
	opf := createContentOPF(info, chapters, "Images/default_cover.png", 2, []string{"b.png", "a.jpg"})
	for _, check := range []string{
		"<dc:title>A &amp; B</dc:title>",
		"Władysław Homenda",
		`<dc:identifier id="bookid">9783112223772</dc:identifier>`,
		`<meta name="cover" content="Images/default_cover.png"/>`,
		`<item id="chapter-1" href="chapter-1.xhtml" media-type="application/xhtml+xml" />`,
		`<itemref idref="chapter-2"/>`,
		`<item id="img_a" href="Images/a.jpg" media-type="image/jpeg" />`,
		`<item id="style_01" href="Styles/Style01.css" media-type="text/css" />`,
		`<reference href="chapter-1.xhtml" title="Cover" type="cover" />`,
	} {
		if !strings.Contains(opf, check) {
			t.Fatalf("OPF missing %q:\n%s", check, opf)
		}
	}
}

func TestWriteEPUBMimetypeFirstAndStored(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "OEBPS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mimetype"), []byte(mimetypeContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "OEBPS", "content.opf"), []byte("<package/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A stale output file must not be included in the new archive.
	stale := filepath.Join(dir, "123.epub")
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := writeEPUB(dir, "123")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 30 {
		t.Fatal("epub too small")
	}
	if string(raw[0:4]) != "PK\x03\x04" {
		t.Fatal("missing local file header")
	}
	method := binary.LittleEndian.Uint16(raw[8:10])
	if method != 0 {
		t.Fatalf("mimetype method = %d, want store", method)
	}
	nameLen := int(binary.LittleEndian.Uint16(raw[26:28]))
	extraLen := int(binary.LittleEndian.Uint16(raw[28:30]))
	if nameLen != len("mimetype") {
		t.Fatalf("first entry is not mimetype: nameLen=%d", nameLen)
	}
	if got := string(raw[30 : 30+nameLen]); got != "mimetype" {
		t.Fatalf("first entry = %q", got)
	}
	if extraLen != 0 {
		t.Fatalf("mimetype has extra fields: %d", extraLen)
	}

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	if !names["mimetype"] || !names["OEBPS/content.opf"] {
		t.Fatalf("archive entries missing: %#v", names)
	}
	if names["123.epub"] {
		t.Fatal("stale output EPUB was included in the archive")
	}
}
