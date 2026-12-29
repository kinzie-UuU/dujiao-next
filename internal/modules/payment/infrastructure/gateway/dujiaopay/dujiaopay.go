package dujiaopay

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/common"
)

const webhookTimeTolerance = 5 * time.Minute

var (
	ErrConfigInvalid = errors.New("legacy gateway config invalid")

	ErrResponseInvalid  = errors.New("legacy gateway response invalid")
	ErrSignatureInvalid = errors.New("legacy gateway signature invalid")
	ErrUnsupportedToken = errors.New("legacy gateway token unsupported")
)

// Config preserves legacy channel settings for receipt verification and deactivation.
type Config struct {
	APIBaseURL     string `json:"api_base_url"`
	APIKeyID       string `json:"api_key_id"`
	APISecret      string `json:"api_secret"`
	WebhookSecret  string `json:"webhook_secret"`
	OrderMode      string `json:"order_mode"` // 订单接口模式：transaction/cashier
	Chain          string `json:"chain"`
	TokenID        string `json:"token_id"`
	AllowedMethods string `json:"allowed_methods"` // cashier 模式限定可选 token_id，逗号分隔；留空不限制
	FiatCurrency   string `json:"fiat_currency"`
	SuccessURL     string `json:"success_url"`
	CancelURL      string `json:"cancel_url"`
}

// WebhookEvent 是通过签名校验后的 DujiaoPay Webhook 事件。
type WebhookEvent struct {
	EventID         string
	EventType       string
	EventVersion    string
	CreatedAt       *time.Time
	OrderID         string
	MerchantOrderID string
	FiatCurrency    string
	FiatAmount      string
	TransactionID   string
	Status          string
	PaidAt          *time.Time
	Raw             map[string]interface{}
}

// ParseConfig 把 channel.ConfigJSON 转为 Config。
func ParseConfig(raw map[string]interface{}) (*Config, error) {
	return common.ParseConfig[Config](raw, ErrConfigInvalid)
}

// Normalize 统一配置字段格式。
func (c *Config) Normalize() {
	if c == nil {
		return
	}
	c.APIBaseURL = strings.TrimRight(strings.TrimSpace(c.APIBaseURL), "/")
	c.APIKeyID = strings.TrimSpace(c.APIKeyID)
	c.APISecret = strings.TrimSpace(c.APISecret)
	c.WebhookSecret = strings.TrimSpace(c.WebhookSecret)
	c.OrderMode = strings.ToLower(strings.TrimSpace(c.OrderMode))
	c.Chain = strings.ToLower(strings.TrimSpace(c.Chain))
	c.TokenID = strings.ToLower(strings.TrimSpace(c.TokenID))
	c.AllowedMethods = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(c.AllowedMethods), " ", ""))
	c.FiatCurrency = strings.ToUpper(strings.TrimSpace(c.FiatCurrency))
	c.SuccessURL = strings.TrimSpace(c.SuccessURL)
	c.CancelURL = strings.TrimSpace(c.CancelURL)
	if c.OrderMode == "" {
		c.OrderMode = constants.PaymentDujiaoPayOrderModeTransaction
	}
	if c.OrderMode == constants.PaymentDujiaoPayOrderModeCashier {
		c.Chain = ""
		c.TokenID = ""
	} else {
		c.AllowedMethods = ""
	}
	if c.FiatCurrency == "" {
		c.FiatCurrency = strings.ToUpper(constants.SiteCurrencyDefault)
	}
	if c.Chain == "" && c.TokenID != "" {
		c.Chain = ResolveChain(c.TokenID)
	}
}

// ValidateConfig 校验 DujiaoPay 必填配置。
func ValidateConfig(cfg *Config) error {
	if cfg == nil {
		return fmt.Errorf("%w: config is nil", ErrConfigInvalid)
	}
	cfg.Normalize()
	checks := []struct {
		field string
		value string
	}{
		{"api_base_url", cfg.APIBaseURL},
		{"api_key_id", cfg.APIKeyID},
		{"api_secret", cfg.APISecret},
		{"webhook_secret", cfg.WebhookSecret},
		{"fiat_currency", cfg.FiatCurrency},
	}
	for _, check := range checks {
		if strings.TrimSpace(check.value) == "" {
			return fmt.Errorf("%w: %s is required", ErrConfigInvalid, check.field)
		}
	}
	if cfg.OrderMode != constants.PaymentDujiaoPayOrderModeTransaction && cfg.OrderMode != constants.PaymentDujiaoPayOrderModeCashier {
		return fmt.Errorf("%w: order_mode is invalid", ErrConfigInvalid)
	}
	if cfg.OrderMode == constants.PaymentDujiaoPayOrderModeCashier {
		for _, tokenID := range cfg.AllowedMethodList() {
			// 只要求能推导出 chain，不限定在内置映射表内，便于上游新增链或代币时直接配置。
			if ResolveChain(tokenID) == "" {
				return fmt.Errorf("%w: %s", ErrUnsupportedToken, tokenID)
			}
		}
		return nil
	}
	if cfg.TokenID == "" {
		return fmt.Errorf("%w: token_id is required", ErrConfigInvalid)
	}
	if cfg.Chain == "" {
		return fmt.Errorf("%w: %s", ErrUnsupportedToken, cfg.TokenID)
	}
	return nil
}

// AllowedMethodList 返回去重后的 cashier 模式可选 token_id 列表（保持配置顺序）。
func (c *Config) AllowedMethodList() []string {
	if c == nil || strings.TrimSpace(c.AllowedMethods) == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var list []string
	for _, item := range strings.Split(c.AllowedMethods, ",") {
		tokenID := strings.ToLower(strings.TrimSpace(item))
		if tokenID == "" {
			continue
		}
		if _, ok := seen[tokenID]; ok {
			continue
		}
		seen[tokenID] = struct{}{}
		list = append(list, tokenID)
	}
	return list
}

// ResolveChain 根据 DujiaoPay token_id 推导 chain。
// 内置映射命中时直接返回；未收录的 token_id 按 DujiaoPay 的 "<chain>-<token>" 命名约定，
// 从最后一个连字符处切分（x-layer-usdt0 -> x-layer），使上游新增链或代币时无需同步改代码。
// 无法推导出 chain 的值返回空字符串，由 ValidateConfig 拒绝。
func ResolveChain(tokenID string) string {
	tokenID = strings.ToLower(strings.TrimSpace(tokenID))
	if chain, ok := supportedTokenChains[tokenID]; ok {
		return chain
	}
	if idx := strings.LastIndex(tokenID, "-"); idx > 0 && idx < len(tokenID)-1 {
		return tokenID[:idx]
	}
	return ""
}

// IsSupportedTokenID 判断 token_id 是否已收录在内置映射表中。
// 该表仅用于精确解析 chain，不再作为准入白名单：未收录但符合命名约定的 token_id
// 同样可用，准入条件是 ResolveChain 能推导出非空 chain。
func IsSupportedTokenID(tokenID string) bool {
	_, ok := supportedTokenChains[strings.ToLower(strings.TrimSpace(tokenID))]
	return ok
}

var supportedTokenChains = map[string]string{
	"tron-trx":       "tron",
	"tron-usdt":      "tron",
	"ethereum-eth":   "ethereum",
	"ethereum-usdt":  "ethereum",
	"ethereum-usdc":  "ethereum",
	"bsc-bnb":        "bsc",
	"bsc-usdt":       "bsc",
	"bsc-usdc":       "bsc",
	"polygon-usdc":   "polygon",
	"polygon-usdt0":  "polygon",
	"base-usdc":      "base",
	"arbitrum-usdc":  "arbitrum",
	"arbitrum-usdt0": "arbitrum",
	"plasma-usdt0":   "plasma",
	"x-layer-usdt0":  "x-layer",
	"solana-usdc":    "solana",
	"solana-usdt":    "solana",
	"aptos-usdc":     "aptos",
	"aptos-usdt":     "aptos",
}

// ParseWebhook 校验 DujiaoPay webhook 签名并解析事件。
func ParseWebhook(cfg *Config, headers map[string]string, body []byte, now time.Time) (*WebhookEvent, error) {
	if cfg == nil {
		return nil, fmt.Errorf("%w: config is nil", ErrConfigInvalid)
	}
	cfg.Normalize()
	if cfg.WebhookSecret == "" {
		return nil, fmt.Errorf("%w: webhook_secret is required", ErrConfigInvalid)
	}
	timestamp := headerValue(headers, "DJP-Webhook-Timestamp")
	signature := headerValue(headers, "DJP-Webhook-Signature")
	if timestamp == "" || signature == "" {
		return nil, fmt.Errorf("%w: missing webhook signature headers", ErrSignatureInvalid)
	}
	if now.IsZero() {
		now = time.Now()
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid webhook timestamp", ErrSignatureInvalid)
	}
	eventTime := time.Unix(ts, 0)
	if now.Sub(eventTime) > webhookTimeTolerance || eventTime.Sub(now) > webhookTimeTolerance {
		return nil, fmt.Errorf("%w: webhook timestamp outside tolerance", ErrSignatureInvalid)
	}

	mac := hmac.New(sha256.New, []byte(cfg.WebhookSecret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)
	want := mac.Sum(nil)
	got, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(signature), "sha256="))
	if err != nil || !hmac.Equal(got, want) {
		return nil, fmt.Errorf("%w: webhook signature mismatch", ErrSignatureInvalid)
	}

	var envelope webhookEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("%w: decode webhook failed", ErrResponseInvalid)
	}
	var raw map[string]interface{}
	_ = json.Unmarshal(body, &raw)

	createdAt := parseTimePtr(envelope.CreatedAt)
	paidAt := parseTimePtr(envelope.Data.PaidAt)
	if paidAt == nil && envelope.EventType == "order.paid" {
		paidAt = createdAt
	}

	eventID := strings.TrimSpace(envelope.EventID)
	if eventID == "" {
		eventID = strings.TrimSpace(headerValue(headers, "DJP-Webhook-ID"))
	}
	eventType := strings.TrimSpace(envelope.EventType)
	status := toPaymentStatus(eventType)
	orderID := strings.TrimSpace(envelope.Data.OrderID)
	merchantOrderID := strings.TrimSpace(envelope.Data.MerchantOrderID)
	if status != "" && (eventID == "" || orderID == "" || merchantOrderID == "") {
		return nil, fmt.Errorf("%w: missing event_id/order_id/merchant_order_id", ErrResponseInvalid)
	}
	transactionID := strings.TrimSpace(envelope.Data.TxID)
	if transactionID == "" {
		transactionID = strings.TrimSpace(envelope.Data.TxHash)
	}

	return &WebhookEvent{
		EventID:         eventID,
		EventType:       eventType,
		EventVersion:    strings.TrimSpace(envelope.EventVersion),
		CreatedAt:       createdAt,
		OrderID:         orderID,
		MerchantOrderID: merchantOrderID,
		FiatCurrency:    strings.ToUpper(strings.TrimSpace(envelope.Data.FiatCurrency)),
		FiatAmount:      strings.TrimSpace(envelope.Data.FiatAmount),
		TransactionID:   transactionID,
		Status:          status,
		PaidAt:          paidAt,
		Raw:             raw,
	}, nil
}

type webhookEnvelope struct {
	EventID      string      `json:"event_id"`
	EventType    string      `json:"event_type"`
	EventVersion string      `json:"event_version"`
	CreatedAt    string      `json:"created_at"`
	Data         webhookData `json:"data"`
}

type webhookData struct {
	OrderID         string `json:"order_id"`
	MerchantOrderID string `json:"merchant_order_id"`
	FiatCurrency    string `json:"fiat_currency"`
	FiatAmount      string `json:"fiat_amount"`
	TxID            string `json:"tx_id"`
	// TxHash 兼容早期 DujiaoPay webhook 字段；当前公开契约使用 tx_id。
	TxHash string `json:"tx_hash"`
	PaidAt string `json:"paid_at"`
}

func toPaymentStatus(eventType string) string {
	switch strings.TrimSpace(eventType) {
	case "order.paid":
		return constants.PaymentStatusSuccess
	case "order.expired":
		return constants.PaymentStatusExpired
	case "order.canceled":
		return constants.PaymentStatusFailed
	default:
		return ""
	}
}

func headerValue(headers map[string]string, name string) string {
	if len(headers) == 0 {
		return ""
	}
	if value := strings.TrimSpace(headers[name]); value != "" {
		return value
	}
	for key, value := range headers {
		if strings.EqualFold(key, name) {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func parseTimePtr(value string) *time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil
	}
	return &parsed
}
