package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type API struct {
	client  *Client
	display *Display
	bookID  string
	base    string
}

func newAPI(client *Client, display *Display, bookID string) *API {
	return &API{
		client:  client,
		display: display,
		bookID:  bookID,
		base:    client.baseStr,
	}
}

func (a *API) CheckLogin(ctx context.Context) error {
	resp, err := a.client.Get(ctx, a.base+profilePath, acceptDefault, false)
	if err != nil {
		return a.display.Fatal("Login: unable to reach Safari Books Online. Try again...")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	a.client.display.SetLastRequest(RequestRecord{
		URL:     resp.Request.URL.String(),
		Status:  resp.StatusCode,
		Headers: headersString(resp.Header),
		Body:    truncateString(string(body), 4096),
	})
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusForbidden && isAkamaiBlock(resp, body) {
			return a.display.FatalKeep("Login: " + cdnBlockedMsg)
		}
		return a.display.Fatal("Authentication issue: unable to access profile page.")
	}
	if strings.Contains(string(body), `"user_type":"Expired"`) {
		return a.display.Fatal("Authentication issue: account subscription expired.")
	}
	a.display.Info("Successfully authenticated.", true)
	return nil
}

func (a *API) BookInfo(ctx context.Context) (BookInfo, error) {
	epubURL := a.base + "/api/v2/epubs/urn:orm:book:" + a.bookID + "/"
	payload, err := a.client.GetJSON(ctx, epubURL, "book info")
	if err != nil {
		return BookInfo{}, err
	}
	epub, ok := payload.(map[string]any)
	if !ok {
		return BookInfo{}, a.display.Fatal(a.client.apiError(payload))
	}
	if _, ok := epub["title"]; !ok {
		return BookInfo{}, a.display.Fatal(a.client.apiError(epub))
	}

	authors := []Name{}
	publishers := []Name{}
	subjects := []Name{}
	description := ""
	webURL := a.base + "/library/view/-/" + a.bookID + "/"

	metaURL := a.base + "/api/v2/metadata/?ourn=urn%3Aorm%3Abook%3A" + a.bookID + "&limit=1"
	metaPayload, err := a.client.GetJSON(ctx, metaURL, "book metadata")
	if err != nil {
		return BookInfo{}, err
	}
	if meta, ok := metaPayload.(map[string]any); ok {
		if results := asSlice(meta["results"]); len(results) > 0 {
			if m0, ok := results[0].(map[string]any); ok {
				if desc, ok := m0["description"].(map[string]any); ok {
					description = asString(desc["text/html"])
				}
				if talent, ok := m0["talent"].(map[string]any); ok {
					for _, c := range asSlice(talent["contributors"]) {
						if obj, ok := c.(map[string]any); ok {
							if name := asString(obj["name"]); name != "" {
								authors = append(authors, Name{Name: name})
							}
						}
					}
				}
				for _, p := range asSlice(m0["publishers"]) {
					if obj, ok := p.(map[string]any); ok {
						if name := asString(obj["name"]); name != "" {
							publishers = append(publishers, Name{Name: name})
						}
					}
				}
				if w := asString(m0["web_url"]); w != "" {
					webURL = joinURL(a.base, w)
				}
				for _, t := range asSlice(m0["topics"]) {
					if obj, ok := t.(map[string]any); ok {
						if name := asString(obj["name"]); name != "" {
							subjects = append(subjects, Name{Name: name})
						}
					}
				}
			}
		}
	}

	if len(authors) == 0 {
		talentURL := a.base + "/api/v1/talent/work/urn:orm:book:" + a.bookID
		talentPayload, err := a.client.GetJSON(ctx, talentURL, "book talent")
		if err != nil {
			return BookInfo{}, err
		}
		for _, c := range asSlice(talentPayload) {
			if obj, ok := c.(map[string]any); ok {
				if name := asString(obj["name"]); name != "" {
					authors = append(authors, Name{Name: name})
				}
			}
		}
	}

	if description == "" {
		if descs, ok := epub["descriptions"].(map[string]any); ok {
			description = asString(descs["text/html"])
			if description == "" {
				description = asString(descs["text/plain"])
			}
		}
	}

	info := BookInfo{
		Title:       mapStringDefault(epub, "title", "n/a"),
		Authors:     authors,
		Identifier:  mapStringDefault(epub, "identifier", a.bookID),
		ISBN:        mapStringDefault(epub, "isbn", a.bookID),
		Publishers:  publishers,
		Rights:      "Copyright (c) O'Reilly Media, Inc.",
		Description: description,
		Issued:      mapStringDefault(epub, "publication_date", "n/a"),
		WebURL:      webURL,
		Subjects:    subjects,
		Language:    mapStringDefault(epub, "language", "en"),
		Cover:       a.base + "/api/v2/epubs/urn:orm:book:" + a.bookID + "/files/assets/cover.png",
	}
	if len(info.Authors) == 0 {
		info.Authors = []Name{{Name: "n/a"}}
	}
	if len(info.Publishers) == 0 {
		info.Publishers = []Name{{Name: "n/a"}}
	}
	if info.Description == "" {
		info.Description = "n/a"
	}
	return info, nil
}

func (a *API) Chapters(ctx context.Context) ([]Chapter, error) {
	spineURL := a.base + "/api/v2/epubs/urn:orm:book:" + a.bookID + "/spine/?limit=100"
	spine, err := a.fetchPaginated(ctx, spineURL, "book chapters")
	if err != nil {
		return nil, err
	}
	if len(spine) == 0 {
		return nil, a.display.Fatal("API: unable to retrieve book chapters.")
	}

	chaptersURL := a.base + "/api/v2/epub-chapters/?epub_identifier=urn:orm:book:" + a.bookID + "&limit=100"
	detailsList, err := a.fetchPaginated(ctx, chaptersURL, "book chapter details")
	if err != nil {
		return nil, err
	}
	detailsByOurn := make(map[string]map[string]any, len(detailsList))
	for _, detail := range detailsList {
		if ourn := asString(detail["ourn"]); ourn != "" {
			detailsByOurn[ourn] = detail
		}
	}

	filesBase := strings.TrimRight(a.base+"/api/v2/epubs/urn:orm:book:"+a.bookID+"/files/", "/")
	result := make([]Chapter, 0, len(spine))
	for _, entry := range spine {
		ourn := asString(entry["ourn"])
		referenceID := asString(entry["reference_id"])
		filePath := pathFromReference(referenceID, ourn)
		filename := basename(filePath)
		if filename == "" {
			continue
		}
		title := asStringDefault(entry["title"], filename)
		detail := detailsByOurn[ourn]
		contentURL := asString(detail["content_url"])
		if contentURL == "" {
			contentURL = filesBase + "/" + filePath
		}
		var images []string
		var stylesheets []string
		if related, ok := detail["related_assets"].(map[string]any); ok {
			for _, img := range asSlice(related["images"]) {
				if s := asString(img); s != "" {
					images = append(images, s)
				}
			}
			for _, sheet := range asSlice(related["stylesheets"]) {
				if obj, ok := sheet.(map[string]any); ok {
					if u := asString(obj["url"]); u != "" {
						stylesheets = append(stylesheets, u)
					}
				} else if s := asString(sheet); s != "" {
					stylesheets = append(stylesheets, s)
				}
			}
		}
		result = append(result, Chapter{
			Filename:     filename,
			Title:        title,
			ContentURL:   contentURL,
			AssetBaseURL: filesBase,
			Images:       images,
			Stylesheets:  stylesheets,
			SiteStyles:   nil,
		})
	}

	// Keep cover chapters first, in their original relative order.
	return orderChapters(result), nil
}

// orderChapters moves spine entries whose filename or title mentions a cover
// to the front, preserving relative order (Python's get_book_chapters does
// the same so the cover is parsed as the first page).
func orderChapters(result []Chapter) []Chapter {
	covers := make([]Chapter, 0, 2)
	others := make([]Chapter, 0, len(result))
	for _, ch := range result {
		if strings.Contains(strings.ToLower(ch.Filename), "cover") ||
			strings.Contains(strings.ToLower(ch.Title), "cover") {
			covers = append(covers, ch)
		} else {
			others = append(others, ch)
		}
	}
	return append(covers, others...)
}

func (a *API) fetchPaginated(ctx context.Context, rawURL, what string) ([]map[string]any, error) {
	var results []map[string]any
	current := rawURL
	for current != "" {
		payload, err := a.client.GetJSON(ctx, current, what)
		if err != nil {
			return nil, err
		}
		if list, ok := payload.([]any); ok {
			for _, item := range list {
				if obj, ok := item.(map[string]any); ok {
					results = append(results, obj)
				}
			}
			break
		}
		obj, ok := payload.(map[string]any)
		if !ok {
			return nil, a.display.Fatal("API: unexpected " + what + " format.")
		}
		for _, item := range asSlice(obj["results"]) {
			if m, ok := item.(map[string]any); ok {
				results = append(results, m)
			}
		}
		next := asString(obj["next"])
		if next == "" {
			break
		}
		current = joinURL(current, next)
	}
	return results, nil
}

// TableOfContents builds the NCX document with book metadata.
func (a *API) TableOfContents(ctx context.Context, info BookInfo) (string, error) {
	tocURL := a.base + "/api/v2/epubs/urn:orm:book:" + a.bookID + "/table-of-contents/"
	payload, _, err := a.client.GetJSONRaw(ctx, tocURL)
	const retryMsg = "API: unable to retrieve book chapters. " +
		"Don't delete any files, just run again this program in order to complete the `.epub` creation!"
	if err != nil || payload == nil {
		return "", a.display.Fatal(retryMsg)
	}

	var toc []any
	switch value := payload.(type) {
	case map[string]any:
		if results, ok := value["results"]; ok {
			toc = asSlice(results)
		} else if len(value) == 1 {
			return "", a.display.Fatal(a.client.apiError(value) + " " + retryMsg)
		} else {
			return "", a.display.Fatal("API: unexpected table-of-contents format.")
		}
	case []any:
		toc = value
	default:
		return "", a.display.Fatal("API: unexpected table-of-contents format.")
	}

	navmap, _, maxDepth := parseTOC(toc)
	isbn := info.ISBN
	if isbn == "" {
		isbn = a.bookID
	}
	return fmt.Sprintf(tocNCXTemplate,
		htmlEscape(isbn),
		maxDepth,
		htmlEscape(info.Title),
		htmlEscape(joinNames(info.Authors)),
		navmap,
	), nil
}

func (c *Client) apiError(payload any) string {
	detail := ""
	rawSuffix := ""
	switch value := payload.(type) {
	case map[string]any:
		d := firstTruthy(value["detail"], value["message"])
		if d != nil {
			detail = pythonStr(d)
			rawSuffix = detail
		}
	case string:
		detail = value
		rawSuffix = strings.TrimSpace(value)
	default:
		detail = pythonStr(payload)
	}

	message := "API: "
	if detail != "" && (strings.Contains(detail, "Not found") ||
		strings.Contains(detail, "Not Found") ||
		strings.Contains(detail, "No EpubArchive")) {
		message += "book's not present in Safari Books Online.\n" +
			"    The book identifier is the digits that you can find in the URL:\n" +
			"    `" + defaultBaseURL + "/library/view/book-name/XXXXXXXXXXXXX/`"
		return message
	}

	_ = os.Remove(c.cookiesPath)
	suffix := ""
	if rawSuffix != "" {
		suffix = " (" + truncateString(rawSuffix, 200) + ")"
	}
	message += "Out-of-Session" + suffix + ".\n" +
		shYellow + "[+]" + shDefault +
		" Your session expired. Re-export `cookies.json` from your logged-in" +
		" browser (see INSTRUCTIONS.md, or run `python3 retrieve_cookies.py`)" +
		" and try again."
	return message
}

func pathFromReference(referenceID, ourn string) string {
	if referenceID != "" && strings.Contains(referenceID, "-/") {
		parts := strings.SplitN(referenceID, "-/", 2)
		return strings.TrimLeft(parts[1], "/")
	}
	if referenceID != "" {
		return strings.TrimLeft(referenceID, "/")
	}
	if ourn != "" {
		parts := strings.Split(ourn, ":")
		return strings.TrimLeft(parts[len(parts)-1], "/")
	}
	return ""
}

func filenameFromReference(referenceID, ourn string) string {
	return basename(pathFromReference(referenceID, ourn))
}

func basename(path string) string {
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		return path[i+1:]
	}
	return path
}

func asSlice(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return nil
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return pythonStr(v)
}

func asStringDefault(v any, fallback string) string {
	if v == nil {
		return fallback
	}
	if s, ok := v.(string); ok {
		return s
	}
	return pythonStr(v)
}

// mapStringDefault follows dict.get(key, fallback) followed by the original
// None -> "n/a" normalization pass.
func mapStringDefault(m map[string]any, key, fallback string) string {
	v, ok := m[key]
	if !ok {
		return fallback
	}
	if v == nil {
		return "n/a"
	}
	return asString(v)
}

func firstTruthy(values ...any) any {
	for _, v := range values {
		if pythonTruthy(v) {
			return v
		}
	}
	return nil
}

func pythonTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0
	case json.Number:
		f, err := x.Float64()
		return err != nil || f != 0
	case []any:
		return len(x) != 0
	case map[string]any:
		return len(x) != 0
	default:
		return true
	}
}

func intFromAny(v any, fallback int) int {
	switch x := v.(type) {
	case nil:
		return fallback
	case json.Number:
		n, err := strconv.Atoi(string(x))
		if err == nil {
			return n
		}
		f, err := strconv.ParseFloat(string(x), 64)
		if err == nil {
			return int(f)
		}
		return fallback
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		if err != nil {
			return fallback
		}
		return n
	case float64:
		return int(x)
	case int:
		return x
	default:
		return fallback
	}
}

func truncateString(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n])
}

func joinURL(base, ref string) string {
	b, err := url.Parse(base)
	if err != nil {
		return ref
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return b.ResolveReference(r).String()
}

func isAbsoluteURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host != ""
}
