package upstream

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	siteconnectiondomain "uuuaigc.com/api/internal/modules/siteconnection/domain"
	"uuuaigc.com/api/testsupport/retired"
)

// 上游返回的图片地址只允许与上游站点同主机，且大小受限，防止 SSRF 把内部响应落到公开目录。
func TestDownloadImageRestrictsHostAndSize(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/huge.png" {
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", maxUpstreamImageBytes)))
			return
		}
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n"))
	}))
	defer server.Close()
	adapter := NewUUUAIGCAdapter(&siteconnectiondomain.Connection{BaseURL: server.URL}, t.TempDir())

	adapter.imageClient = server.Client()

	if local, err := adapter.DownloadImage(context.Background(), "/uploads/a.png"); err != nil || !strings.HasSuffix(local, ".png") {
		t.Fatalf("same-host image should download: local=%q err=%v", local, err)
	}
	if _, err := adapter.DownloadImage(context.Background(), "http://169.254.169.254/latest/meta-data"); err == nil {
		t.Fatal("foreign host must be rejected")
	}
	if _, err := adapter.DownloadImage(context.Background(), "/huge.png"); err == nil {
		t.Fatal("oversized image must be rejected")
	}
}

func TestSignedRequestsNeverFollowRedirects(t *testing.T) {
	if a, err := NewAdapter(&siteconnectiondomain.Connection{BaseURL: "https://supplier.example.test", Protocol: retired.Protocol}, t.TempDir()); err == nil || a != nil {
		t.Fatal("retired protocol accepted")
	}
	redirected := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { t.Error("forwarded signed request"); w.WriteHeader(403) }))
	defer redirected.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(HeaderApiKey) != "synthetic" || r.Header.Get(retired.HeaderPrefix+"Api-Key") != "" {
			t.Error("missing expected supplier header")
		}
		http.Redirect(w, r, redirected.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	adapter := NewUUUAIGCAdapter(&siteconnectiondomain.Connection{BaseURL: server.URL, ApiKey: "synthetic"}, t.TempDir())
	if _, err := adapter.Ping(t.Context()); err == nil {
		t.Fatal("accepted redirect")
	}
}

func TestExistingConnectionRejectsRetiredCallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("should stop before creating order")
		w.WriteHeader(400)
	}))
	defer server.Close()
	a := NewUUUAIGCAdapter(&siteconnectiondomain.Connection{BaseURL: server.URL}, t.TempDir())
	if _, err := a.CreateOrder(t.Context(), CreateUpstreamOrderReq{CallbackURL: "https://" + retired.APIHost + "/notify"}); err == nil {
		t.Fatal("callback accepted")
	}
}

func TestSupplierCreatesOrderOnceWithConfirmedHeaderFamily(t *testing.T) {
	const protocol = "uuuaigc"
	for _, confirmed := range []bool{false, true} {
		var calls atomic.Int32
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			const expected = HeaderApiKey
			key, stamp, signature, ok := ReadAPIHeaders(r.Header)
			ts, err := ParseTimestamp(stamp)
			body, readErr := io.ReadAll(r.Body)
			if !ok || r.Header.Get(expected) != key || key != "synthetic" || err != nil || readErr != nil || !Verify("fixture", r.Method, r.URL.Path, signature, ts, body) {
				t.Error("unexpected supplier request authentication")
			}
			w.WriteHeader(http.StatusUnauthorized)
		}))
		t.Setenv("UUUAIGC_SUPPLIER_HEADER_ORIGINS", "")
		if confirmed {
			t.Setenv("UUUAIGC_SUPPLIER_HEADER_ORIGINS", server.URL)
		}
		a, err := NewAdapter(&siteconnectiondomain.Connection{BaseURL: server.URL, Protocol: protocol, ApiKey: "synthetic", ApiSecret: "fixture"}, t.TempDir())
		if err != nil {
			server.Close()
			t.Fatal("cannot construct adapter")
		}
		a.(*UUUAIGCAdapter).client = server.Client()
		_, err = a.CreateOrder(t.Context(), CreateUpstreamOrderReq{SKUID: 1, Quantity: 1})
		server.Close()
		if err == nil || calls.Load() != 1 {
			t.Fatal("authentication rejection must not trigger an order retry")
		}
	}
}
