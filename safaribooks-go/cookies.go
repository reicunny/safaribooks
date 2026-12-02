package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// loadCookiesFile accepts the two formats the original project accepts:
//
//	{"orm-jwt": "...", ...}
//	[{"name": "orm-jwt", "value": "..."}, ...]
//
// It also tolerates a UTF-8 BOM and a doubly-stringified JSON object, which
// is what happens when console output is pasted with outer quotes.
func loadCookiesFile(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("unable to read `%s`: %w", path, err)
	}

	text := strings.TrimPrefix(string(raw), "\ufeff")
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("`%s` is empty", path)
	}

	// file contains '"{\"orm-jwt\": ...}"'
	if len(text) >= 2 && text[0] == '"' && text[len(text)-1] == '"' && strings.Contains(text, "orm-jwt") {
		var inner string
		if err := json.Unmarshal([]byte(text), &inner); err == nil {
			text = inner
		}
	}

	var data any
	if err := decodeJSONValue(text, &data); err != nil {
		return nil, fmt.Errorf(
			"invalid JSON in `%s`: %v\n"+
				"    This usually means the console output was truncated while copying\n"+
				"    (e.g. `Unterminated string ... char 3144` means the file ends mid-value).\n"+
				"    Re-copy the full console output (use right-click > Copy, not manual\n"+
				"    selection), or use the Blob-download snippet from issue #358, or run\n"+
				"    `python3 retrieve_cookies.py` instead. Validate with:\n"+
				"        python3 -m json.tool cookies.json", path, err)
	}

	cookies := make(map[string]string)
	switch value := data.(type) {
	case map[string]any:
		for name, v := range value {
			if name == "" {
				continue
			}
			cookies[name] = pythonStr(v)
		}
	case []any:
		for _, entry := range value {
			obj, ok := entry.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("unsupported list entry in `%s`: %s\n"+
					"    Expected [{\"name\": ..., \"value\": ...}, ...] or {\"name\": value}.",
					path, jsonPreview(entry))
			}
			name, ok := obj["name"]
			if !ok {
				return nil, fmt.Errorf("unsupported list entry in `%s`: %s\n"+
					"    Expected [{\"name\": ..., \"value\": ...}, ...] or {\"name\": value}.",
					path, jsonPreview(entry))
			}
			nameStr := pythonStr(name)
			if nameStr == "" {
				continue
			}
			value, ok := obj["value"]
			if !ok {
				cookies[nameStr] = ""
			} else {
				cookies[nameStr] = pythonStr(value)
			}
		}
	default:
		return nil, fmt.Errorf("unsupported format in `%s`: expected a JSON object or a name/value list.", path)
	}

	if len(cookies) == 0 {
		return nil, fmt.Errorf("no usable cookies found in `%s`", path)
	}
	return cookies, nil
}

func jsonPreview(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

// pythonStr mirrors the str() conversions the Python data path relies on.
func pythonStr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case json.Number:
		return x.String()
	case float64:
		return trimFloat(x)
	case int:
		return fmt.Sprintf("%d", x)
	case int64:
		return fmt.Sprintf("%d", x)
	default:
		return fmt.Sprintf("%v", x)
	}
}

func trimFloat(f float64) string {
	s := fmt.Sprintf("%v", f)
	return s
}
