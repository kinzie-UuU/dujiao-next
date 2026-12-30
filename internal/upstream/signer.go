package upstream

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/idna"
)

const (
	// HeaderApiKey API Key header
	HeaderApiKey = "UuUAiGC-Api-Key"
	// HeaderTimestamp 时间戳 header
	HeaderTimestamp = "UuUAiGC-Timestamp"
	// HeaderSignature 签名 header
	HeaderSignature = "UuUAiGC-Signature"

	// MaxTimestampSkew 最大时间戳偏差（秒）
	MaxTimestampSkew = 60
)

// Sign 生成 HMAC-SHA256 签名
// signString = "{method}\n{path}\n{timestamp}\n{body_md5}"
func Sign(secret, method, path string, timestamp int64, body []byte) string {
	bodyMD5 := md5Hex(body)
	signString := fmt.Sprintf("%s\n%s\n%d\n%s", method, path, timestamp, bodyMD5)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signString))
	return hex.EncodeToString(mac.Sum(nil))
}

// Verify 验证签名
func Verify(secret, method, path, signature string, timestamp int64, body []byte) bool {
	expected := Sign(secret, method, path, timestamp, body)
	return hmac.Equal([]byte(expected), []byte(signature))
}

// IsTimestampValid 检查时间戳是否在有效范围内
func IsTimestampValid(timestamp int64) bool {
	now := time.Now().Unix()
	return math.Abs(float64(now-timestamp)) <= MaxTimestampSkew
}

// ParseTimestamp 解析时间戳字符串
func ParseTimestamp(s string) (int64, error) {
	return strconv.ParseInt(s, 10, 64)
}

func md5Hex(data []byte) string {
	h := md5.New()
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

type signingHeaders [3]string

var (
	apiHeaders           = signingHeaders{HeaderApiKey, HeaderTimestamp, HeaderSignature}
	legacyAPIHeaders     = signingHeaders{"Dujiao-Next-Api-Key", "Dujiao-Next-Timestamp", "Dujiao-Next-Signature"}
	channelHeaders       = signingHeaders{"UuUAiGC-Channel-Key", "UuUAiGC-Channel-Timestamp", "UuUAiGC-Channel-Signature"}
	legacyChannelHeaders = signingHeaders{"Dujiao-Next-Channel-Key", "Dujiao-Next-Channel-Timestamp", "Dujiao-Next-Channel-Signature"}
)

// ReadAPIHeaders is shared by the upstream API and incoming fulfillment callbacks.
func ReadAPIHeaders(h http.Header) (key, stamp, signature string, ok bool) {
	return readHeaders(h, apiHeaders, legacyAPIHeaders)
}

func ReadChannelHeaders(h http.Header) (key, stamp, signature string, ok bool) {
	return readHeaders(h, channelHeaders, legacyChannelHeaders)
}

// Select one complete family before looking up credentials. Header.Get alone
// would discard repeated values. A proxy may also have joined them with commas.
func readHeaders(h http.Header, current, legacy signingHeaders) (string, string, string, bool) {
	var values [3]string
	var selected signingHeaders
	for name, fields := range h {
		for _, family := range [...]signingHeaders{apiHeaders, legacyAPIHeaders, channelHeaders, legacyChannelHeaders} {
			for i, field := range family {
				if !strings.EqualFold(name, field) {
					continue
				}
				if (family != current && family != legacy) || (selected[0] != "" && selected != family) ||
					values[i] != "" || len(fields) != 1 || strings.TrimSpace(fields[0]) == "" || strings.Contains(fields[0], ",") {
					return "", "", "", false
				}
				selected, values[i] = family, fields[0]
			}
		}
	}
	if values[0] == "" || values[1] == "" || values[2] == "" {
		return "", "", "", false
	}
	return values[0], values[1], values[2], true
}

// A stored protocol name describes the wire format, not which header names
// the remote server accepts. Only operator-confirmed HTTPS origins opt in.
func SetSupplierHeaders(r *http.Request, key string, stamp int64, signature string) {
	setHeaders(r, "UUUAIGC_SUPPLIER_HEADER_ORIGINS", apiHeaders, legacyAPIHeaders, key, stamp, signature)
}

func SetCallbackHeaders(r *http.Request, key string, stamp int64, signature string) {
	setHeaders(r, "UUUAIGC_CALLBACK_HEADER_ORIGINS", apiHeaders, legacyAPIHeaders, key, stamp, signature)
}

func SetChannelHeaders(r *http.Request, key string, stamp int64, signature string) {
	setHeaders(r, "UUUAIGC_CHANNEL_HEADER_ORIGINS", channelHeaders, legacyChannelHeaders, key, stamp, signature)
}

// Call only on a fresh request. Never send both families or retry a transaction.
func setHeaders(r *http.Request, env string, current, legacy signingHeaders, key string, stamp int64, signature string) {
	names := legacy
	if supportsCurrentHeaders(r, os.Getenv(env)) {
		names = current
	}
	r.Header.Set(names[0], key)
	r.Header.Set(names[1], strconv.FormatInt(stamp, 10))
	r.Header.Set(names[2], signature)
}

func httpsAuthority(u *url.URL) string {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
		return ""
	}
	// Match the DNS name used by the HTTP transport. Unicode lowercasing
	// alone can collapse different hosts into the same spelling.
	host := u.Hostname()
	if net.ParseIP(host) == nil {
		ascii, err := idna.Lookup.ToASCII(host)
		if err != nil || ascii == "" {
			return ""
		}
		host = ascii
	}
	port := u.Port()
	if port == "" {
		port = "443"
	} else if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return ""
	}
	return net.JoinHostPort(strings.ToLower(host), port)
}

func supportsCurrentHeaders(r *http.Request, configured string) bool {
	if configured == "" || r.URL == nil || (r.Host != "" && r.Host != r.URL.Host) {
		return false
	}
	target := httpsAuthority(r.URL)
	if target == "" {
		return false
	}
	for _, entry := range strings.Split(configured, ",") {
		raw := strings.TrimSpace(entry)
		if strings.ContainsAny(raw, "*?#%") {
			continue
		}
		u, err := url.Parse(raw)
		if err == nil && (u.Path == "" || u.Path == "/") && httpsAuthority(u) == target {
			return true
		}
	}
	return false
}
