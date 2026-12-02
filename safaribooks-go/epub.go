package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const base01HTML = "<!DOCTYPE html>\n" +
	"<html lang=\"en\" xml:lang=\"en\" xmlns=\"http://www.w3.org/1999/xhtml\"" +
	" xmlns:xsi=\"http://www.w3.org/2001/XMLSchema-instance\"" +
	" xsi:schemaLocation=\"http://www.w3.org/2002/06/xhtml2/ http://www.w3.org/MarkUp/SCHEMA/xhtml2.xsd\"" +
	" xmlns:epub=\"http://www.idpf.org/2007/ops\">\n" +
	"<head>\n" +
	"%s\n" +
	"<style type=\"text/css\">" +
	"body{margin:1em;background-color:transparent!important;}" +
	"#sbo-rt-content *{text-indent:0pt!important;}#sbo-rt-content .bq{margin-right:1em!important;}"

const kindleHTML = "#sbo-rt-content *{word-wrap:break-word!important;" +
	"word-break:break-word!important;}#sbo-rt-content table,#sbo-rt-content pre" +
	"{overflow-x:unset!important;overflow:unset!important;" +
	"overflow-y:unset!important;white-space:pre-wrap!important;}"

const base02HTML = "</style>" +
	"</head>\n" +
	"<body>%s</body>\n</html>"

const coverPageCSS = "<style>" +
	"body{display:table;position:absolute;margin:0!important;height:100%;width:100%;}" +
	"#Cover{display:table-cell;vertical-align:middle;text-align:center;}" +
	"img{height:90vh;margin-left:auto;margin-right:auto;}" +
	"</style>"

const containerXML = "<?xml version=\"1.0\"?>" +
	"<container version=\"1.0\" xmlns=\"urn:oasis:names:tc:opendocument:xmlns:container\">" +
	"<rootfiles>" +
	"<rootfile full-path=\"OEBPS/content.opf\" media-type=\"application/oebps-package+xml\" />" +
	"</rootfiles>" +
	"</container>"

const mimetypeContent = "application/epub+zip"

func composePage(pageCSS string, content []byte, kindle bool) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, base01HTML, pageCSS)
	if kindle {
		b.WriteString(kindleHTML)
	}
	fmt.Fprintf(&b, base02HTML, content)
	return b.Bytes()
}

func pageCSS(refs []string, index map[string]int, inline []string, isCover bool) string {
	if isCover {
		return coverPageCSS
	}
	var b strings.Builder
	for _, ref := range refs {
		i, ok := index[ref]
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "<link href=\"Styles/Style%02d.css\" rel=\"stylesheet\" type=\"text/css\" />\n", i)
	}
	for _, style := range inline {
		b.WriteString(style)
	}
	return b.String()
}

func savePageHTML(path, filename, pageCSS string, content []byte, kindle bool) error {
	data := composePage(pageCSS, content, kindle)
	return writeFileAtomic(filepath.Join(path, "OEBPS", filename), data)
}

func stripLastDotSegment(name string) string {
	parts := strings.Split(name, ".")
	return strings.Join(parts[:len(parts)-1], "")
}

func fileExtension(name string) string {
	parts := strings.Split(name, ".")
	if len(parts) <= 1 {
		return name
	}
	return parts[len(parts)-1]
}

// createContentOPF builds OEBPS/content.opf. imageNames are the actual file
// names found in OEBPS/Images; cssCount is the number of stylesheets the
// chapter pages reference.
func createContentOPF(info BookInfo, chapters []Chapter, cover string, cssCount int, imageNames []string) string {
	var manifest strings.Builder
	spineItems := make([]string, 0, len(chapters))
	for _, ch := range chapters {
		filename := strings.ReplaceAll(ch.Filename, ".html", ".xhtml")
		itemID := htmlEscape(stripLastDotSegment(filename))
		fmt.Fprintf(&manifest, "<item id=\"%s\" href=\"%s\" media-type=\"application/xhtml+xml\" />\n",
			itemID, htmlEscape(filename))
		spineItems = append(spineItems, "<itemref idref=\""+itemID+"\"/>")
	}

	sortedImages := append([]string(nil), imageNames...)
	sort.Strings(sortedImages)
	for _, image := range sortedImages {
		extension := fileExtension(image)
		media := extension
		if strings.Contains(extension, "jp") {
			media = "jpeg"
		}
		fmt.Fprintf(&manifest, "<item id=\"%s\" href=\"Images/%s\" media-type=\"image/%s\" />\n",
			htmlEscape("img_"+stripLastDotSegment(image)), htmlEscape(image), htmlEscape(media))
	}
	for i := 0; i < cssCount; i++ {
		fmt.Fprintf(&manifest, "<item id=\"style_%02d\" href=\"Styles/Style%02d.css\" media-type=\"text/css\" />\n", i, i)
	}

	var authors strings.Builder
	for _, aut := range info.Authors {
		name := htmlEscape(aut.Name)
		fmt.Fprintf(&authors, "<dc:creator opf:file-as=\"%s\" opf:role=\"aut\">%s</dc:creator>\n", name, name)
	}
	var subjects []string
	for _, sub := range info.Subjects {
		subjects = append(subjects, "<dc:subject>"+htmlEscape(sub.Name)+"</dc:subject>")
	}
	subjectsXML := strings.Join(subjects, "\n")
	publishers := make([]string, 0, len(info.Publishers))
	for _, pub := range info.Publishers {
		publishers = append(publishers, htmlEscape(pub.Name))
	}

	coverName := cover
	if coverName == "" {
		coverName = "cover"
	}
	coverHref := ""
	if len(chapters) > 0 {
		coverHref = strings.ReplaceAll(chapters[0].Filename, ".html", ".xhtml")
	}

	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n")
	b.WriteString("<package xmlns=\"http://www.idpf.org/2007/opf\" unique-identifier=\"bookid\" version=\"2.0\" >\n")
	b.WriteString("<metadata xmlns:dc=\"http://purl.org/dc/elements/1.1/\"  xmlns:opf=\"http://www.idpf.org/2007/opf\">\n")
	fmt.Fprintf(&b, "<dc:title>%s</dc:title>\n", htmlEscape(info.Title))
	b.WriteString(authors.String())
	fmt.Fprintf(&b, "<dc:description>%s</dc:description>\n", htmlEscape(info.Description))
	b.WriteString(subjectsXML)
	fmt.Fprintf(&b, "<dc:publisher>%s</dc:publisher>\n", strings.Join(publishers, ", "))
	fmt.Fprintf(&b, "<dc:rights>%s</dc:rights>\n", htmlEscape(info.Rights))
	b.WriteString("<dc:language>en-US</dc:language>\n")
	fmt.Fprintf(&b, "<dc:date>%s</dc:date>\n", info.Issued)
	fmt.Fprintf(&b, "<dc:identifier id=\"bookid\">%s</dc:identifier>\n", info.ISBN)
	fmt.Fprintf(&b, "<meta name=\"cover\" content=\"%s\"/>\n", htmlEscape(coverName))
	b.WriteString("</metadata>\n")
	b.WriteString("<manifest>\n")
	b.WriteString("<item id=\"ncx\" href=\"toc.ncx\" media-type=\"application/x-dtbncx+xml\" />\n")
	b.WriteString(manifest.String())
	b.WriteString("</manifest>\n")
	fmt.Fprintf(&b, "<spine toc=\"ncx\">\n%s</spine>\n", strings.Join(spineItems, "\n"))
	fmt.Fprintf(&b, "<guide><reference href=\"%s\" title=\"Cover\" type=\"cover\" /></guide>\n", htmlEscape(coverHref))
	b.WriteString("</package>")
	return b.String()
}

// writeEPUB zips BOOK_PATH into <id>.epub with the EPUB-required stored
// mimetype entry first. The archive is written to a temp file and renamed.
func writeEPUB(bookPath, bookID string) (string, error) {
	finalPath := filepath.Join(bookPath, bookID+".epub")
	tmp, err := os.CreateTemp(bookPath, ".safaribooks-epub-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		_ = tmp.Close()
		if !success {
			_ = os.Remove(tmpName)
		}
	}()

	buffered := bufio.NewWriterSize(tmp, 1<<20)
	zw := zip.NewWriter(buffered)

	mtHeader := &zip.FileHeader{Name: "mimetype", Method: zip.Store}
	mtHeader.SetMode(0o644)
	mtHeader.Modified = time.Now()
	mtHeader.CRC32 = crc32.ChecksumIEEE([]byte(mimetypeContent))
	mtHeader.CompressedSize64 = uint64(len(mimetypeContent))
	mtHeader.UncompressedSize64 = uint64(len(mimetypeContent))
	mt, err := zw.CreateRaw(mtHeader)
	if err != nil {
		return "", err
	}
	if _, err := io.WriteString(mt, mimetypeContent); err != nil {
		return "", err
	}

	walkErr := filepath.WalkDir(bookPath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(bookPath, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "mimetype" || strings.HasPrefix(filepath.Base(rel), ".safaribooks-") {
			return nil
		}
		if rel == bookID+".epub" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = rel
		header.Method = zip.Deflate
		writer, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(writer, f)
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if walkErr != nil {
		_ = zw.Close()
		return "", walkErr
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	if err := buffered.Flush(); err != nil {
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return "", err
	}
	_ = os.Remove(finalPath)
	if err := os.Rename(tmpName, finalPath); err != nil {
		return "", err
	}
	success = true
	return finalPath, nil
}

func writeTextAtomic(path, content string) error {
	return writeFileAtomic(path, []byte(content))
}

// writeFileAtomic writes path via a temp file in the same directory and a
// rename, so an interrupted run never leaves a truncated chapter or manifest
// that resume mode would happily skip.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".safaribooks-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		_ = tmp.Close()
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	_ = os.Remove(path)
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	ok = true
	return nil
}
