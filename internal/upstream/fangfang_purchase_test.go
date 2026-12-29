package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const fangfangPurchaseFixture = `{"success":true,"order":{"orderCode":"ORDER_123","status":"completed","productId":"6aeedc6cadf360530f5faf80","productType":"account","quantity":1,"bonusQuantity":0,"finalQuantity":1},"payment":{"amount":0.96,"currency":"USD"},"delivery":{"accounts":[{"user":"buyer@example.com","password":"private-delivery","otherInfo":"preserved"}]}}`

func fangfangPurchaseInput() FangfangPurchaseRequest {
	return FangfangPurchaseRequest{ProductID: "6aeedc6cadf360530f5faf80", Quantity: 1, IdempotencyKey: "order-fixed-123", PreflightMaxUSD: "1.00"}
}
func fangfangPurchaseMock(t *testing.T, post fangfangTestTransport) *FangfangPurchaseClient {
	t.Helper()
	a := fangfangTestClient(t, func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			if r.URL.String() != fangfangOrigin+"/api/v2/telegram-buyer/products" {
				t.Fatalf("unexpected preflight path")
			}
			return fangfangTestResponse(200, `{"success":true,"walletCurrency":"USD","products":[`+fangfangMuseFixture+`]}`), nil
		}
		return post(r)
	})
	return &FangfangPurchaseClient{adapter: a}
}
func fangfangRequirePurchaseKind(t *testing.T, err error, kind string) *FangfangPurchaseError {
	t.Helper()
	var e *FangfangPurchaseError
	if !errors.As(err, &e) || e.Kind != kind {
		t.Fatalf("expected %s, got %v", kind, err)
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private-delivery") {
		t.Fatal("secret leaked")
	}
	return e
}
func TestFangfangPurchaseSuccess(t *testing.T) {
	calls := 0
	c := fangfangPurchaseMock(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.String() != fangfangOrigin+"/api/v2/telegram-buyer/purchase" || r.Header.Get("Idempotency-Key") != "order-fixed-123" || r.GetBody != nil || r.Header.Get("Content-Type") != "application/json" {
			t.Fatal("unsafe request")
		}
		b, _ := io.ReadAll(r.Body)
		var data map[string]any
		if json.Unmarshal(b, &data) != nil || len(data) != 3 || data["key"] != "secret-do-not-log" || data["quantity"] != float64(1) || data["product_id"] != fangfangPurchaseInput().ProductID {
			t.Fatal("invalid request body")
		}
		return fangfangTestResponse(200, fangfangPurchaseFixture), nil
	})
	out, err := c.PurchaseOnce(context.Background(), fangfangPurchaseInput())
	if err != nil || calls != 1 || out.OrderCode != "ORDER_123" || out.AmountUSD != "0.96" || out.FinalQuantity != 1 || !strings.Contains(string(out.Accounts[0]), "preserved") {
		t.Fatalf("purchase did not preserve validated result: %v", err)
	}
}
func TestFangfangPurchaseValidationNoPost(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*FangfangPurchaseRequest)
		kind   string
	}{
		{"unknown product", func(r *FangfangPurchaseRequest) { r.ProductID = "6aeedc6cadf360530f5faf81" }, "invalid_request"},
		{"zero quantity", func(r *FangfangPurchaseRequest) { r.Quantity = 0 }, "invalid_request"},
		{"too many", func(r *FangfangPurchaseRequest) { r.Quantity = 1001 }, "invalid_request"},
		{"missing key", func(r *FangfangPurchaseRequest) { r.IdempotencyKey = "" }, "invalid_request"},
		{"header injection", func(r *FangfangPurchaseRequest) { r.IdempotencyKey = "abcdefgh\r\nInjected: x" }, "invalid_request"},
		{"missing cap", func(r *FangfangPurchaseRequest) { r.PreflightMaxUSD = "" }, "invalid_request"},
		{"price cap", func(r *FangfangPurchaseRequest) { r.PreflightMaxUSD = "0.95" }, "rejected"},
		{"stock", func(r *FangfangPurchaseRequest) { r.Quantity = 4; r.PreflightMaxUSD = "10" }, "rejected"},
		{"missing allowlisted item", func(r *FangfangPurchaseRequest) { r.ProductID = "6a4b4d7d1827db4ca39bb8be" }, "rejected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fangfangPurchaseMock(t, func(*http.Request) (*http.Response, error) { t.Fatal("must not POST"); return nil, nil })
			in := fangfangPurchaseInput()
			tc.mutate(&in)
			_, err := c.PurchaseOnce(context.Background(), in)
			fangfangRequirePurchaseKind(t, err, tc.kind)
		})
	}
}
func TestFangfangPurchaseUncertainNeverRetries(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		network    bool
	}{
		{"timeout", "", 0, true},
		{"server error", `{"success":false}`, 503, false},
		{"in progress", `{"success":false}`, 409, false},
		{"non JSON", "private-secret", 200, false},
		{"missing success", `{}`, 200, false},
		{"wrong currency", strings.Replace(fangfangPurchaseFixture, `"USD"`, `"VND"`, 1), 200, false},
		{"wrong product", strings.Replace(fangfangPurchaseFixture, "6aeedc6cadf360530f5faf80", "6a4b4d7d1827db4ca39bb8be", 1), 200, false},
		{"wrong quantity", strings.Replace(fangfangPurchaseFixture, `"quantity":1`, `"quantity":2`, 1), 200, false},
		{"wrong final count", strings.Replace(fangfangPurchaseFixture, `"finalQuantity":1`, `"finalQuantity":2`, 1), 200, false},
		{"missing bonus", strings.Replace(fangfangPurchaseFixture, `"bonusQuantity":0,`, "", 1), 200, false},
		{"missing delivery password", strings.Replace(fangfangPurchaseFixture, `"password":"private-delivery"`, `"password":""`, 1), 200, false},
		{"paid not completed", strings.Replace(fangfangPurchaseFixture, `"completed"`, `"paid"`, 1), 200, false},
		{"over cap", strings.Replace(fangfangPurchaseFixture, `"amount":0.96`, `"amount":1.01`, 1), 200, false},
		{"missing amount", strings.Replace(fangfangPurchaseFixture, `"amount":0.96,`, "", 1), 200, false},
		{"oversize", strings.Repeat("x", fangfangResponseLimit+1), 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := fangfangPurchaseMock(t, func(*http.Request) (*http.Response, error) {
				calls++
				if tc.network {
					return nil, errors.New("secret transport error")
				}
				return fangfangTestResponse(tc.status, tc.body), nil
			})
			out, err := c.PurchaseOnce(context.Background(), fangfangPurchaseInput())
			e := fangfangRequirePurchaseKind(t, err, "uncertain")
			if calls != 1 || (tc.network && out != nil) || (!tc.network && (out == nil || string(out.RawResponse) != tc.body)) {
				t.Fatal("must never retry or deliver uncertain purchase")
			}
			if strings.Contains(tc.body, `"orderCode":"ORDER_123"`) && e.OrderCode != "ORDER_123" {
				t.Fatal("missing reconciliation reference")
			}
		})
	}
}
func TestFangfangPurchaseExplicitRejection(t *testing.T) {
	for _, status := range []int{400, 401, 403, 429} {
		c := fangfangPurchaseMock(t, func(*http.Request) (*http.Response, error) {
			return fangfangTestResponse(status, `{"success":false,"message":"secret"}`), nil
		})
		_, err := c.PurchaseOnce(context.Background(), fangfangPurchaseInput())
		fangfangRequirePurchaseKind(t, err, "uncertain")
	}
}

func TestFangfangPurchasePreservesDeliveryOnUncertainResponse(t *testing.T) {
	for _, status := range []int{200, 503} {
		body := strings.Replace(fangfangPurchaseFixture, `"amount":0.96`, `"amount":1.01`, 1)
		c := fangfangPurchaseMock(t, func(*http.Request) (*http.Response, error) {
			return fangfangTestResponse(status, body), nil
		})
		out, err := c.PurchaseOnce(context.Background(), fangfangPurchaseInput())
		fangfangRequirePurchaseKind(t, err, "uncertain")
		if out == nil || out.HTTPStatus != status || string(out.RawResponse) != body || len(out.Accounts) != 1 || !strings.Contains(string(out.Accounts[0]), "private-delivery") {
			t.Fatal("uncertain receipt or delivery was not preserved")
		}
	}
}

func TestFangfangPurchaseResultOmitsSecretsFromJSON(t *testing.T) {
	result := FangfangPurchaseResult{RawResponse: []byte(`{"password":"raw-secret"}`), Accounts: []json.RawMessage{json.RawMessage(`{"password":"account-secret"}`)}}
	serialized, err := json.Marshal(result)
	if err != nil || strings.Contains(string(serialized), "raw-secret") || strings.Contains(string(serialized), "account-secret") || strings.Contains(string(serialized), "RawResponse") || strings.Contains(string(serialized), "Accounts") {
		t.Fatal("purchase response secrets exposed in JSON")
	}
}
func TestFangfangPurchaseRedirectNotFollowed(t *testing.T) {
	calls := 0
	c := fangfangPurchaseMock(t, func(*http.Request) (*http.Response, error) {
		calls++
		r := fangfangTestResponse(307, `{"success":false}`)
		r.Header.Set("Location", "https://example.com/steal")
		return r, nil
	})
	_, err := c.PurchaseOnce(context.Background(), fangfangPurchaseInput())
	fangfangRequirePurchaseKind(t, err, "uncertain")
	if calls != 1 {
		t.Fatal("redirect followed")
	}
}

func TestFangfangPurchasePlusAndBonus(t *testing.T) {
	in := fangfangPurchaseInput()
	in.ProductID = "6a4b4d7d1827db4ca39bb8be"
	in.PreflightMaxUSD = "4.74"
	fixture := passkeyFixture("4.74")
	success := strings.ReplaceAll(fangfangPurchaseFixture, "6aeedc6cadf360530f5faf80", in.ProductID)
	success = strings.Replace(success, `"amount":0.96`, `"amount":4.74`, 1)
	success = strings.Replace(success, `"bonusQuantity":0,"finalQuantity":1`, `"bonusQuantity":1,"finalQuantity":2`, 1)
	success = strings.Replace(success, `"otherInfo":"preserved"`, `"verifyEmail":"JBSWY3DPEHPK3PXP","otherInfo":"synthetic-passkey"`, 1)
	success = strings.Replace(success, `"accounts":[`, `"accounts":[{"user":"bonus@example.com","password":"bonus-private","verifyEmail":"JBSWY3DPEHPK3PXP","otherInfo":"synthetic-bonus"},`, 1)
	calls := 0
	a := fangfangTestClient(t, func(r *http.Request) (*http.Response, error) {
		if r.Method == "GET" {
			return fangfangTestResponse(200, `{"success":true,"walletCurrency":"USD","products":[`+fixture+`]}`), nil
		}
		calls++
		return fangfangTestResponse(200, success), nil
	})
	out, err := (&FangfangPurchaseClient{adapter: a}).PurchaseOnce(context.Background(), in)
	if err != nil || calls != 1 || out.FinalQuantity != 2 || len(out.Accounts) != 2 || out.AmountUSD != "4.74" {
		t.Fatalf("plus/bonus result invalid: %v", err)
	}
}
func TestFangfangPurchasePreflightCurrencyNoPost(t *testing.T) {
	a := fangfangTestClient(t, func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" {
			t.Fatal("must not purchase VND wallet")
		}
		return fangfangTestResponse(200, `{"success":true,"walletCurrency":"VND","products":[`+fangfangMuseFixture+`]}`), nil
	})
	_, err := (&FangfangPurchaseClient{adapter: a}).PurchaseOnce(context.Background(), fangfangPurchaseInput())
	fangfangRequirePurchaseKind(t, err, "rejected")
}

func TestFangfangPreflightFailureProvesNoSubmission(t *testing.T) {
	for _, scenario := range []string{"out_of_stock", "get_timeout", "invalid_catalog", "canceled"} {
		t.Run(scenario, func(t *testing.T) {
			posts := 0
			a := fangfangTestClient(t, func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodGet {
					posts++
					return nil, errors.New("must not POST")
				}
				if scenario == "get_timeout" {
					return nil, errors.New("private network details")
				}
				if scenario == "invalid_catalog" {
					return fangfangTestResponse(200, `{}`), nil
				}
				fixture := fangfangMuseFixture
				if scenario == "out_of_stock" {
					fixture = strings.ReplaceAll(fixture, `"available":3`, `"available":0`)
				}
				return fangfangTestResponse(200, `{"success":true,"walletCurrency":"USD","products":[`+fixture+`]}`), nil
			})
			ctx := context.Background()
			if scenario == "canceled" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			result, err := (&FangfangPurchaseClient{adapter: a}).PurchaseOnce(ctx, fangfangPurchaseInput())
			e := fangfangRequirePurchaseKind(t, err, "rejected")
			if result != nil || posts != 0 || !e.BeforeSubmission() {
				t.Fatal("failed GET must never imply purchase uncertainty or send POST")
			}
		})
	}
	for _, kind := range []string{"uncertain", "unknown", ""} {
		if (&FangfangPurchaseError{Kind: kind}).BeforeSubmission() {
			t.Fatal("unproven attempt downgraded")
		}
	}
}

func TestFangfangPlusVIPPurchaseIdentityAndPrice(t *testing.T) {
	for _, tc := range []struct {
		name, price, returnedID string
		posts                   int
		ok                      bool
	}{
		{"at cap", "4.00", FangfangPlusVIPProductID, 1, true},
		{"above cap", "4.01", FangfangPlusVIPProductID, 0, false},
		{"fraction over cap", "4.00000001", FangfangPlusVIPProductID, 0, false},
		{"previous VIP receipt", "3.66", "fixture-plus-legacy", 1, false},
		{"old receipt", "3.66", "6a4b4d7d1827db4ca39bb8be", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := strings.ReplaceAll(fangfangMuseFixture, "6aeedc6cadf360530f5faf80", FangfangPlusVIPProductID)
			fixture = strings.Replace(fixture, `"amount":0.96`, `"amount":`+tc.price, 1)
			response := strings.ReplaceAll(fangfangPurchaseFixture, "6aeedc6cadf360530f5faf80", tc.returnedID)
			response = strings.Replace(response, "preserved", "JBSWY3DPEHPK3PXP", 1)
			response = strings.Replace(response, `"amount":0.96`, `"amount":`+tc.price, 1)
			posts := 0
			a := fangfangTestClient(t, func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodGet {
					return fangfangTestResponse(200, fangfangCatalog(fixture)), nil
				}
				posts++
				var payload struct {
					ProductID string `json:"product_id"`
					Quantity  int    `json:"quantity"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.ProductID != FangfangPlusVIPProductID || payload.Quantity != 1 {
					t.Fatal("wrong purchase request")
				}
				return fangfangTestResponse(200, response), nil
			})
			in := fangfangPurchaseInput()
			in.ProductID = FangfangPlusVIPProductID
			in.PreflightMaxUSD = "4.00"
			out, err := (&FangfangPurchaseClient{adapter: a}).PurchaseOnce(context.Background(), in)
			if posts != tc.posts || (err == nil) != tc.ok {
				t.Fatalf("posts=%d err=%v", posts, err)
			}
			if tc.ok && (out.ProductID != FangfangPlusVIPProductID || out.AmountUSD != "4") {
				t.Fatal("wrong purchase result")
			}
			if tc.name == "old receipt" && (out == nil || len(out.RawResponse) == 0) {
				t.Fatal("mismatched receipt discarded")
			}
		})
	}
}

func TestFangfangPlusPurchaseAccountContract(t *testing.T) {
	in := fangfangPurchaseInput()
	fixture := strings.ReplaceAll(fangfangMuseFixture, in.ProductID, FangfangPlusVIPProductID)
	body := strings.ReplaceAll(fangfangPurchaseFixture, in.ProductID, FangfangPlusVIPProductID)
	in.ProductID = FangfangPlusVIPProductID
	const valid = `{"user":"buyer@example.com","password":"private-delivery","verifyEmail":"JBSWY3DPEHPK3PXP","otherInfo":"Note: see instructions"}`
	for _, tc := range []struct {
		name, account string
		ok            bool
	}{
		{"note", valid, true},
		{"instructions", strings.Replace(valid, "Note: see instructions", "说明：登录后更改密码", 1), true},
		{"ambiguous", strings.Replace(valid, "Note: see instructions", "invalid", 1), false},
		{"conflict", strings.Replace(valid, "Note: see instructions", "AAAAAAAAAAAAAAAA", 1), false},
		{"truncated factor", strings.Replace(valid, "JBSWY3DPEHPK3PXP", "JBSWY3DPEHPK3PXPA", 1), false},
		{"password newline", strings.Replace(valid, "private-delivery", `private-delivery\nsecond`, 1), false},
		{"expiry newline", strings.Replace(valid, `"otherInfo"`, `"expiryText":"date\u2028other","otherInfo"`, 1), false},
		{"display name", strings.Replace(valid, "buyer@example.com", "Buyer <buyer@example.com>", 1), false},
		{"duplicate bonus", valid + "," + strings.Replace(valid, "buyer@", "BUYER@", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := strings.Replace(body, `{"user":"buyer@example.com","password":"private-delivery","otherInfo":"preserved"}`, tc.account, 1)
			if tc.name == "duplicate bonus" {
				response = strings.Replace(response, `"bonusQuantity":0,"finalQuantity":1`, `"bonusQuantity":1,"finalQuantity":2`, 1)
			}
			posts := 0
			a := fangfangTestClient(t, func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodGet {
					return fangfangTestResponse(200, fangfangCatalog(fixture)), nil
				}
				posts++
				return fangfangTestResponse(200, response), nil
			})
			out, err := (&FangfangPurchaseClient{adapter: a}).PurchaseOnce(context.Background(), in)
			if posts != 1 || out == nil || string(out.RawResponse) != response || (err == nil) != tc.ok {
				t.Fatal("unexpected purchase, receipt or account result")
			}
			if !tc.ok {
				fangfangRequirePurchaseKind(t, err, "uncertain")
				return
			}
			line, key, err := FormatFangfangPlusAccount(out.Accounts[0])
			if err != nil || line != "buyer@example.com----private-delivery----JBSWY3DPEHPK3PXP" || key != "buyer@example.com" {
				t.Fatal("invalid Plus output or note leaked")
			}
		})
	}
}

func passkeyFixture(price string) string {
	return `{"productId":"6a4b4d7d1827db4ca39bb8be","name":"Fixture ChatGPT Plus Apple Pay 带 Passkey 30D - 全面保修","description":"Sample\n📌 格式： 电子邮件 |通过 GPT | 2FA |万能钥匙\n登录说明","productType":"account","price":{"amount":` + price + `,"currency":"USD"},"availability":{"available":5},"purchaseRequirements":{}}`
}

func TestPlusPasskeyFormats(t *testing.T) {
	const want = "one@example.org---- pw ----JBSWY3DPEHPK3PXP----synthetic-key"
	for _, account := range []string{
		`{"user":"one@example.org| pw |JBSWY3DPEHPK3PXP|synthetic-key"}`,
		`{"user":"one@example.org","password":" pw ","verifyEmail":"JBSWY3DPEHPK3PXP","otherInfo":"synthetic-key"}`,
		`{"user":"one@example.org","password":" pw ","verifyEmail":"JBSWY3DPEHPK3PXP|synthetic-key"}`,
		`{"user":"one@example.org","password":" pw ","otherInfo":"JBSWY3DPEHPK3PXP|synthetic-key"}`,
		`{"user":"one@example.org","password":" pw ","otherInfo":"JBSWY3DPEHPK3PXP","passKey":"synthetic-key"}`,
	} {
		if got, key, err := FormatFangfangPasskeyAccount([]byte(account)); err != nil || key != "one@example.org" || got != want {
			t.Fatal("missing or altered field")
		}
	}
	for _, account := range []string{
		`{"user":"one@example.org|pw|JBSWY3DPEHPK3PXP|synthetic-key","password":"different"}`,
		`{"user":"one@example.org|pw|JBSWY3DPEHPK3PXP"}`,
		`{"user":"one@example.org|pw|JBSWY3DPEHPK3PXP|synthetic-key|another"}`,
		`{"user":"one@example.org|pw|bad|synthetic-key"}`,
		`{"user":"one@example.org|pw|JBSWY3DPEHPK3PXP|synthetic\nkey"}`,
		`{"user":"one@example.org","password":"pw","verifyEmail":"JBSWY3DPEHPK3PXP","otherInfo":"Note: test"}`,
		`{"user":"one@example.org","password":"pw","verifyEmail":"JBSWY3DPEHPK3PXP","otherInfo":"JBSWY3DPEHPK3PXP"}`,
		`{"user":"one@example.org","password":"pw","verifyEmail":"JBSWY3DPEHPK3PXP","otherInfo":"one@example.org"}`,
		`{"user":"one@example.org","password":"pw","verifyEmail":"JBSWY3DPEHPK3PXP","otherInfo":"synthetic-key","passkey":"another"}`,
		`{"user":"one@example.org","password":"pw","verifyEmail":"JBSWY3DPEHPK3PXP","expiryText":"30 days"}`,
	} {
		if got, key, err := FormatFangfangPasskeyAccount([]byte(account)); err == nil || got != "" || key != "" {
			t.Fatal("ambiguous account delivered")
		}
	}
}

func TestPlusPasskeySinglePurchase(t *testing.T) {
	for _, tc := range []struct {
		name, price, charge string
		posts               int
		kind                string
	}{
		{"current", "4.52", "4.52", 1, ""}, {"boundary", "5.28999999", "5.28999999", 1, ""}, {"exclusive limit", "5.29", "5.29", 0, "rejected"}, {"above", "5.30", "5.30", 0, "rejected"},
		{"race", "4.52", "5.29", 1, "uncertain"}, {"missing passkey", "4.52", "4.52", 1, "uncertain"}, {"old contract", "4", "4", 0, "rejected"}, {"different warranty", "4.52", "4.52", 0, "rejected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := fangfangPurchaseInput()
			in.ProductID = FangfangPlusPasskeyProductID
			in.PreflightMaxUSD = "5.28999999"
			fixture := passkeyFixture(tc.price)
			if tc.name == "old contract" {
				fixture = strings.Replace(fixture, " |万能钥匙", "", 1)
			}
			if tc.name == "different warranty" {
				fixture = strings.Replace(fixture, "全面保修", "不保修", 1)
			}
			receipt := strings.NewReplacer("6aeedc6cadf360530f5faf80", in.ProductID, "0.96", tc.charge, `"otherInfo":"preserved"`, `"verifyEmail":"JBSWY3DPEHPK3PXP","otherInfo":"synthetic-key"`).Replace(fangfangPurchaseFixture)
			if tc.name == "missing passkey" {
				receipt = strings.Replace(receipt, "synthetic-key", "", 1)
			}
			gets, posts := 0, 0
			a := fangfangTestClient(t, func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodGet {
					gets++
					return fangfangTestResponse(200, fangfangCatalog(fixture)), nil
				}
				if r.Method != http.MethodPost || r.GetBody != nil || r.Header.Get("Idempotency-Key") != in.IdempotencyKey {
					t.Fatal("unsafe request")
				}
				var body struct {
					Product  string `json:"product_id"`
					Quantity int
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil || body.Product != in.ProductID || body.Quantity != 1 {
					t.Fatal("unexpected purchase")
				}
				posts++
				return fangfangTestResponse(200, receipt), nil
			})
			out, err := (&FangfangPurchaseClient{adapter: a}).PurchaseOnce(t.Context(), in)
			if gets != 1 || posts != tc.posts {
				t.Fatal("unexpected call count")
			}
			if tc.kind != "" {
				fangfangRequirePurchaseKind(t, err, tc.kind)
			} else if err != nil || out == nil || out.AmountUSD != tc.charge {
				t.Fatal("valid purchase failed")
			}
			if posts == 1 && (out == nil || string(out.RawResponse) != receipt) {
				t.Fatal("original receipt not retained")
			}
		})
	}
}
