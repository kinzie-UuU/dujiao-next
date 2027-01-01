package egress

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"uuuaigc.com/api/testsupport/retired"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (fn transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

// Keep real identifiers in test fixtures only.
// The DNS compiler reads the six literal host names from this file.
const (
	owner       = retired.Project
	contact     = retired.Contact
	contactHost = "dujiaoka.com"
	paymentHost = "dujiaopay.com"
	siteHost    = "dujiao-next.com"
	channel     = retired.Channel
	compactHost = "dujiaonext.com"
	mirrorHost  = "dujiao.ymd.cc"
	apiHost     = "dujiao-api.ymd.cc"
)

func TestDNSFixturesMatchPolicy(t *testing.T) {
	fixtures := make(map[string]int)
	for _, host := range []string{siteHost, compactHost, contactHost, paymentHost, mirrorHost, apiHost} {
		fixtures[fingerprint(host)] = len(host)
	}
	for _, root := range retiredDomains {
		if size, ok := fixtures[root.digest]; !ok || size != root.length {
			t.Fatalf("missing or inconsistent DNS fixture for %s", root.digest)
		}
		delete(fixtures, root.digest)
	}
	if len(fixtures) != 0 {
		t.Fatal("DNS fixtures missing from the API policy")
	}
}

func TestDestinationBoundaries(t *testing.T) {
	dottedI := strings.Replace(channel, "ial", "İal", 1)
	for _, raw := range []string{
		"https://" + siteHost, "https://ADS-GATEWAY." + strings.ToUpper(siteHost) + ".:8443/banner", "https://" + contactHost + "/",
		"http://" + compactHost, "//www." + paymentHost + "/pay", "https://" + mirrorHost,
		"https://user@" + apiHost + "/a",
		"https://" + strings.Replace(siteHost, ".", "。", 1),
		"https://" + strings.Replace(siteHost, "d", "ｄ", 1),
		"https://github.com/" + strings.ToUpper(retired.Namespace) + "-next/repo",
		"https://api.github.com/repos/" + strings.Replace(owner, "d", "%64", 1) + "/releases",
		"https://raw.githubusercontent.com/" + owner + "/project/main/favicon.ico",
		"https://github.com/orgs/" + strings.ToUpper(owner),
		"https://api.github.com/users/" + owner,
		"https://codeload.github.com/other/../" + owner + "/project",
		"https://t.me/" + channel, "https://telegram.me/" + contact,
		"tg://resolve?domain=" + strings.ToUpper(channel),
		"tg://resolve?domain=" + strings.Replace(contact, "k", "K", 1),
		"https://t.me/" + dottedI,
	} {
		if !BlockedURL(raw) {
			t.Errorf("failed to block %s", raw)
		}
	}
	for _, raw := range []string{
		"https://uuuaigc.com", "https://uuuaigc.com/path/" + siteHost,
		"https://github.com/kinzie-UuU/" + owner, "https://api.github.com/repos/other/repo",
		"https://github.com/orgs/" + owner + "-tools",
		"https://api.github.com/repos/another/" + owner,
		"https://github.com/users-extra/" + owner,
		"https://t.me/" + contact + "_support",
		"tg://resolve?domain=" + dottedI, "tg://resolve?domain=" + contact + "2",
		"https://t.me/another_user", "https://example.com/?next=" + contactHost,
		"https://not" + contactHost, "https://" + contactHost + ".example.test", "https://[::1]/",
		"weixin://wxpay/bizpayurl?pr=foo", "000201010212", "data:image/png;base64,iVBORw0KGgo=",
	} {
		if BlockedURL(raw) {
			t.Errorf("unrelated destination blocked %s", raw)
		}
	}
}

func TestRefuseBeforeNetworkIncludingRedirects(t *testing.T) {
	calls := 0
	client := http.Client{Transport: Guard(transportFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Hostname() != "allowed.test" {
			t.Fatal("blocked request reached transport")
		}
		return &http.Response{Request: req, StatusCode: 307, Header: http.Header{"Location": {"https://" + paymentHost + "/callback"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	}))}
	for _, u := range []string{"https://" + paymentHost + "/callback", "https://allowed.test/"} {
		req, _ := http.NewRequest("POST", u, strings.NewReader("synthetic"))
		req.Header.Set("X-Api-Key", "test")
		if _, err := client.Do(req); !errors.Is(err, ErrBlocked) {
			t.Fatalf("unexpected error %v", err)
		}
	}
	req, _ := http.NewRequest("GET", "https://allowed.test/", nil)
	req.Host = contactHost + ":443"
	if _, err := client.Do(req); !errors.Is(err, ErrBlocked) {
		t.Fatalf("custom host: %v", err)
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestRetiredProxyRejectedBeforeDial(t *testing.T) {
	proxy, _ := url.Parse("http://relay." + contactHost + ":8080")
	base := &http.Transport{Proxy: http.ProxyURL(proxy)}
	guarded := Guard(base).(transport).next.(*http.Transport)
	req, _ := http.NewRequest("GET", "https://allowed.test", nil)
	if _, err := guarded.Proxy(req); !errors.Is(err, ErrBlocked) {
		t.Fatal("retired proxy accepted")
	}
	if u, _ := base.Proxy(req); u != proxy {
		t.Fatal("original transport mutated")
	}
}
