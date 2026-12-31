package egress

import (
	"bytes"
	"encoding/json"
	"html"
	"regexp"
	"strings"
)

// Public settings can contain standalone links, HTML and inline scripts.
// Inspect destinations, not a merchant's free text or a substring of its URL.
var embeddedURL = regexp.MustCompile("(?i)(?:https?:|tg:)?//[^\\s\"'<>\x60]+")

func blockedText(text string) bool {
	text = strings.ReplaceAll(html.UnescapeString(text), "\\/", "/")
	for _, link := range embeddedURL.FindAllString(text, -1) {
		if BlockedURL(link) {
			return true
		}
	}
	return false
}

// PublicConfig returns an independent display copy and reports whether any
// destination was withheld. Walk the actual JSON representation so cached,
// typed and reseller-provided fields are covered without altering saved data.
func PublicConfig(input any) (map[string]any, bool, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, false, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var out map[string]any
	if err := decoder.Decode(&out); err != nil {
		return nil, false, err
	}
	if out == nil {
		out = make(map[string]any)
	}
	return out, filterFields(out), nil
}

func filterFields(value any) bool {
	changed := false
	switch v := value.(type) {
	case map[string]any:
		for name, field := range v {
			if text, ok := field.(string); ok && blockedText(text) {
				v[name] = ""
				changed = true
			} else if filterFields(field) {
				changed = true
			}
		}
	case []any:
		for i, field := range v {
			if text, ok := field.(string); ok && blockedText(text) {
				v[i] = ""
				changed = true
			} else if filterFields(field) {
				changed = true
			}
		}
	}
	return changed
}
