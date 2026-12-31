// Package egress blocks retired integrations before a request can reach the network.
package egress

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/idna"
)

var ErrBlocked = errors.New("outbound destination is disabled")

// Match only whole DNS suffixes. The byte lengths bound hashing even for
// deeply nested or malformed hosts. The inputs are normalized ASCII names.
var retiredDomains = [...]struct {
	length int
	digest string
}{
	{15, "ed50d27c5615d36244a2612f2999919aa94c1cf1fcdc3c14fcabf0c2f9ec8087"},
	{14, "cb91855b54225c4f19220ccf6e82b0f45e7c86df4ac6310510a1a733786dfdca"},
	{12, "647c9dab6421c0602be9e7b07f6cde59e8464d8bd2a65acade19e2bedd771570"},
	{13, "67b581370da8c1a33d78631f5a774f8d71b34a42cd60b9caf2711e0bf7357753"},
	{13, "6d5bf2b348d13810bb0d16cb963e9489a03f7a66f1525b1033eb9b9b67b5dd2d"},
	{17, "c6401a879995ffb7d748e580a604a3c4a72ded503ec59350d0d7f6227d9d8ec4"},
}

func fingerprint(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func normalize(host string) string {
	host = strings.TrimSpace(host)
	if net.ParseIP(host) != nil {
		return host
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimRight(ascii, "."))
}

// BlockedHost accepts a hostname, without a port. Invalid DNS names fail closed.
func BlockedHost(host string) bool {
	return blockedHost(normalize(host))
}

func blockedHost(host string) bool {
	if host == "" {
		return true
	}
	for _, root := range retiredDomains {
		start := len(host) - root.length
		if start < 0 || (start > 0 && host[start-1] != '.') {
			continue
		}
		if fingerprint(host[start:]) == root.digest {
			return true
		}
	}
	return false
}

// BlockedURL also handles scheme-relative links. Unrelated pages on shared
// services and raw payment QR payloads must not be rejected by substring.
func BlockedURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && u.Host != "" && blocked(u)
}

func blocked(u *url.URL) bool {
	host := normalize(u.Hostname())
	if blockedHost(host) {
		return true
	}
	p := strings.ToLower(path.Clean("/"+u.Path)) + "/"
	switch host {
	case "github.com", "www.github.com", "api.github.com", "raw.githubusercontent.com", "codeload.github.com":
		owner, rest, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
		switch owner {
		case "repos", "orgs", "users":
			owner, _, _ = strings.Cut(rest, "/")
		}
		return fingerprint(owner) == "a98775514a6e4a68385c550e39013a37db9952775f98ab1d9e2898f952dcb3da"
	case "resolve":
		return u.Scheme == "tg" && retiredTelegramHandle(u.Query().Get("domain"))
	case "t.me", "telegram.me", "www.telegram.me", "www.t.me":
		name, _, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
		return retiredTelegramHandle(name)
	}
	return false
}

func retiredTelegramHandle(name string) bool {
	lower := strings.ToLower(name)
	// Query values use EqualFold semantics. A dotted capital I, for example,
	// lowercases to ASCII i but is not equivalent under simple case folding.
	if !strings.EqualFold(name, lower) {
		return false
	}
	switch fingerprint(lower) {
	case "825d2feb9c3cc6ff6e12fcdbfb9ff3da39110fc478b1a4c9296ac59483746966",
		"59052febda8efb2910a5d568667690c3b2b21b8b84bf44162d600a4fbfb06085":
		return true
	}
	return false
}

// Guard also runs on each redirect, before DNS lookup or connection reuse.
func Guard(next http.RoundTripper) http.RoundTripper {
	// The process can also be configured to use a forward proxy. Do not
	// route otherwise valid requests through a retired relay.
	if base, ok := next.(*http.Transport); ok && base.Proxy != nil {
		clone := base.Clone()
		clone.Proxy = func(r *http.Request) (*url.URL, error) {
			proxy, err := base.Proxy(r)
			if proxy != nil && blocked(proxy) {
				return nil, ErrBlocked
			}
			return proxy, err
		}
		next = clone
	}
	return transport{next}
}

type transport struct{ next http.RoundTripper }

func (t transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if blocked(req.URL) || (req.Host != "" && req.Host != req.URL.Host && blocked(&url.URL{Host: req.Host, Path: req.URL.Path})) {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, ErrBlocked
	}
	return t.next.RoundTrip(req)
}

func (t transport) CloseIdleConnections() {
	if next, ok := t.next.(interface{ CloseIdleConnections() }); ok {
		next.CloseIdleConnections()
	}
}

// NoRedirect keeps signed payloads and custom authentication headers on
// the originally configured endpoint.
func NoRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
