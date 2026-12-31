package upstream

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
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
	apiHeaders     = signingHeaders{HeaderApiKey, HeaderTimestamp, HeaderSignature}
	channelHeaders = signingHeaders{"UuUAiGC-Channel-Key", "UuUAiGC-Channel-Timestamp", "UuUAiGC-Channel-Signature"}
)

// ReadAPIHeaders is shared by the upstream API and incoming fulfillment callbacks.
func ReadAPIHeaders(h http.Header) (key, stamp, signature string, ok bool) {
	return readHeaders(h, apiHeaders)
}

func ReadChannelHeaders(h http.Header) (key, stamp, signature string, ok bool) {
	return readHeaders(h, channelHeaders)
}

// Reserve authentication suffixes on signed routes, including fields from
// retired integrations. Allow unrelated proxy, tracing and HTTP headers.
func ambiguousAuthField(name string) bool {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, "x-") {
		return false
	}
	for _, suffix := range []string{"-api-key", "-channel-key", "-timestamp", "-signature"} {
		if prefix, ok := strings.CutSuffix(name, suffix); ok && (prefix == "uuuaigc" || strings.Contains(prefix, "-")) {
			return true
		}
	}
	return false
}

// Header.Get alone discards repeated values. A proxy may also join them with commas.
func readHeaders(h http.Header, headers signingHeaders) (string, string, string, bool) {
	var values [3]string
headersLoop:
	for name, fields := range h {
		for i, field := range headers {
			if !strings.EqualFold(name, field) {
				continue
			}
			if values[i] != "" || len(fields) != 1 || strings.TrimSpace(fields[0]) == "" || strings.Contains(fields[0], ",") {
				return "", "", "", false
			}
			values[i] = fields[0]
			continue headersLoop
		}
		if ambiguousAuthField(name) {
			return "", "", "", false
		}
	}
	if values[0] == "" || values[1] == "" || values[2] == "" {
		return "", "", "", false
	}
	return values[0], values[1], values[2], true
}

func SetSupplierHeaders(r *http.Request, key string, stamp int64, signature string) {
	setHeaders(r, apiHeaders, key, stamp, signature)
}

func SetCallbackHeaders(r *http.Request, key string, stamp int64, signature string) {
	setHeaders(r, apiHeaders, key, stamp, signature)
}

func SetChannelHeaders(r *http.Request, key string, stamp int64, signature string) {
	setHeaders(r, channelHeaders, key, stamp, signature)
}

// Call only on a fresh request. Never retry a transaction under another prefix.
func setHeaders(r *http.Request, names signingHeaders, key string, stamp int64, signature string) {
	r.Header.Set(names[0], key)
	r.Header.Set(names[1], strconv.FormatInt(stamp, 10))
	r.Header.Set(names[2], signature)
}
