package upstream

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/dujiao-next/internal/constants"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
)

type newzoeTestTransport func(*http.Request) (*http.Response, error)

func (f newzoeTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testNewzoeClient(t *testing.T, transport newzoeTestTransport) *newzoeAdapter {
	t.Helper()
	a, err := newNewzoeAdapter(&siteconnectiondomain.Connection{BaseURL: newzoeOrigin, ApiKey: "test-key", ApiSecret: "test-secret"})
	if err != nil {
		t.Fatal(err)
	}
	a.client.Transport = transport
	return a
}
func newzoeTestResponse(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestNewzoeSignedPurchaseReplay(t *testing.T) {
	var previousNonce string
	calls := 0
	a := testNewzoeClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != `{"product_id":24,"quantity":2,"payment_method":"balance"}` || r.URL.String() != newzoeOrigin+"/api/v1/orders" || r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("unexpected purchase request: %s %s %s", r.Method, r.URL, body)
		}
		nonce := r.Header.Get("X-Api-Nonce")
		stamp := r.Header.Get("X-Api-Timestamp")
		if nonce == previousNonce || stamp == "" || r.Header.Get("Idempotency-Key") != "LOCAL-01" || r.Header.Get("X-Api-Key") != "test-key" {
			t.Fatal("missing or unstable purchase headers")
		}
		previousNonce = nonce
		mac := hmac.New(sha256.New, []byte("test-secret"))
		fmt.Fprint(mac, strings.Join([]string{"POST", "/api/v1/orders", stamp, nonce, string(body)}, "\n"))
		if hex.EncodeToString(mac.Sum(nil)) != r.Header.Get("X-Api-Signature") {
			t.Fatal("signature does not match canonical request")
		}
		if calls == 1 {
			return nil, io.ErrUnexpectedEOF
		}
		return newzoeTestResponse(200, `{"ok":true,"data":{"replayed":true,"order":{"id":"REMOTE-09","amount":"12.06","currency":"CNY","status":"completed","quantity":2}}}`), nil
	})
	req := CreateUpstreamOrderReq{SKUID: 24, Quantity: 2, DownstreamOrderNo: "LOCAL-01"}
	if _, err := a.CreateOrder(context.Background(), req); err == nil {
		t.Fatal("lost response should be retryable")
	}
	got, err := a.CreateOrder(context.Background(), req)
	if err != nil || !got.OK || got.OrderNo != "REMOTE-09" {
		t.Fatalf("replay failed: %+v %v", got, err)
	}
	req.SKUID = 23
	if got, err = a.CreateOrder(context.Background(), req); err != nil || got.OK || calls != 2 {
		t.Fatal("unexpected purchase of excluded product")
	}
}

func TestNewzoeDelivery(t *testing.T) {
	for _, tc := range []struct {
		name, status, id, delivery, wantStatus, wantPayload string
		wantErr                                             bool
	}{
		{"processing", "processing", "REMOTE-09", "", "fulfilling", "", false},
		{"failed", "failure", "REMOTE-09", "", "failed", "", false},
		{"completed without payment", "completed", "REMOTE-09", "", "", "", true},
		{"wrong order", "completed", "REMOTE-10", "", "", "", true},
		{"not ready", "completed", "REMOTE-09", `{"available":false}`, "fulfilling", "", false},
		{"partial", "completed", "REMOTE-09", `{"available":true,"status":"completed","type":"automatic","items":["a"]}`, "", "", true},
		{"empty credential", "completed", "REMOTE-09", `{"available":true,"status":"completed","type":"automatic","items":["a","  "]}`, "", "", true},
		{"done", "completed", "REMOTE-09", `{"available":true,"status":"completed","type":"automatic","items":["user1\npassword1","user2\npassword2"]}`, "delivered", "user1\npassword1\nuser2\npassword2", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testNewzoeClient(t, func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/v1/orders/REMOTE-09":
					return newzoeTestResponse(200, fmt.Sprintf(`{"ok":true,"data":{"order":{"id":%q,"quantity":2,"status":%q,"payment_received":%t}}}`, tc.id, tc.status, tc.name != "completed without payment")), nil
				case "/api/v1/orders/REMOTE-09/delivery":
					if tc.delivery != "" {
						return newzoeTestResponse(200, `{"ok":true,"data":{"delivery":`+tc.delivery+`}}`), nil
					}
				}
				t.Fatalf("unexpected GET %s", r.URL.Path)
				return nil, nil
			})
			got, err := a.GetOrderByNumber(context.Background(), "REMOTE-09")
			if (err != nil) != tc.wantErr {
				t.Fatalf("unexpected error %v", err)
			}
			if err != nil {
				return
			}
			payload := ""
			if got.Fulfillment != nil {
				payload = got.Fulfillment.Payload
			}
			if got.Status != tc.wantStatus || payload != tc.wantPayload {
				t.Fatalf("wrong delivery status/payload: %+v %q", got, payload)
			}
		})
	}
}

func TestNewzoePinnedOrigin(t *testing.T) {
	_, err := NewAdapter(&siteconnectiondomain.Connection{Protocol: constants.ConnectionProtocolNewzoe, BaseURL: "https://example.invalid", ApiKey: "key", ApiSecret: "secret"}, "")
	if err == nil {
		t.Fatal("unexpected origin accepted")
	}
	calls := 0
	a := testNewzoeClient(t, func(*http.Request) (*http.Response, error) {
		calls++
		resp := newzoeTestResponse(307, "")
		resp.Header.Set("Location", "https://redirect.invalid/")
		return resp, nil
	})
	if _, err := a.Ping(context.Background()); err == nil || calls != 1 {
		t.Fatal("redirect should be rejected before sending another request")
	}
}

func TestNewzoeSyncHidesMissingProducts(t *testing.T) {
	a := testNewzoeClient(t, func(*http.Request) (*http.Response, error) {
		return newzoeTestResponse(200, `{"ok":true,"data":{"products":[{"id":21,"name":"Muse","price":"5.00","type":"automatic","stock":9,"max_quantity":2},{"id":22,"type":"manual"},{"id":23,"type":"automatic"}]}}`), nil
	})
	list, err := a.ListProducts(context.Background(), ListProductsOpts{IncludeInactive: true})
	if err != nil {
		t.Fatal(err)
	}
	if !list.IncludesInactive || list.Total != len(newzoeProductTerms) {
		t.Fatalf("incomplete sync: %+v", list)
	}
	for _, p := range list.Items {
		switch p.ID {
		case 21:
			if !p.IsActive || p.SKUs[0].StockQuantity != 9 || p.MaxPurchaseQuantity != 2 || !strings.Contains(p.Content["zh-CN"].(string), "1 小时") {
				t.Fatal("wrong active product")
			}
		case 3, 16, 22, 24, 34, 35, 36, 37, 38, 39, 40:
			if p.IsActive {
				t.Fatal("stale product still active")
			}
		default:
			t.Fatal("unexpected product")
		}
	}
}

func TestNewzoeCodexCatalogAndSavedCouponPurchase(t *testing.T) {
	calls := 0
	a := testNewzoeClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method == "GET" && r.URL.Path == "/api/v1/products" {
			return newzoeTestResponse(200, `{"ok":true,"data":{"products":[{"id":3,"name":"Codex SMS","price":"5.00","type":"automatic","stock":45,"max_quantity":1}]}}`), nil
		}
		if r.Method != "POST" || r.URL.Path != "/api/v1/orders" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		// Omitting coupon_code is required for NewZoe to apply this account's saved best coupon.
		if string(body) != `{"product_id":3,"quantity":1,"payment_method":"balance"}` {
			t.Fatalf("unexpected purchase body %s", body)
		}
		return newzoeTestResponse(201, `{"ok":true,"data":{"order":{"id":"SMS-ORDER","amount":"1.00","currency":"CNY","quantity":1,"status":"completed"}}}`), nil
	})
	product, err := a.GetProduct(context.Background(), 3)
	if err != nil {
		t.Fatal(err)
	}
	terms := product.Content["zh-CN"].(string)
	if product.ID != 3 || product.SKUs[0].ID != 3 || product.SKUs[0].StockQuantity != 45 || product.MaxPurchaseQuantity != 1 || !strings.Contains(terms, "接码链接") || !strings.Contains(terms, "Codex") || !strings.Contains(terms, "1.5 分钟") {
		t.Fatalf("wrong Codex product: %+v", product)
	}
	result, err := a.CreateOrder(context.Background(), CreateUpstreamOrderReq{SKUID: 3, Quantity: 1, DownstreamOrderNo: "LOCAL-SMS"})
	if err != nil || !result.OK || result.Amount != "1.00" || calls != 2 {
		t.Fatalf("purchase lost discounted amount: %+v %v", result, err)
	}
}

func TestNewzoeFigmaCatalogAndPurchase(t *testing.T) {
	calls := 0
	a := testNewzoeClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method == "GET" && r.URL.Path == "/api/v1/products" {
			return newzoeTestResponse(200, `{"ok":true,"data":{"products":[{"id":34,"name":"Figma Pro Education","price":"40.17","type":"automatic","stock":2,"max_quantity":1},{"id":999,"name":"Unsupported","price":"1.00","type":"automatic","stock":2}]}}`), nil
		}
		if r.Method != "POST" || r.URL.Path != "/api/v1/orders" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != `{"product_id":34,"quantity":1,"payment_method":"balance"}` || r.Header.Get("Idempotency-Key") != "LOCAL-FIGMA" {
			t.Fatalf("unexpected purchase body or idempotency key: %s", body)
		}
		return newzoeTestResponse(201, `{"ok":true,"data":{"order":{"id":"FIGMA-ORDER","amount":"38.00","currency":"CNY","quantity":1,"status":"completed"}}}`), nil
	})
	product, err := a.GetProduct(context.Background(), 34)
	if err != nil {
		t.Fatal(err)
	}
	if product.ID != 34 || product.PriceAmount != "40.17" || product.SKUs[0].SKUCode != "NEWZOE-34" || product.SKUs[0].StockQuantity != 2 || product.MaxPurchaseQuantity != 1 {
		t.Fatalf("wrong Figma product %+v", product)
	}
	terms := product.Content["zh-CN"].(string)
	for _, required := range []string{"邮箱 Token", "不代表两年质保", "请勿更改绑定邮箱", "教育资格"} {
		if !strings.Contains(terms, required) {
			t.Fatalf("missing term %s", required)
		}
	}
	result, err := a.CreateOrder(context.Background(), CreateUpstreamOrderReq{SKUID: 34, Quantity: 1, DownstreamOrderNo: "LOCAL-FIGMA"})
	if err != nil || !result.OK || result.Amount != "38.00" || calls != 2 {
		t.Fatalf("unexpected Figma purchase %+v %v", result, err)
	}
	result, err = a.CreateOrder(context.Background(), CreateUpstreamOrderReq{SKUID: 999, Quantity: 1, DownstreamOrderNo: "LOCAL-UNSUPPORTED"})
	if err != nil || result.OK || calls != 2 {
		t.Fatal("unsupported product was purchased")
	}
}

func TestNewzoeFigmaRejectsManualAndRequiredInputs(t *testing.T) {
	for _, product := range []string{
		`{"id":34,"name":"Figma","price":"40.17","type":"manual","stock":2}`,
		`{"id":34,"name":"Figma","price":"40.17","type":"automatic","stock":2,"input_fields":[{"name":"email"}]}`,
	} {
		a := testNewzoeClient(t, func(*http.Request) (*http.Response, error) {
			return newzoeTestResponse(200, `{"ok":true,"data":{"products":[`+product+`]}}`), nil
		})
		if _, err := a.GetProduct(context.Background(), 34); err != ErrUpstreamProductUnavailable {
			t.Fatalf("unsafe Figma product should be unavailable: %v", err)
		}
	}
}

func TestMuseDeliveryFormat(t *testing.T) {
	row := func(addr string) string { return addr + " | https://generator.email/" + addr }
	items := []string{
		"You can use https://generator.email/inbox6/ with the email address to quickly view the verification code.",
		"For example: https://generator.email/inbox6/demo@example.com  ",
		"Replace demo@example.com with the email address you obtained.",
		row("one@example.com"), row("two@example.com"),
	}
	for _, tc := range []struct {
		name         string
		product, qty int
		replace      int
		value        string
	}{
		{"valid", 21, 2, -1, ""},
		{"valid31B", 22, 2, -1, ""},
		{"not fulfilled", 21, 2, -1, ""},
		{"different product", 34, 2, -1, ""},
		{"missing", 21, 3, -1, ""},
		{"extra", 21, 1, -1, ""},
		{"instructions counted", 21, 5, -1, ""},
		{"changed content", 21, 2, -1, ""},
		{"unknown instructions", 21, 2, 0, "unknown"},
		{"different example", 21, 2, 1, "For example: https://generator.email/inbox6/other@example.com"},
		{"wrong link", 21, 2, 4, "two@example.com | https://generator.email/one@example.com"},
		{"wrong host", 21, 2, 4, "two@example.com | https://example.org/two@example.com"},
		{"hidden newline", 21, 2, 4, row("two@example.com") + "\nextra"},
		{"example reused", 21, 2, 4, row("demo@example.com")},
		{"duplicate", 21, 2, 4, row("ONE@example.com")},
		{"invalid email", 21, 2, 4, row("not-an-address")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := append([]string(nil), items...)
			if tc.replace >= 0 {
				rows[tc.replace] = tc.value
			}
			content := strings.Join(rows, "\r\n\r\n")
			if tc.name == "changed content" {
				content += "\nextra"
			}
			a := testNewzoeClient(t, func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" {
					t.Fatal("unexpected write")
				}
				if !strings.HasSuffix(r.URL.Path, "/delivery") {
					return newzoeTestResponse(200, fmt.Sprintf(`{"ok":true,"data":{"order":{"id":"NZ-A0001","product":{"id":%d},"status":"completed","payment_received":true,"fulfilled":%t,"quantity":%d}}}`, tc.product, tc.name != "not fulfilled", tc.qty)), nil
				}
				raw, _ := json.Marshal(rows)
				return newzoeTestResponse(200, fmt.Sprintf(`{"ok":true,"data":{"delivery":{"available":true,"status":"completed","type":"automatic","items":%s,"content":%q}}}`, raw, content)), nil
			})
			detail, err := a.GetOrderByNumber(context.Background(), "NZ-A0001")
			if tc.name != "valid" && tc.name != "valid31B" {
				if err == nil || detail != nil || strings.Contains(err.Error(), "@") {
					t.Fatal("malformed delivery accepted or leaked")
				}
				return
			}
			if err != nil || detail.DeliverySKUID != uint(tc.product) || detail.DeliveryQuantity != 2 || detail.Fulfillment == nil || detail.Fulfillment.Payload != strings.Join(items[3:], "\n") {
				t.Fatal("expected only purchased rows")
			}
		})
	}
}

func TestNewzoeDeliveryUnits(t *testing.T) {
	for sku := range newzoeProductTerms {
		if validNewzoeItems(sku, []string{"Please read the delivery instructions first."}) || validNewzoeItems(sku, []string{" "}) {
			t.Fatalf("instruction accepted for %d", sku)
		}
	}
	for _, tc := range []struct {
		sku  uint
		rows []string
	}{
		{22, []string{"a@example.com | https://generator.email/a@example.com", "A@example.com | https://generator.email/A@example.com"}},
		{22, []string{"a@example.com | https://generator.email/b@example.com"}},
		{39, []string{"a@example.com | https://example.com/mail", "b@example.com | https://example.com/mail"}},
		{34, []string{"a@example.com----pw----mail", "A@example.com----other----token"}},
		{40, []string{"a@example.com|pw|api|key\ninstructions"}},
		{3, []string{"https://example.com/one", "https://EXAMPLE.COM/one"}},
		{35, []string{"https://example.com/one read this"}},
		{24, []string{"ABC-123", "abc-123"}},
	} {
		if validNewzoeItems(tc.sku, tc.rows) {
			t.Fatalf("accepted invalid %d delivery", tc.sku)
		}
	}
}

func TestNewzoeMuseLabeledDelivery(t *testing.T) {
	const title = "Muse AI — Muse - 1 Billion Tokens (NW)"
	const inbox = "https://tempmail.plus/en/?"
	row := func(email string) string {
		return title + " | account: " + email + " | password: Synthetic@pw | " + inbox + email
	}
	one, two := row("one@example.org"), row("two@example.org")
	reused := strings.Replace(two, inbox+"two@example.org", inbox+"one@example.org", 1)
	legacy := "two@example.org | https://generator.email/two@example.org"
	for _, tc := range []struct {
		name    string
		sku     int
		items   []string
		content string
		want    string
	}{
		{"single", 21, []string{one}, one, one},
		{"multiple", 21, []string{one, two}, "  " + one + "\r\n\r\n" + two + "  \n", one + "\n" + two},
		{"different sku", 22, []string{one}, one, ""},
		{"empty content", 21, []string{one}, "", ""},
		{"different content", 21, []string{one}, two, ""},
		{"content order", 21, []string{one, two}, two + "\n" + one, ""},
		{"extra content", 21, []string{one}, one + "\n" + two, ""},
		{"legacy first", 21, []string{legacy, one}, legacy + "\n" + one, ""},
		{"legacy last", 21, []string{one, legacy}, one + "\n" + legacy, ""},
		{"duplicate", 21, []string{one, one}, one + "\n" + one, ""},
		{"reused link", 21, []string{one, reused}, one + "\n" + reused, ""},
		{"same mailbox", 21, []string{one, row("ONE@example.org")}, one + "\n" + row("ONE@example.org"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkMuseLookup(t, tc.sku, tc.items, tc.content, tc.want)
		})
	}
	for _, tc := range []struct{ name, from, to string }{
		{"unknown title", title, "Muse AI"},
		{"email as title", title, "other@example.org"},
		{"invalid email", "one@example.org", "not-a-mailbox"},
		{"missing account", "account: one@example.org", "account: "},
		{"missing password", "Synthetic@pw", ""},
		{"wrong label", "password:", "token:"},
		{"extra field", "Synthetic@pw", "Synthetic@pw | extra"},
		{"line break", "Synthetic@pw", "Synthetic\npw"},
		{"line separator", "Synthetic@pw", "Synthetic\u2028pw"},
		{"wrong mailbox", inbox + "one@example.org", inbox + "two@example.org"},
		{"wrong host", inbox, "https://tempmail.plus.example.org/en/?"},
		{"insecure link", inbox, "http://tempmail.plus/en/?"},
		{"extra parameter", inbox, inbox + "other=value&"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := strings.ReplaceAll(one, tc.from, tc.to)
			checkMuseLookup(t, 21, []string{item}, item, "")
		})
	}
}

func checkMuseLookup(t *testing.T, sku int, items []string, content, want string) {
	t.Helper()
	const path = "/api/v1/orders/NZ-MUSE"
	calls := 0
	a := testNewzoeClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodGet {
			t.Fatal("delivery lookup attempted a write")
		}
		if calls == 1 && r.URL.Path == path {
			return newzoeTestResponse(200, fmt.Sprintf(`{"ok":true,"data":{"order":{"id":"NZ-MUSE","product":{"id":%d},"status":"completed","payment_received":true,"fulfilled":true,"quantity":%d}}}`, sku, len(items))), nil
		}
		if calls != 2 || r.URL.Path != path+"/delivery" {
			t.Fatal("unexpected delivery lookup")
		}
		rows, _ := json.Marshal(items)
		full, _ := json.Marshal(content)
		return newzoeTestResponse(200, fmt.Sprintf(`{"ok":true,"data":{"delivery":{"available":true,"status":"completed","type":"automatic","items":%s,"content":%s}}}`, rows, full)), nil
	})
	got, err := LookupDelivery(t.Context(), a, 0, "NZ-MUSE")
	if calls != 2 {
		t.Fatal("expected one order lookup and one delivery lookup")
	}
	if want == "" {
		if err != ErrInvalidDelivery || got != nil {
			t.Fatal("expected invalid receipt to be held without exposing any material")
		}
		return
	}
	if err != nil || got == nil || got.Status != "delivered" || got.DeliverySKUID != uint(sku) || got.DeliveryQuantity != len(items) || got.Fulfillment == nil || got.Fulfillment.Payload != want {
		t.Fatal("expected the complete original purchase rows")
	}
}

func TestNewzoeBatchContracts(t *testing.T) {
	for sku, size := range map[int]string{21: "1", 22: "31", 39: "2"} {
		for _, inbox := range []string{"https://tempmail.plus/en/?", "https://generator.email/"} {
			item := "Muse AI — Muse - " + size + " Billion Tokens (NW) | account: a@example.org | password: synthetic | " + inbox + "a@example.org"
			checkMuseLookup(t, sku, []string{item}, item, item)
			checkMuseLookup(t, 40, []string{item}, item, "")
			bad := strings.Replace(item, "a@example.org", "b@example.org", 1)
			checkMuseLookup(t, sku, []string{bad}, bad, "")
			malformed := "a@example.org | account: bad | password: bad | " + inbox + "a@example.org"
			checkMuseLookup(t, sku, []string{malformed}, malformed, "")
		}
	}
}
func TestNewzoeConflictingMaterial(t *testing.T) {
	for sku, item := range map[int]string{3: "https://example.org/?claim=ok", 35: "https://example.org/link", 34: "a@example.org----pass----key", 40: "a@example.org|pw|mail|key", 24: "ABC-123", 22: "a@example.org | https://generator.email/a@example.org"} {
		checkMuseLookup(t, sku, []string{item}, item, item)
		checkMuseLookup(t, sku, []string{item}, item+"\nother", "")
	}
}
func TestNewzoeMailboxLinks(t *testing.T) {
	for _, link := range []string{"https://tempmail.plus/en/?other@example.org", "https://generator.email/inbox6/other@example.org", "https://tempmail.plus.example.org/en/?a@example.org"} {
		item := "a@example.org | " + link
		checkMuseLookup(t, 22, []string{item}, item, "")
	}
	item := "a@example.org | https://generator.email/inbox6/a@example.org"
	checkMuseLookup(t, 22, []string{item}, item, item)
}
