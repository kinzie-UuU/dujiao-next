package upstream

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

const museInbox = "https://generator.email/inbox6/"
const museIntro = "You can use " + museInbox + " with the email address to quickly view the verification code."

var museEmail = regexp.MustCompile(`^[A-Za-z0-9_+-]+(\.[A-Za-z0-9_+-]+)*@[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*\.[A-Za-z]{2,63}$`)

// NewZoe Muse 1B and 31B can include three instruction lines in items. Never take
// the last N lines blindly, or count an example as a purchased account.
func museAccounts(items []string, content string, quantity int) ([]string, bool) {
	if quantity < 1 || len(items)-3 != quantity {
		return nil, false
	}
	if !matchesMuseContent(items, content) || strings.TrimSpace(items[0]) != museIntro {
		return nil, false
	}
	demo, ok := strings.CutPrefix(strings.TrimSpace(items[1]), "For example: "+museInbox)
	if !ok || !museEmail.MatchString(demo) || strings.TrimSpace(items[2]) != "Replace "+demo+" with the email address you obtained." {
		return nil, false
	}
	seen := map[string]bool{strings.ToLower(demo): true}
	rows := make([]string, 0, quantity)
	for _, raw := range items[3:] {
		row := strings.TrimSpace(raw)
		address, link, ok := strings.Cut(row, " | ")
		key := strings.ToLower(address)
		if !ok || !museEmail.MatchString(address) || seen[key] || link != "https://generator.email/"+address {
			return nil, false
		}
		seen[key] = true
		rows = append(rows, row)
	}
	return rows, true
}

func matchesMuseContent(items []string, content string) bool {
	i := 0
	for line := range strings.SplitSeq(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if i == len(items) || line != strings.TrimSpace(items[i]) {
			return false
		}
		i++
	}
	return i == len(items)
}

var newzoeCode = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{5,}$`)

func deliveryLink(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || !strings.Contains(u.Hostname(), ".") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 || (strings.Trim(u.Path, "/") == "" && u.RawQuery == "" && u.Fragment == "") {
		return "", false
	}
	u.Host = strings.ToLower(u.Host)
	return u.String(), true
}

// Check each purchased unit separately. Preserve the original strings for
// publication, but compare accounts by address, independent of the password.
func validNewzoeItems(sku uint, items []string) bool {
	seen := make(map[string]bool)
	for _, raw := range items {
		if strings.IndexFunc(raw, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }) >= 0 {
			return false
		}
		row := strings.TrimSpace(raw)
		var key string
		switch sku {
		case 3, 16, 35, 36, 37, 38:
			link, ok := deliveryLink(row)
			if !ok {
				return false
			}
			key = link
		case 24:
			if !newzoeCode.MatchString(row) {
				return false
			}
			key = strings.ToLower(row)
		case 21, 22, 34, 39, 40:
			sep := "|"
			if strings.Contains(row, "----") {
				sep = "----"
			}
			fields := strings.Split(row, sep)
			for i, f := range fields {
				fields[i] = strings.TrimSpace(f)
				if fields[i] == "" {
					return false
				}
			}
			if !museEmail.MatchString(fields[0]) {
				return false
			}
			key = strings.ToLower(fields[0])
			switch sku {
			case 34:
				if len(fields) != 3 {
					return false
				}
			case 40:
				if len(fields) != 4 {
					return false
				}
			default:
				if len(fields) != 2 && len(fields) != 4 {
					return false
				}
				rawLink := fields[len(fields)-1]
				link, ok := deliveryLink(rawLink)
				if !ok || !matchesMuseMailbox(link, fields[0]) || seen[link] {
					return false
				}
				seen[link] = true
			}
		default:
			return false
		}
		if seen[key] {
			return false
		}
		seen[key] = true
	}
	return len(items) > 0
}

// Known mailbox services encode the recipient in the URL. Other legacy
// providers use opaque retrieval links and still require a valid HTTPS URL.
func matchesMuseMailbox(link, address string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	switch host {
	case "generator.email", "tempmail.plus":
		return labeledInbox(link, address)
	}
	return !strings.Contains(host, "generator.email") && !strings.Contains(host, "tempmail.plus")
}

func labeledInbox(link, address string) bool {
	return link == "https://tempmail.plus/en/?"+address || link == "https://generator.email/"+address || link == museInbox+address
}

var museLabels = map[uint]string{
	21: "Muse AI — Muse - 1 Billion Tokens (NW)",
	22: "Muse AI — Muse - 31 Billion Tokens (NW)",
	39: "Muse AI — Muse - 2 Billion Tokens (NW)",
}

// A labeled batch must match one product throughout. A malformed labeled
// row must not fall through to the legacy address-first parser.
func validDeliveryItems(sku uint, items []string, raw json.RawMessage) bool {
	var content string
	if len(raw) > 0 && (json.Unmarshal(raw, &content) != nil || !matchesMuseContent(items, content)) {
		return false
	}
	if title, ok := museLabels[sku]; ok {
		for _, item := range items {
			if strings.HasPrefix(strings.TrimSpace(item), "Muse AI — ") || hasMuseLabel(item) {
				return content != "" && validLabeledMuse(title, items)
			}
		}
	}
	return validNewzoeItems(sku, items)
}

func hasMuseLabel(item string) bool {
	for field := range strings.SplitSeq(item, "|") {
		label, _, ok := strings.Cut(strings.TrimSpace(field), ":")
		if ok && (strings.EqualFold(label, "account") || strings.EqualFold(label, "password")) {
			return true
		}
	}
	return false
}

func validLabeledMuse(title string, items []string) bool {
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		fields := strings.Split(strings.TrimSpace(item), " | ")
		if len(fields) != 4 || fields[0] != title || strings.Count(item, "|") != 3 ||
			strings.IndexFunc(item, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
			return false
		}
		address, hasAccount := strings.CutPrefix(fields[1], "account: ")
		password, hasPassword := strings.CutPrefix(fields[2], "password: ")
		key := strings.ToLower(address)
		if !hasAccount || !museEmail.MatchString(address) || seen[key] ||
			!hasPassword || strings.TrimSpace(password) == "" ||
			!labeledInbox(fields[3], address) {
			return false
		}
		seen[key] = true
	}
	return true
}
