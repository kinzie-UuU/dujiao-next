package upstream

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const vipAccount = "vip.account@gmail.com|synthetic-password|+12025550123|https://otp.example/code?token=synthetic"
const vipPayload = "vip.account@gmail.com----synthetic-password----+12025550123----https://otp.example/code?token=synthetic"

func TestGmailVIPPreservesOnlyReviewedFourFieldContract(t *testing.T) {
	got, key, err := FormatFangfangGmailVIPAccount(packedGmailAccount(vipAccount))
	if err != nil || got != vipPayload || key != "vip.account@gmail.com" {
		t.Fatal("VIP account rejected or delivery fields changed")
	}
	for _, bad := range []string{
		packedGmailUser, vipAccount + "|extra", vipAccount + "\n", vipAccount + "\t", vipAccount + "----",
		strings.Replace(vipAccount, "@gmail.com", "@example.com", 1),
		strings.Replace(vipAccount, "synthetic-password", " ", 1),
		strings.Replace(vipAccount, "+12025550123", "recovery@example.com", 1),
		strings.Replace(vipAccount, "+12025550123", "12", 1),
		strings.Replace(vipAccount, "https://otp.example/code?token=synthetic", "javascript:alert(1)", 1),
		strings.Replace(vipAccount, "https://otp.example/code?token=synthetic", "/relative", 1),
		strings.Replace(vipAccount, "https://otp.example", "https://user:pass@otp.example", 1),
		strings.Replace(vipAccount, "https://otp.example", "https://", 1),
	} {
		if _, _, err := FormatFangfangGmailVIPAccount(packedGmailAccount(bad)); err == nil {
			t.Fatal("invalid VIP contract accepted")
		}
	}
	for _, field := range []string{"password", "verifyEmail", "otherInfo", "expiryText"} {
		raw, _ := json.Marshal(map[string]any{"user": vipAccount, field: "ambiguous"})
		if _, _, err := FormatFangfangGmailVIPAccount(raw); err == nil {
			t.Fatal("ambiguous packed and structured fields accepted")
		}
	}
	if _, _, err := FormatFangfangGmailAccount(packedGmailAccount(vipAccount)); err == nil {
		t.Fatal("VIP accepted as aged Gmail")
	}
}

const vip2FA = "vip.account@gmail.com|synthetic-password|JBSWY3DPEHPK3PXP"

func TestGmailVIPStableIDAndPurchaseContract(t *testing.T) {
	for _, tc := range []struct {
		name     string
		product  string
		accounts []json.RawMessage
		ok       bool
	}{
		{"valid", FangfangGmailVIPProductID, []json.RawMessage{packedGmailAccount(vip2FA)}, true},
		{"duplicate", FangfangGmailVIPProductID, []json.RawMessage{packedGmailAccount(vip2FA), packedGmailAccount(strings.Replace(vip2FA, "vip.account", "VIP.ACCOUNT", 1))}, false},
		{"previous phone version", FangfangGmailVIPProductID, []json.RawMessage{packedGmailAccount(vipAccount)}, false},
		{"old Gmail account", FangfangGmailVIPProductID, []json.RawMessage{packedGmailAccount(packedGmailUser)}, false},
		{"wrong returned product", FangfangGmailProductID, []json.RawMessage{packedGmailAccount(vip2FA)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := len(tc.accounts)
			raw, _ := json.Marshal(map[string]any{"success": true, "order": map[string]any{"orderCode": "VIP_TEST", "status": "completed", "productId": tc.product, "productType": "account", "quantity": n, "bonusQuantity": 0, "finalQuantity": n}, "payment": map[string]any{"amount": 1.87, "currency": "USD"}, "delivery": map[string]any{"accounts": tc.accounts}})
			calls := 0
			a := fangfangTestClient(t, func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodGet {
					return fangfangTestResponse(200, fangfangCatalog(`{"productId":"`+FangfangGmailVIPProductID+`","name":"Gmail VIP","description":"格式：Gmail |密码 |双重验证","productType":"account","price":{"amount":1.87,"currency":"USD"},"availability":{"available":3}}`)), nil
				}
				calls++
				return fangfangTestResponse(200, string(raw)), nil
			})
			p, err := a.GetProduct(context.Background(), 4)
			if err != nil || p.ID != 4 || p.SKUs[0].SKUCode != FangfangGmailVIPProductID {
				t.Fatal("VIP stable ID not distinct")
			}
			out, err := (&FangfangPurchaseClient{adapter: a}).PurchaseOnce(context.Background(), FangfangPurchaseRequest{ProductID: FangfangGmailVIPProductID, Quantity: n, IdempotencyKey: "vip-test-once", PreflightMaxUSD: "3.74"})
			if calls != 1 || out == nil || string(out.RawResponse) != string(raw) {
				t.Fatal("receipt changed or purchase repeated")
			}
			if tc.ok && err != nil {
				t.Fatal("valid VIP purchase rejected")
			}
			if !tc.ok {
				fangfangRequirePurchaseKind(t, err, "uncertain")
			}
		})
	}
}

func TestGmailVIPPreflightRejectsWithoutPOST(t *testing.T) {
	for _, price := range []string{"1.88", "1.87"} {
		stock := "1"
		if price == "1.87" {
			stock = "0"
		}
		a := fangfangTestClient(t, func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodGet {
				t.Fatal("failed preflight sent POST")
			}
			return fangfangTestResponse(200, fangfangCatalog(`{"productId":"`+FangfangGmailVIPProductID+`","name":"Gmail VIP","description":"格式：Gmail |密码 |双重验证","productType":"account","price":{"amount":`+price+`,"currency":"USD"},"availability":{"available":`+stock+`}}`)), nil
		})
		out, err := (&FangfangPurchaseClient{adapter: a}).PurchaseOnce(context.Background(), FangfangPurchaseRequest{ProductID: FangfangGmailVIPProductID, Quantity: 1, IdempotencyKey: "vip-preflight", PreflightMaxUSD: "1.87"})
		if out != nil {
			t.Fatal("preflight unexpectedly produced receipt")
		}
		fangfangRequirePurchaseKind(t, err, "rejected")
	}
}

func TestGmailVIPTwoFactorFields(t *testing.T) {
	const expected = "vip.account@gmail.com----synthetic-password----JBSWY3DPEHPK3PXP"
	for _, raw := range []json.RawMessage{
		packedGmailAccount(vip2FA),
		packedGmailAccount(strings.Replace(vip2FA, "JBSWY3DPEHPK3PXP", "jbsw y3dp ehpk 3pxp", 1)),
		json.RawMessage(`{"user":"vip.account@gmail.com","password":"synthetic-password","verifyEmail":"JBSWY3DPEHPK3PXP"}`),
		json.RawMessage(`{"user":"vip.account@gmail.com","password":"synthetic-password","otherInfo":"JBSWY3DPEHPK3PXP"}`),
	} {
		got, key, err := FormatFangfangGmailVIP2FAAccount(raw)
		if err != nil || key != "vip.account@gmail.com" || got != expected {
			t.Fatal("unexpected VIP delivery fields")
		}
	}
	for _, bad := range []string{vipAccount, packedGmailUser, vip2FA + "|extra", vip2FA + "\n", vip2FA + "A", strings.Replace(vip2FA, "@gmail.com", "@example.com", 1), strings.Replace(vip2FA, "synthetic-password", "", 1), strings.Replace(vip2FA, "synthetic-password", "----", 1), strings.Replace(vip2FA, "JBSWY3DPEHPK3PXP", "recovery@example.com", 1)} {
		if _, _, err := FormatFangfangGmailVIP2FAAccount(packedGmailAccount(bad)); err == nil {
			t.Fatal("invalid VIP fields accepted")
		}
	}
	for _, field := range []string{"password", "verifyEmail", "otherInfo", "expiryText"} {
		raw, _ := json.Marshal(map[string]string{"user": vip2FA, field: "unknown"})
		if _, _, err := FormatFangfangGmailVIP2FAAccount(raw); err == nil {
			t.Fatal("ambiguous VIP fields accepted")
		}
	}
}

func TestGmailVIPRejectsSameIDWithChangedDeliveryBeforePurchase(t *testing.T) {
	a := fangfangTestClient(t, func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet {
			t.Fatal("attempted to buy old format under same ID")
		}
		return fangfangTestResponse(200, fangfangCatalog(`{"productId":"`+FangfangGmailVIPProductID+`","name":"Gmail VIP","description":"格式：Gmail | 密码 | 手机 | 获取验证码的链接","productType":"account","price":{"amount":1.43,"currency":"USD"},"availability":{"available":3}}`)), nil
	})
	if _, err := a.GetProduct(context.Background(), 4); err == nil {
		t.Fatal("advertised wrong VIP format")
	}
	_, err := (&FangfangPurchaseClient{adapter: a}).PurchaseOnce(context.Background(), FangfangPurchaseRequest{ProductID: FangfangGmailVIPProductID, Quantity: 1, IdempotencyKey: "vip-format", PreflightMaxUSD: "1.87"})
	fangfangRequirePurchaseKind(t, err, "rejected")
}

func TestGmailVIPStructuredAlternateFactor(t *testing.T) {
	for _, tc := range []struct {
		other string
		ok    bool
	}{
		{"jbsw y3dp ehpk 3pxp", true},
		{"Note: first login", true},
		{"AAAAAAAAAAAAAAAA", false},
		{"unknown", false},
	} {
		raw, _ := json.Marshal(map[string]string{"user": "vip@gmail.com", "password": " pass ", "verifyEmail": "JBSWY3DPEHPK3PXP", "otherInfo": tc.other})
		got, _, err := FormatFangfangGmailVIP2FAAccount(raw)
		if tc.ok != (err == nil) || tc.ok && got != "vip@gmail.com---- pass ----JBSWY3DPEHPK3PXP" {
			t.Error("incorrect structured VIP delivery")
		}
	}
}

func TestGmailVIPCatalogAlternateLabels(t *testing.T) {
	a := fangfangTestClient(t, func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet {
			t.Fatal("unexpected purchase")
		}
		return fangfangTestResponse(200, fangfangCatalog(`{"productId":"`+FangfangGmailVIPProductID+`","name":"Gmail VIP","description":"格式：Gmail |pass |2FA\nSample","productType":"account","price":{"amount":1.87,"currency":"USD"},"availability":{"available":6}}`)), nil
	})
	p, err := a.GetProduct(t.Context(), 4)
	if err != nil || len(p.SKUs) != 1 || p.SKUs[0].StockQuantity != 6 {
		t.Fatal("VIP 2FA translation rejected")
	}
}
