// Package egress blocks retired integrations before a request can reach the network.
package egress

import (
	_ "embed"
	"errors"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/idna"
)

//go:embed blocked-hosts.txt
var domains string

var roots = strings.Fields(domains)
var ErrBlocked = errors.New("outbound destination is disabled")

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
	for _, root := range roots {
		if host == root || strings.HasSuffix(host, "."+root) {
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
		for _, prefix := range []string{"/", "/repos/", "/orgs/", "/users/"} {
			if strings.HasPrefix(p, prefix+"dujiao-next/") {
				return true
			}
		}
	case "resolve":
		return u.Scheme == "tg" && retiredTelegramHandle(u.Query().Get("domain"))
	case "t.me", "telegram.me", "www.telegram.me", "www.t.me":
		name, _, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
		return retiredTelegramHandle(name)
	}
	return false
}

func retiredTelegramHandle(name string) bool {
	return strings.EqualFold(name, "dujiaoka") || strings.EqualFold(name, "dujiaonext_official")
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
