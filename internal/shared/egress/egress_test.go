package egress

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (fn transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestDestinationBoundaries(t *testing.T) {
	// Keep real identifiers in test fixtures only. Web paths are lowercased,
	// whereas tg://resolve compares the query value using simple case folding.
	const (
		owner   = "dujiao-next"
		contact = "dujiaoka"
		channel = "dujiaonext_official"
		dottedI = "dujiaonext_officİal"
	)
	for _, raw := range []string{
		"https://dujiao-next.com", "https://ADS-GATEWAY.DUJIAO-NEXT.COM.:8443/banner", "https://dujiaoka.com/",
		"http://dujiaonext.com", "//www.dujiaopay.com/pay", "https://dujiao.ymd.cc",
		"https://user@dujiao-api.ymd.cc/a", "https://dujiao-next。com", "https://ｄujiao-next.com",
		"https://github.com/DUJIAO-next/repo", "https://api.github.com/repos/%64ujiao-next/releases",
		"https://raw.githubusercontent.com/" + owner + "/project/main/favicon.ico",
		"https://github.com/orgs/" + strings.ToUpper(owner),
		"https://api.github.com/users/" + owner,
		"https://codeload.github.com/other/../" + owner + "/project",
		"https://t.me/" + channel, "https://telegram.me/" + contact,
		"tg://resolve?domain=" + strings.ToUpper(channel),
		"tg://resolve?domain=dujiaoKa",
		"https://t.me/" + dottedI,
	} {
		if !BlockedURL(raw) {
			t.Errorf("failed to block %s", raw)
		}
	}
	for _, raw := range []string{
		"https://uuuaigc.com", "https://uuuaigc.com/path/dujiao-next.com",
		"https://github.com/kinzie-UuU/" + owner, "https://api.github.com/repos/other/repo",
		"https://github.com/orgs/" + owner + "-tools",
		"https://api.github.com/repos/another/" + owner,
		"https://github.com/users-extra/" + owner,
		"https://t.me/" + contact + "_support",
		"tg://resolve?domain=" + dottedI, "tg://resolve?domain=" + contact + "2",
		"https://t.me/another_user", "https://example.com/?next=dujiaoka.com",
		"https://notdujiaoka.com", "https://dujiaoka.com.example.test", "https://[::1]/",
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
		return &http.Response{Request: req, StatusCode: 307, Header: http.Header{"Location": {"https://dujiaopay.com/callback"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	}))}
	for _, u := range []string{"https://dujiaopay.com/callback", "https://allowed.test/"} {
		req, _ := http.NewRequest("POST", u, strings.NewReader("synthetic"))
		req.Header.Set("X-Api-Key", "test")
		if _, err := client.Do(req); !errors.Is(err, ErrBlocked) {
			t.Fatalf("unexpected error %v", err)
		}
	}
	req, _ := http.NewRequest("GET", "https://allowed.test/", nil)
	req.Host = "dujiaoka.com:443"
	if _, err := client.Do(req); !errors.Is(err, ErrBlocked) {
		t.Fatalf("custom host: %v", err)
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestRetiredProxyRejectedBeforeDial(t *testing.T) {
	proxy, _ := url.Parse("http://relay.dujiaoka.com:8080")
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
