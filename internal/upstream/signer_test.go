package upstream

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"uuuaigc.com/api/testsupport/retired"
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
	const legacyPrefix = retired.HeaderPrefix
	const legacyChannelPrefix = legacyPrefix + "Channel-"
	legacyAPIHeaders := signingHeaders{legacyPrefix + "Api-Key", legacyPrefix + "Timestamp", legacyPrefix + "Signature"}
	legacyChannelHeaders := signingHeaders{legacyChannelPrefix + "Key", legacyChannelPrefix + "Timestamp", legacyChannelPrefix + "Signature"}
	for _, tc := range []struct {
		headers, opposite signingHeaders
		read              func(http.Header) (string, string, string, bool)
	}{
		{apiHeaders, legacyAPIHeaders, ReadAPIHeaders},
		{apiHeaders, legacyChannelHeaders, ReadAPIHeaders},
		{channelHeaders, legacyChannelHeaders, ReadChannelHeaders},
		{channelHeaders, legacyAPIHeaders, ReadChannelHeaders},
	} {
		h := http.Header{}
		for i, value := range []string{"synthetic", "123", "test-signature"} {
			h.Set(tc.headers[i], value)
		}
		for _, ordinary := range []string{"X-Forwarded-For", "X-Request-Timestamp", "Stripe-Signature", "Request-Timestamp", "User-Agent", "Accept", "Authorization", "Content-Type", "Traceparent", "If-Modified-Since"} {
			h.Set(ordinary, "example")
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
		for _, field := range tc.headers {
			h.Del(field)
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

func TestSigningHeadersAlwaysUseCurrentNames(t *testing.T) {
	for _, role := range []struct {
		name    string
		set     func(*http.Request, string, int64, string)
		current signingHeaders
	}{
		{"UUUAIGC_SUPPLIER_HEADER_ORIGINS", SetSupplierHeaders, apiHeaders},
		{"UUUAIGC_CALLBACK_HEADER_ORIGINS", SetCallbackHeaders, apiHeaders},
		{"UUUAIGC_CHANNEL_HEADER_ORIGINS", SetChannelHeaders, channelHeaders},
	} {
		t.Run(role.name, func(t *testing.T) {
			for _, origin := range []string{"", "https://peer.example", "https://other.example"} {
				t.Setenv(role.name, origin)
				r, err := http.NewRequest("POST", "https://peer.example/orders", nil)
				if err != nil {
					t.Fatal(err)
				}
				role.set(r, "synthetic", 123, "signed")
				want := role.current
				if len(r.Header) != 3 || r.Header.Get(want[0]) != "synthetic" || r.Header.Get(want[1]) != "123" || r.Header.Get(want[2]) != "signed" {
					t.Fatal("unexpected header family")
				}
			}
		})
	}
}
