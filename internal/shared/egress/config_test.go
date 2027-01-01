package egress

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPublicConfigWithholdsRetiredDestinationsFromCopies(t *testing.T) {
	const blockedProfile = "https://api.github.com/users/dujiao-next"
	const allowedLink = "https://example.org/dujiao-next"
	for _, dest := range []string{blockedProfile, "//cdn.dujiaopay.com/logo", "tg://resolve?domain=dujiaoka", "tg://resolve?domain=dujiaonext_official"} {
		if !BlockedURL(dest) {
			t.Fatal("missing destination policy")
		}
	}
	input := map[string]any{
		"scripts": []map[string]string{{"code": "open('https:\\/\\/dujiaoka.com')"}, {"code": "safe()"}},
		"links":   []string{blockedProfile, allowedLink},
		"content": "<a href=\"&#47;&#47;dujiaopay.com/\">link</a>",
		"key":     uint64(9007199254740993),
		"support": "tg://resolve?domain=example",
	}
	before, _ := json.Marshal(input)
	clean, blocked, err := PublicConfig(input)
	after, _ := json.Marshal(input)
	raw, _ := json.Marshal(clean)
	if !blocked || err != nil || string(before) != string(after) {
		t.Fatalf("unexpected filter behavior: %v %v", blocked, err)
	}
	for _, bad := range []string{"dujiaoka.com", "dujiaopay.com", "github.com/users/dujiao-next"} {
		if strings.Contains(string(raw), bad) {
			t.Fatal("retired destination in public data")
		}
	}
	for _, good := range []string{"safe()", allowedLink, "9007199254740993", "tg://resolve?domain=example"} {
		if !strings.Contains(string(raw), good) {
			t.Fatal("independent value changed")
		}
	}
	if _, again, err := PublicConfig(clean); err != nil || again {
		t.Fatal("filter is not idempotent")
	}
}
