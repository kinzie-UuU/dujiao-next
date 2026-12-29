package dujiaopayadapter

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"

	"github.com/shopspring/decimal"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
)

func TestDujiaoPayAdapter_Type(t *testing.T) {
	a := NewDujiaoPayAdapter()
	want := constants.PaymentProviderDujiaoPay + ":"
	if got := a.Type(); got != want {
		t.Fatalf("Type() = %q, want %q", got, want)
	}
}

func TestDujiaoPayAdapter_ValidateConfig_UnsupportedToken(t *testing.T) {
	a := NewDujiaoPayAdapter()
	base := jsonmap.JSON{
		"api_base_url":   "https://api.example.com",
		"api_key_id":     "key-1",
		"api_secret":     "secret-1",
		"webhook_secret": "whsec-1",
		"fiat_currency":  "USD",
	}

	// 未收录但符合 "<chain>-<token>" 约定的 token_id 允许配置，DujiaoPay 新增链时无需改代码。
	if err := a.ValidateConfig(base, "doge-usdt"); err != nil {
		t.Fatalf("unlisted but resolvable token_id should pass: %v", err)
	}

	// 无法推导出 chain 的 token_id 仍然拒绝，避免发出 chain 为空的建单请求。
	err := a.ValidateConfig(base, "dogeusdt")
	if err == nil {
		t.Fatalf("expected unsupported token error")
	}
	if !errors.Is(err, paymentcontract.ErrGatewayUnsupportedChannel) {
		t.Fatalf("expected paymentcontract.ErrGatewayUnsupportedChannel, got %v", err)
	}

	// 逃生舱：命名不符合约定时，显式配置 chain 后仍可使用。
	withExplicitChain := jsonmap.JSON{}
	for k, v := range base {
		withExplicitChain[k] = v
	}
	withExplicitChain["chain"] = "doge"
	if err := a.ValidateConfig(withExplicitChain, "dogeusdt"); err != nil {
		t.Fatalf("explicit chain should allow an unconventional token_id: %v", err)
	}
}

func TestDujiaoPayAdapter_ValidateConfig_CashierMode(t *testing.T) {
	a := NewDujiaoPayAdapter()
	base := jsonmap.JSON{
		"api_base_url":    "https://api.example.com",
		"api_key_id":      "key-1",
		"api_secret":      "secret-1",
		"webhook_secret":  "whsec-1",
		"fiat_currency":   "USD",
		"order_mode":      "cashier",
		"allowed_methods": "tron-usdt,base-usdc",
	}

	if err := a.ValidateConfig(base, "dujiaopay"); err != nil {
		t.Fatalf("cashier channel_type dujiaopay should pass: %v", err)
	}
	if err := a.ValidateConfig(base, "tron-usdt"); !errors.Is(err, paymentcontract.ErrGatewayUnsupportedChannel) {
		t.Fatalf("cashier with token channel_type should fail, got %v", err)
	}

	transaction := jsonmap.JSON{
		"api_base_url":   "https://api.example.com",
		"api_key_id":     "key-1",
		"api_secret":     "secret-1",
		"webhook_secret": "whsec-1",
		"fiat_currency":  "USD",
	}
	if err := a.ValidateConfig(transaction, "dujiaopay"); err == nil {
		t.Fatalf("transaction with channel_type dujiaopay should fail")
	}
	if err := a.ValidateConfig(transaction, "tron-usdt"); err != nil {
		t.Fatalf("transaction with token channel_type should pass: %v", err)
	}
}

func TestLegacyAdapterRejectsNewTransactionsWithoutRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("retired payment channel sent a request")
	}))
	defer server.Close()
	for _, tc := range []struct{ mode, token, interaction, allowed string }{
		{"cashier", "dujiaopay", "redirect", "tron-usdt,base-usdc"},
		{"cashier", "dujiaopay", "redirect", ""},
		{"cashier", "dujiaopay", "qrcode", ""},
		{"transaction", "tron-usdt", "qrcode", ""},
		{"transaction", "tron-usdt", "redirect", ""},
	} {
		cfg := jsonmap.JSON{"api_base_url": server.URL, "api_key_id": "test", "api_secret": "synthetic", "webhook_secret": "synthetic", "fiat_currency": "USD", "order_mode": tc.mode, "allowed_methods": tc.allowed}
		input := paymentcontract.GatewayCreateInput{ChannelType: tc.token, Amount: money.FromDecimal(decimal.NewFromInt(10)), Extra: map[string]interface{}{"interaction_mode": tc.interaction}}
		got, err := NewDujiaoPayAdapter().CreatePayment(context.Background(), cfg, input)
		if got != nil || !errors.Is(err, paymentcontract.ErrGatewayUnsupportedChannel) {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}

func TestDujiaoPayAdapter_ParseWebhookMapsFiatFactsAndTransactionID(t *testing.T) {
	body := []byte(`{"event_id":"evt_paid","event_type":"order.paid","event_version":"v1","created_at":"2026-06-06T12:00:00Z","data":{"order_id":"do_paid","merchant_order_id":"PAY-PAID","fiat_currency":"usd","fiat_amount":"20.00","payable_amount":"20.145","tx_id":"0xpaid","paid_at":"2026-06-06T12:00:01Z"}}`)
	mac := hmac.New(sha256.New, []byte("whsec-1"))
	mac.Write([]byte("1750000000."))
	mac.Write(body)
	signature := hex.EncodeToString(mac.Sum(nil))

	a := NewDujiaoPayAdapter()
	webhooker, ok := a.(paymentcontract.GatewayWebhooker)
	if !ok {
		t.Fatalf("DujiaoPay adapter must implement GatewayWebhooker")
	}
	result, err := webhooker.ParseWebhook(context.Background(), jsonmap.JSON{
		"webhook_secret": "whsec-1",
	}, map[string]string{
		"DJP-Webhook-Timestamp": "1750000000",
		"DJP-Webhook-Signature": signature,
	}, body, time.Unix(1750000010, 0))
	if err != nil {
		t.Fatalf("ParseWebhook failed: %v", err)
	}
	if result.Amount.Decimal.Cmp(decimal.RequireFromString("20.00")) != 0 {
		t.Fatalf("Amount = %s, want 20.00", result.Amount.String())
	}
	if result.Currency != "USD" {
		t.Fatalf("Currency = %q, want USD", result.Currency)
	}
	if result.Payload["tx_id"] != "0xpaid" {
		t.Fatalf("payload tx_id = %v, want 0xpaid", result.Payload["tx_id"])
	}
}
