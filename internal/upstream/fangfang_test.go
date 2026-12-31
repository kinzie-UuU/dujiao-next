package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"strings"
	"testing"

	"uuuaigc.com/api/internal/constants"
	siteconnectiondomain "uuuaigc.com/api/internal/modules/siteconnection/domain"
)

type fangfangTestTransport func(*http.Request) (*http.Response, error)

// Optional real-service verification; never calls a purchase endpoint or logs credentials.
func TestFangfangLiveReadOnly(t *testing.T) {
	path := os.Getenv("FANGFANG_READONLY_KEY_FILE")
	if path == "" {
		t.Skip("read-only credential not provided")
	}
	key, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("cannot read private credential file")
	}
	a, err := newFangfangAdapter(&siteconnectiondomain.Connection{BaseURL: fangfangOrigin, ApiSecret: strings.TrimSpace(string(key))})
	if err != nil {
		t.Fatal(err)
	}
	balance, err := a.Ping(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if balance.Currency != "USD" {
		t.Fatal("unexpected wallet currency")
	}
	products, err := a.ListProducts(context.Background(), ListProductsOpts{})
	if err != nil {
		t.Fatal(err)
	}
	wanted := map[uint]string{3: FangfangGmailProductID, 2: FangfangPlusPasskeyProductID}
	for _, p := range products.Items {
		if native, ok := wanted[p.ID]; ok {
			if len(p.SKUs) != 1 || p.SKUs[0].SKUCode != native || p.Currency != "USD" {
				t.Fatalf("unexpected supplier identity %d", p.ID)
			}
			delete(wanted, p.ID)
		}

	}
	if len(wanted) > 0 {
		t.Fatalf("missing %d supplier products", len(wanted))
	}
}

func TestFangfangProtocolRegistration(t *testing.T) {
	a, err := NewAdapter(&siteconnectiondomain.Connection{Protocol: constants.ConnectionProtocolFangfang, BaseURL: fangfangOrigin, ApiSecret: "test-secret"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.(*fangfangAdapter); !ok {
		t.Fatal("incorrect adapter")
	}
}

func (f fangfangTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func fangfangTestResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
func fangfangTestClient(t *testing.T, transport fangfangTestTransport) *fangfangAdapter {
	t.Helper()
	a, err := newFangfangAdapter(&siteconnectiondomain.Connection{BaseURL: fangfangOrigin, ApiSecret: "secret-do-not-log"})
	if err != nil {
		t.Fatal(err)
	}
	a.client.Transport = transport
	// Only clients using the local mock transport can access the fixture IDs.
	a.products = maps.Clone(fangfangReviewedProducts)
	a.products[FangfangGmailVIPProductID] = 4
	a.products["fixture-plus-legacy"] = 5
	a.products[FangfangPlusVIPProductID] = 6
	return a
}

const fangfangMuseFixture = `{"productId":"6aeedc6cadf360530f5faf80","name":"Muse 31B ACTIVE","description":"<script>bad</script>","productType":"account","price":{"amount":0.96,"currency":"USD"},"availability":{"available":3}}`

func fangfangCatalog(products string) string {
	return `{"success":true,"walletCurrency":"USD","products":[` + products + `]}`
}

func TestFangfangReadOnlyCatalog(t *testing.T) {
	calls := 0
	a := fangfangTestClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "canboso.com" || r.URL.RawQuery != "" || r.Header.Get("x-buyer-key") != "secret-do-not-log" || r.Header.Get("User-Agent") == "" {
			t.Fatal("unsafe request")
		}
		switch r.URL.Path {
		case "/api/v2/telegram-buyer/balance":
			return fangfangTestResponse(200, `{"success":true,"walletCurrency":"USD","balance":0.123456}`), nil
		case "/api/v2/telegram-buyer/products":
			return fangfangTestResponse(200, fangfangCatalog(fangfangMuseFixture+`,{"productId":"not-reviewed","name":"Do not import"}`)), nil
		default:
			t.Fatal("unexpected endpoint")
			return nil, nil
		}
	})
	balance, err := a.Ping(context.Background())
	if err != nil || balance.Currency != "USD" || balance.Balance != "0.123456" {
		t.Fatalf("balance: %+v %v", balance, err)
	}
	list, err := a.ListProducts(context.Background(), ListProductsOpts{IncludeInactive: true})
	if err != nil || list.Total != 1 || list.IncludesInactive || len(list.Items) != 1 {
		t.Fatalf("catalog: %+v %v", list, err)
	}
	p := list.Items[0]
	if p.ID != 1 || p.SKUs[0].SKUCode != "6aeedc6cadf360530f5faf80" || p.PriceAmount != "0.96" || p.Currency != "USD" || p.SKUs[0].StockQuantity != 3 || strings.Contains(p.Content["zh-CN"].(string), "<script>") {
		t.Fatalf("product: %+v", p)
	}
	for _, opts := range []ListProductsOpts{{Page: 2, PageSize: 1}, {Page: int(^uint(0) >> 1), PageSize: 2}} {
		list, err = a.ListProducts(context.Background(), opts)
		if err != nil || list.Total != 1 || len(list.Items) != 0 {
			t.Fatal("invalid pagination")
		}
	}
	if _, err = a.GetProduct(context.Background(), 99); !errors.Is(err, ErrUpstreamProductUnavailable) {
		t.Fatal("missing product accepted")
	}
	before := calls
	resp, err := a.CreateOrder(context.Background(), CreateUpstreamOrderReq{SKUID: 1, Quantity: 1})
	if err != nil || resp.OK || resp.ErrorCode != "invalid_request" {
		t.Fatal("purchase did not fail closed")
	}
	if _, err = a.GetOrder(context.Background(), 1); err == nil {
		t.Fatal("order lookup enabled")
	}
	if err = a.CancelOrder(context.Background(), 1); err == nil {
		t.Fatal("cancellation enabled")
	}
	if _, err = a.DownloadImage(context.Background(), "https://example.com/x"); err == nil {
		t.Fatal("download enabled")
	}
	if err = a.read(context.Background(), "/purchase", &struct{}{}); err == nil {
		t.Fatal("arbitrary endpoint enabled")
	}
	if calls != before {
		t.Fatal("disabled operation made a request")
	}
}

func TestFangfangGetProductIsolatesUnrelatedRows(t *testing.T) {
	const museID = "6aeedc6cadf360530f5faf80"
	products := []string{FangfangGmailProductID, FangfangGmailVIPProductID, FangfangPlusVIPProductID}
	var rows []string
	for _, nativeID := range products {
		row := strings.Replace(fangfangMuseFixture, museID, nativeID, 1)
		if nativeID == FangfangGmailVIPProductID {
			row = strings.Replace(row, "<script>bad</script>", "格式：Gmail |密码 |双重验证", 1)
		}
		rows = append(rows, row)
	}
	for _, unrelated := range []string{
		strings.Replace(fangfangMuseFixture, `"available":3`, `"available":null`, 1),
		strings.Replace(fangfangMuseFixture, `"available":3`, `"available":"3"`, 1),
		strings.Replace(strings.Replace(fangfangMuseFixture, museID, "unreviewed", 1), `"available":3`, `"available":"3"`, 1),
	} {
		body := fangfangCatalog(unrelated + "," + strings.Join(rows, ","))
		a := fangfangTestClient(t, func(*http.Request) (*http.Response, error) { return fangfangTestResponse(200, body), nil })
		for i, nativeID := range products {
			id := []uint{3, 4, 6}[i]
			p, err := a.GetProduct(context.Background(), id)
			if err != nil || p == nil || p.ID != id || len(p.SKUs) != 1 || p.SKUs[0].SKUCode != nativeID || p.SKUs[0].StockQuantity != 3 {
				t.Errorf("unrelated product blocked or changed product %d: %+v %v", id, p, err)
			}
		}
		if _, err := a.GetProduct(context.Background(), 1); err == nil {
			t.Fatal("missing or malformed target accepted")
		}
	}
}

func TestFangfangValidation(t *testing.T) {
	for _, body := range []string{
		`{"success":false,"walletCurrency":"USD","products":[]}`,
		`{"success":true,"walletCurrency":"VND","products":[]}`,
		`{"success":true,"walletCurrency":"USD","products":null}`,
		`{"success":true,"walletCurrency":"USD"}`,
		fangfangCatalog(fangfangMuseFixture + "," + fangfangMuseFixture),
		fangfangCatalog(strings.Replace(fangfangMuseFixture, `"USD"`, `"VND"`, 1)),
		fangfangCatalog(strings.Replace(fangfangMuseFixture, `"available":3`, `"available":null`, 1)),
		fangfangCatalog(strings.Replace(fangfangMuseFixture, `"available":3`, `"available":"3"`, 1)),
		fangfangCatalog(strings.Replace(fangfangMuseFixture, `"available":3`, `"available":-1`, 1)),
		fangfangCatalog(strings.Replace(fangfangMuseFixture, `"account"`, `"upgrade_account"`, 1)),
		fangfangCatalog(strings.Replace(fangfangMuseFixture, `"amount":0.96`, `"amount":-0.96`, 1)),
		fangfangCatalog(strings.Replace(fangfangMuseFixture, `"amount":0.96`, `"amount":0`, 1)),
		fangfangCatalog(strings.Replace(fangfangMuseFixture, `"amount":0.96`, `"amount":1e100`, 1)),
		fangfangCatalog(strings.Replace(fangfangMuseFixture, `"name":"Muse 31B ACTIVE"`, `"name":" "`, 1)),
		fangfangCatalog(strings.Replace(fangfangMuseFixture, `"productType":"account"`, `"productType":"account","purchaseRequirements":{"customerEmail":true}`, 1)),
	} {
		a := fangfangTestClient(t, func(*http.Request) (*http.Response, error) { return fangfangTestResponse(200, body), nil })
		if _, err := a.ListProducts(context.Background(), ListProductsOpts{}); err == nil {
			t.Fatalf("invalid catalog accepted: %s", body)
		}
		if _, err := a.GetProduct(context.Background(), 1); err == nil {
			t.Fatalf("invalid target accepted: %s", body)
		}
	}
	a := fangfangTestClient(t, func(*http.Request) (*http.Response, error) {
		return fangfangTestResponse(200, fangfangCatalog(strings.Replace(fangfangMuseFixture, `"available":3`, `"available":0`, 1))), nil
	})
	list, err := a.ListProducts(context.Background(), ListProductsOpts{})
	if err != nil || list.Items[0].SKUs[0].StockStatus != constants.ProductStockStatusOutOfStock || list.Items[0].SKUs[0].StockQuantity != 0 {
		t.Fatal("zero stock lost")
	}
	for _, balance := range []string{`null`, `-1`, `1e100`, `"invalid"`} {
		a := fangfangTestClient(t, func(*http.Request) (*http.Response, error) {
			return fangfangTestResponse(200, `{"success":true,"walletCurrency":"USD","balance":`+balance+`}`), nil
		})
		if _, err := a.Ping(context.Background()); err == nil {
			t.Fatal("invalid balance accepted")
		}
	}
}
func TestFangfangSecurity(t *testing.T) {
	for _, conn := range []*siteconnectiondomain.Connection{nil, {BaseURL: "http://canboso.com", ApiSecret: "key"}, {BaseURL: "https://canboso.com.evil", ApiSecret: "key"}, {BaseURL: fangfangOrigin}, {BaseURL: fangfangOrigin, ApiSecret: "bad\nkey"}} {
		if _, err := newFangfangAdapter(conn); err == nil {
			t.Fatal("unsafe configuration accepted")
		}
	}
	calls := 0
	a := fangfangTestClient(t, func(*http.Request) (*http.Response, error) {
		calls++
		r := fangfangTestResponse(302, "secret-do-not-log")
		r.Header.Set("Location", "https://example.com/secret-do-not-log")
		return r, nil
	})
	if _, err := a.Ping(context.Background()); err == nil || strings.Contains(err.Error(), "secret-do-not-log") || calls != 1 {
		t.Fatal("redirect followed or secret leaked")
	}
	a.client.Transport = fangfangTestTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("secret-do-not-log") })
	if _, err := a.Ping(context.Background()); err == nil || strings.Contains(err.Error(), "secret-do-not-log") {
		t.Fatal("transport secret leaked")
	}
	for _, body := range []string{`secret-do-not-log`, strings.Repeat("x", fangfangResponseLimit+1)} {
		a.client.Transport = fangfangTestTransport(func(*http.Request) (*http.Response, error) { return fangfangTestResponse(200, body), nil })
		if _, err := a.Ping(context.Background()); err == nil || strings.Contains(err.Error(), "secret-do-not-log") {
			t.Fatal("invalid body accepted/leaked")
		}
	}
}

func TestFangfangReviewedPlus(t *testing.T) {
	body := fangfangCatalog(`{"productId":"6a4b4d7d1827db4ca39bb8be","name":"ChatGPT Plus Apple Pay 带 Passkey 30D - 全面保修","description":"📌 格式： 电子邮件 |通过 GPT | 2FA |万能钥匙","productType":"account","price":{"amount":4.74,"currency":"USD"},"availability":{"available":7},"promotions":[{"unitPrice":12345}]}`)
	a := fangfangTestClient(t, func(*http.Request) (*http.Response, error) { return fangfangTestResponse(200, body), nil })
	p, err := a.GetProduct(context.Background(), 2)
	if err != nil || p.ID != 2 || p.SKUs[0].SKUCode != "6a4b4d7d1827db4ca39bb8be" || p.PriceAmount != "4.74" || p.SKUs[0].StockQuantity != 7 || len(p.WholesalePrices) != 0 {
		t.Fatalf("Plus mapping or currency incorrect: %+v %v", p, err)
	}
}

func TestFangfangGmailHasNewStableID(t *testing.T) {
	body := fangfangCatalog(`{"productId":"6ae37dc5ed8e0e40e4de28b7","name":"Gmail 古老随机 2010~2022-双重验证","description":"Gmail|密码|恢复邮箱|或者有2FA","productType":"account","price":{"amount":1.49,"currency":"USD"},"availability":{"available":470}}`)
	a := fangfangTestClient(t, func(*http.Request) (*http.Response, error) { return fangfangTestResponse(200, body), nil })
	p, err := a.GetProduct(context.Background(), 3)
	if err != nil || p.ID != 3 || p.SKUs[0].SKUCode != "6ae37dc5ed8e0e40e4de28b7" || p.PriceAmount != "1.49" {
		t.Fatalf("wrong Gmail catalog mapping %+v %v", p, err)
	}
	if fangfangReviewedProducts["6a4b4d7d1827db4ca39bb8be"] != 2 {
		t.Fatal("historical Plus ID reassigned")
	}
}

func TestFangfangPlusVIPKeepsHistoricalAdapterIdentity(t *testing.T) {
	body := fangfangCatalog(`{"productId":"fixture-plus-legacy","name":"VIP ChatGPT Plus Apple Pay 30天全保","productType":"account","price":{"amount":3.59,"currency":"USD"},"availability":{"available":4}}`)
	a := fangfangTestClient(t, func(*http.Request) (*http.Response, error) { return fangfangTestResponse(200, body), nil })
	p, err := a.GetProduct(context.Background(), 5)
	if err != nil || p.ID != 5 || p.SKUs[0].SKUCode != "fixture-plus-legacy" || p.PriceAmount != "3.59" {
		t.Fatalf("wrong VIP mapping: %+v %v", p, err)
	}
	if fangfangReviewedProducts["6a4b4d7d1827db4ca39bb8be"] != 2 {
		t.Fatal("historical ID reassigned")
	}
	if _, err := a.GetProduct(context.Background(), 6); err == nil {
		t.Fatal("historical product resolved as current VIP")
	}
	body = strings.NewReplacer("fixture-plus-legacy", "fixture-plus-vip", "3.59", "3.66").Replace(body)
	p, err = a.GetProduct(context.Background(), 6)
	if err != nil || p.ID != 6 || p.SKUs[0].SKUCode != FangfangPlusVIPProductID || p.PriceAmount != "3.66" {
		t.Fatal("replacement product did not resolve")
	}
	for _, old := range []uint{2, 5} {
		if _, err := a.GetProduct(context.Background(), old); err == nil {
			t.Fatal("old stable ID resolved to replacement product")
		}
	}
}

func TestFangfangBalanceCurrencyContract(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		ok         bool
	}{
		{"current shape", `{"success":true,"lang":"zh-CN","currency":"USD","balance":12.34,"updatedAt":"2025-08-06T02:00:00Z"}`, true},
		{"historical shape", `{"success":true,"walletCurrency":"USD","balance":12.34}`, true},
		{"matching fields", `{"success":true,"currency":"USD","walletCurrency":"USD","balance":12.34}`, true},
		{"current non USD", `{"success":true,"currency":"VND","balance":12.34}`, false},
		{"historical non USD", `{"success":true,"walletCurrency":"VND","balance":12.34}`, false},
		{"conflicting current", `{"success":true,"currency":"VND","walletCurrency":"USD","balance":12.34}`, false},
		{"conflicting legacy", `{"success":true,"currency":"USD","walletCurrency":"VND","balance":12.34}`, false},
		{"missing currency", `{"success":true,"balance":12.34}`, false},
		{"empty current", `{"success":true,"currency":"","walletCurrency":"USD","balance":12.34}`, false},
		{"null current", `{"success":true,"currency":null,"walletCurrency":"USD","balance":12.34}`, false},
		{"null legacy", `{"success":true,"currency":"USD","walletCurrency":null,"balance":12.34}`, false},
		{"malformed current", `{"success":true,"currency":123,"walletCurrency":"USD","balance":12.34}`, false},
		{"failed balance", `{"success":false,"currency":"USD","balance":12.34}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fangfangTestClient(t, func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/telegram-buyer/balance" {
					t.Fatal("unexpected endpoint")
				}
				return fangfangTestResponse(200, tc.body), nil
			})
			result, err := a.Ping(context.Background())
			if (err == nil) != tc.ok {
				t.Fatalf("err=%v expected valid=%v", err, tc.ok)
			}
			if tc.ok && (result.Currency != "USD" || result.Balance != "12.34") {
				t.Fatal("balance changed")
			}
		})
	}
}

func TestFangfangProductsDoesNotAcceptBalanceCurrencyAlias(t *testing.T) {
	for _, body := range []string{
		`{"success":true,"currency":"USD","products":[` + fangfangMuseFixture + `]}`,
		`{"success":true,"currency":"USD","walletCurrency":"VND","products":[` + fangfangMuseFixture + `]}`,
		`{"success":true,"currency":"USD","walletCurrency":null,"products":[` + fangfangMuseFixture + `]}`,
	} {
		a := fangfangTestClient(t, func(*http.Request) (*http.Response, error) { return fangfangTestResponse(200, body), nil })
		if _, err := a.GetProduct(context.Background(), 1); err == nil {
			t.Fatal("products accepted currency fallback")
		}
	}
}

func TestFangfangDefaultClientRejectsFixtureIDs(t *testing.T) {
	c, err := NewFangfangPurchaseClient(&siteconnectiondomain.Connection{BaseURL: fangfangOrigin, ApiSecret: "test-only"})
	if err != nil {
		t.Fatal(err)
	}
	c.adapter.client.Transport = fangfangTestTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("fixture ID reached the supplier transport")
		return nil, nil
	})
	for _, id := range []string{FangfangGmailVIPProductID, "fixture-plus-legacy", FangfangPlusVIPProductID} {
		in := fangfangPurchaseInput()
		in.ProductID = id
		_, err := c.PurchaseOnce(t.Context(), in)
		fangfangRequirePurchaseKind(t, err, "invalid_request")
	}
}

func TestReviewedDeliveryChangeIsDistinctFromReadFailure(t *testing.T) {
	var row map[string]any
	if err := json.Unmarshal([]byte(fangfangMuseFixture), &row); err != nil {
		t.Fatal(err)
	}
	row["productId"] = FangfangPlusPasskeyProductID
	for _, tc := range []struct{ name, description string }{
		{"Different edition", "格式：电子邮件|通过GPT|2FA|万能钥匙"},
		{"ChatGPT Plus Apple Pay 带 Passkey 30D - 全面保修", "格式：A|B|C|different"},
	} {
		row["name"], row["description"] = tc.name, tc.description
		data, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		status := http.StatusOK
		body := fangfangCatalog(string(data))
		a := fangfangTestClient(t, func(*http.Request) (*http.Response, error) {
			return fangfangTestResponse(status, body), nil
		})
		id := fangfangReviewedProducts[FangfangPlusPasskeyProductID]
		if p, err := a.GetProduct(context.Background(), id); p != nil || err != ErrDeliveryContractChanged {
			t.Fatalf("changed delivery accepted or misclassified: %v", err)
		}
		body = fangfangCatalog("")
		if p, err := a.GetProduct(context.Background(), id); p != nil || err != ErrUpstreamProductUnavailable {
			t.Fatalf("missing row misclassified: %v", err)
		}
		status = http.StatusServiceUnavailable
		if p, err := a.GetProduct(context.Background(), id); p != nil || err == nil || err == ErrDeliveryContractChanged || err == ErrUpstreamProductUnavailable {
			t.Fatalf("transport failure misclassified: %v", err)
		}
	}
}
