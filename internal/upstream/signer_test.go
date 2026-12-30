package upstream

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSignAndVerify(t *testing.T) {
	secret := "test-secret-key-12345"
	method := "POST"
	path := "/api/v1/upstream/orders"
	timestamp := time.Now().Unix()
	body := []byte(`{"sku_id":1,"quantity":1}`)

	sig := Sign(secret, method, path, timestamp, body)
	if sig == "" {
		t.Fatal("signature should not be empty")
	}

	// 正确的签名应该验证通过
	if !Verify(secret, method, path, sig, timestamp, body) {
		t.Fatal("signature verification should pass")
	}

	// 错误的 secret 应该验证失败
	if Verify("wrong-secret", method, path, sig, timestamp, body) {
		t.Fatal("signature verification should fail with wrong secret")
	}

	// 错误的 body 应该验证失败
	if Verify(secret, method, path, sig, timestamp, []byte(`{"sku_id":2}`)) {
		t.Fatal("signature verification should fail with different body")
	}

	// 错误的 path 应该验证失败
	if Verify(secret, method, "/api/v1/upstream/ping", sig, timestamp, body) {
		t.Fatal("signature verification should fail with different path")
	}
}

func TestSignEmptyBody(t *testing.T) {
	secret := "test-secret"
	sig1 := Sign(secret, "GET", "/test", 1000, nil)
	sig2 := Sign(secret, "GET", "/test", 1000, []byte{})

	// nil 和空 []byte 的 MD5 相同
	if sig1 != sig2 {
		t.Fatal("nil body and empty body should produce same signature")
	}
}

func TestIsTimestampValid(t *testing.T) {
	now := time.Now().Unix()

	if !IsTimestampValid(now) {
		t.Fatal("current timestamp should be valid")
	}

	if !IsTimestampValid(now - (MaxTimestampSkew / 2)) {
		t.Fatalf("timestamp within skew window should be valid: skew=%d", MaxTimestampSkew)
	}

	if IsTimestampValid(now - (MaxTimestampSkew + 1)) {
		t.Fatalf("timestamp older than skew window should be invalid: skew=%d", MaxTimestampSkew)
	}

	if IsTimestampValid(now + (MaxTimestampSkew + 1)) {
		t.Fatalf("future timestamp beyond skew window should be invalid: skew=%d", MaxTimestampSkew)
	}
}

func TestParseTimestamp(t *testing.T) {
	ts, err := ParseTimestamp("1709625600")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ts != 1709625600 {
		t.Fatalf("expected 1709625600, got %d", ts)
	}

	_, err = ParseTimestamp("not-a-number")
	if err == nil {
		t.Fatal("expected error for non-numeric string")
	}
}

func TestReadSignedHeadersRequiresExactlyOneCompleteSet(t *testing.T) {
	for _, tc := range []struct {
		headers, opposite signingHeaders
		read              func(http.Header) (string, string, string, bool)
	}{
		{apiHeaders, legacyAPIHeaders, ReadAPIHeaders},
		{legacyAPIHeaders, apiHeaders, ReadAPIHeaders},
		{channelHeaders, legacyChannelHeaders, ReadChannelHeaders},
		{legacyChannelHeaders, channelHeaders, ReadChannelHeaders},
	} {
		h := http.Header{}
		for i, value := range []string{"synthetic", "123", "test-signature"} {
			h.Set(tc.headers[i], value)
		}
		if key, stamp, sig, ok := tc.read(h); !ok || key != "synthetic" || stamp != "123" || sig != "test-signature" {
			t.Fatal("single complete header family rejected")
		}
		reject := func(h http.Header) {
			t.Helper()
			if key, stamp, sig, ok := tc.read(h); ok || key != "" || stamp != "" || sig != "" {
				t.Fatal("malformed header set accepted")
			}
		}
		for i, field := range tc.headers {
			for _, replacement := range [][]string{nil, {}, {""}, {" "}, {"a", "a"}, {"a", "b"}, {"a,b"}} {
				bad := h.Clone()
				bad[http.CanonicalHeaderKey(field)] = replacement
				reject(bad)
			}
			bad := h.Clone()
			bad[strings.ToLower(field)] = []string{h.Get(field)}
			reject(bad)
			bad = h.Clone()
			bad.Set(tc.opposite[i], "")
			reject(bad)
			bad.Set(tc.opposite[i], h.Get(field))
			reject(bad)
			bad.Del(field)
			reject(bad)
		}
		for i, field := range tc.headers {
			h.Set(tc.opposite[i], h.Get(field))
		}
		reject(h)
	}
	h := http.Header{}
	for _, name := range append(apiHeaders[:], channelHeaders[:]...) {
		h.Set(name, "test")
	}
	if _, _, _, ok := ReadAPIHeaders(h); ok {
		t.Fatal("accepted mixed API and channel sets")
	}
	if _, _, _, ok := ReadChannelHeaders(h); ok {
		t.Fatal("accepted mixed channel and API sets")
	}
}

func TestSigningHeaderOptInIsRoleAndOriginScoped(t *testing.T) {
	roles := []struct {
		name            string
		set             func(*http.Request, string, int64, string)
		current, legacy signingHeaders
	}{
		{"UUUAIGC_SUPPLIER_HEADER_ORIGINS", SetSupplierHeaders, apiHeaders, legacyAPIHeaders},
		{"UUUAIGC_CALLBACK_HEADER_ORIGINS", SetCallbackHeaders, apiHeaders, legacyAPIHeaders},
		{"UUUAIGC_CHANNEL_HEADER_ORIGINS", SetChannelHeaders, channelHeaders, legacyChannelHeaders},
	}
	for _, enabled := range roles {
		t.Run(enabled.name, func(t *testing.T) {
			for _, r := range roles {
				t.Setenv(r.name, "")
			}
			for _, tc := range []struct {
				configured, target string
				want               bool
			}{
				{"", "https://peer.example/orders", false},
				{"https://peer.example", "https://peer.example/orders?item=1", true},
				{"https://other.example, https://PEER.example:443/", "https://peer.example/orders", true},
				{"https://peer.example:8443", "https://peer.example:8443/orders", true},
				{"https://[::1]:8443", "https://[::1]:8443/orders", true},
				{"https://[peer.example]", "https://peer.example/orders", false},
				{"https://peer.example:", "https://peer.example/orders", false},
				{"https://peer.example:0", "https://peer.example:0/orders", false},
				{"https://peer.example:65536", "https://peer.example:65536/orders", false},
				{"https://peer.example", "https://peer.example:8443/orders", false},
				{"https://peer.example", "https://sub.peer.example/orders", false},
				{"https://file.example", "https://f\u0130le.example/orders", false},
				{"https://xn--bcher-kva.example", "https://b\u00fccher.example/orders", true},
				{"https://peer.example", "https://peer.example.other.test/orders", false},
				{"https://peer.example", "http://peer.example/orders", false},
				{"http://peer.example", "http://peer.example/orders", false},
				{"peer.example", "https://peer.example/orders", false},
				{"https://*.example", "https://peer.example/orders", false},
				{"https://peer.example/orders", "https://peer.example/orders", false},
				{"https://peer.example?x", "https://peer.example/orders", false},
				{"https://peer.example#fragment", "https://peer.example/orders", false},
				{"https://name@peer.example", "https://peer.example/orders", false},
				{"https://peer.example", "https://name@peer.example/orders", false},
			} {
				t.Setenv(enabled.name, tc.configured)
				for _, r := range roles {
					req, err := http.NewRequest("POST", tc.target, nil)
					if err != nil {
						t.Fatalf("invalid test request %q: %v", tc.target, err)
					}
					r.set(req, "synthetic", 123, "signed")
					want := r.legacy
					if tc.want && enabled.name == r.name {
						want = r.current
					}
					if len(req.Header) != 3 || req.Header.Get(want[0]) != "synthetic" || req.Header.Get(want[1]) != "123" || req.Header.Get(want[2]) != "signed" {
						t.Errorf("unexpected header set for %s target %s", r.name, tc.target)
					}
				}
			}
		})
	}
	r := httptest.NewRequest("GET", "https://peer.example/", nil)
	r.Host = "other.example"
	if supportsCurrentHeaders(r, "https://peer.example") {
		t.Fatal("Host override changed target")
	}
}
