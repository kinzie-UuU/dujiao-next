package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"

	"github.com/dujiao-next/internal/constants"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/shopspring/decimal"
)

const FangfangPlusPasskeyProductID = "6a4b4d7d1827db4ca39bb8be"
const FangfangPlusVIPProductID = "fixture-plus-vip"

const fangfangOrigin = "https://canboso.com"
const fangfangResponseLimit = 8 << 20

// These stable adapter IDs are not truncated supplier IDs. Never reassign one:
// existing product/SKU mappings persist these values in the local database.
var fangfangReviewedProducts = map[string]uint{
	FangfangGmailProductID:       3, // Aged Gmail, random 2010–2022; recovery email and/or 2FA.
	"6aeedc6cadf360530f5faf80":   1, // Muse 31B, first-login warranty only.
	FangfangPlusPasskeyProductID: 2, // Reissued 30-day full warranty with Passkey.
}

type fangfangAdapter struct {
	products map[string]uint
	key      string
	client   *http.Client
}

var _ Adapter = (*fangfangAdapter)(nil)

func newFangfangAdapter(conn *siteconnectiondomain.Connection) (*fangfangAdapter, error) {
	if conn == nil || strings.TrimSuffix(conn.BaseURL, "/") != fangfangOrigin {
		return nil, errors.New("Fang Fang requires " + fangfangOrigin)
	}
	key := strings.TrimSpace(conn.ApiSecret)
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return nil, errors.New("Fang Fang API credential is required")
	}
	return &fangfangAdapter{products: fangfangReviewedProducts, key: key, client: newImageHTTPClient()}, nil
}

// Only documented, read-only endpoints are reachable through this client.
func (a *fangfangAdapter) read(ctx context.Context, endpoint string, out any) error {
	if endpoint != "/balance" && endpoint != "/products" {
		return errors.New("unsupported Fang Fang read endpoint")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fangfangOrigin+"/api/v2/telegram-buyer"+endpoint, nil)
	if err != nil {
		return errors.New("invalid Fang Fang request")
	}
	req.Header.Set("x-buyer-key", a.key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "UuUAiGC-Supplier-Preflight/1.0")
	resp, err := a.client.Do(req)
	if err != nil {
		return errors.New("Fang Fang request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Fang Fang HTTP status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, fangfangResponseLimit+1))
	if err != nil || len(body) > fangfangResponseLimit {
		return errors.New("invalid Fang Fang response")
	}
	var envelope struct {
		Success        bool            `json:"success"`
		WalletCurrency json.RawMessage `json:"walletCurrency"`
		Currency       json.RawMessage `json:"currency"`
	}
	if json.Unmarshal(body, &envelope) != nil || !envelope.Success {
		return errors.New("invalid Fang Fang Global USD response")
	}
	isUSD := func(raw json.RawMessage) bool {
		var value string
		return json.Unmarshal(raw, &value) == nil && value == "USD"
	}
	validCurrency := isUSD(envelope.WalletCurrency)
	if endpoint == "/balance" {
		// Balance now uses currency; retain the historical walletCurrency form.
		// Every supplied currency field must explicitly agree on USD. Products
		// still requires walletCurrency and never falls back to currency.
		validCurrency = (len(envelope.Currency) > 0 || len(envelope.WalletCurrency) > 0) &&
			(len(envelope.Currency) == 0 || isUSD(envelope.Currency)) &&
			(len(envelope.WalletCurrency) == 0 || isUSD(envelope.WalletCurrency))
	}
	if !validCurrency {
		return errors.New("invalid Fang Fang Global USD response")
	}
	if json.Unmarshal(body, out) != nil {
		return errors.New("invalid Fang Fang data")
	}
	return nil
}

func fangfangAmount(raw json.Number, allowZero bool) (decimal.Decimal, error) {
	if len(raw.String()) == 0 || len(raw.String()) > 64 {
		return decimal.Zero, errors.New("invalid Fang Fang amount")
	}
	d, err := decimal.NewFromString(raw.String())
	if err != nil || d.Exponent() < -8 || d.Exponent() > 18 || d.IsNegative() || (!allowZero && d.IsZero()) {
		return decimal.Zero, errors.New("invalid Fang Fang amount")
	}
	return d, nil
}

func (a *fangfangAdapter) Ping(ctx context.Context) (*PingResult, error) {
	var response struct {
		Balance json.Number `json:"balance"`
	}
	if err := a.read(ctx, "/balance", &response); err != nil {
		return nil, err
	}
	balance, err := fangfangAmount(response.Balance, true)
	if err != nil {
		return nil, err
	}
	return &PingResult{SiteName: "Fang Fang Global", ProtocolVersion: "buyer-v2-readonly", Balance: balance.String(), Currency: "USD"}, nil
}
func (a *fangfangAdapter) ListCategories(context.Context) (*CategoryListResult, error) {
	return &CategoryListResult{Supported: false}, nil
}

type fangfangCatalogProduct struct {
	ID          string `json:"productId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Type        string `json:"productType"`
	Price       struct {
		Amount   json.Number `json:"amount"`
		Currency string      `json:"currency"`
	} `json:"price"`
	Availability struct {
		Available *int `json:"available"`
	} `json:"availability"`
	Requirements json.RawMessage `json:"purchaseRequirements"`
}

// onlyID zero requests the full reviewed catalog. For a stock check or purchase
// preflight, validate every matching row (including duplicates) and no others.
func (a *fangfangAdapter) reviewedProducts(ctx context.Context, onlyID uint) ([]UpstreamProduct, error) {
	var response struct {
		Products []json.RawMessage `json:"products"`
	}
	if err := a.read(ctx, "/products", &response); err != nil {
		return nil, err
	}
	if response.Products == nil {
		return nil, errors.New("invalid Fang Fang catalog")
	}
	items := make([]UpstreamProduct, 0, len(a.products))
	seen := map[uint]bool{}
	for _, raw := range response.Products {
		var identity struct {
			ID string `json:"productId"`
		}
		if err := json.Unmarshal(raw, &identity); err != nil {
			if onlyID != 0 {
				continue
			}
			return nil, errors.New("invalid Fang Fang data")
		}
		id, ok := a.products[identity.ID]
		if !ok || (onlyID != 0 && id != onlyID) {
			continue
		}
		var p fangfangCatalogProduct
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, errors.New("invalid reviewed Fang Fang product")
		}
		// The supplier reused the VIP ID for a different delivery contract.
		// Stop before taking an order if the advertised fields change again.
		if p.ID == FangfangPlusPasskeyProductID {
			// The previous three-field account shared this supplier ID.
			formats := 0
			for line := range strings.SplitSeq(p.Description, "\n") {
				line = strings.TrimPrefix(strings.Join(strings.Fields(line), ""), "📌")
				if strings.HasPrefix(line, "格式") {
					if line != "格式：电子邮件|通过GPT|2FA|万能钥匙" {
						return nil, errors.New("unexpected Plus delivery fields")
					}
					formats++
				}
			}
			if formats != 1 || !strings.HasSuffix(strings.TrimSpace(p.Name), "ChatGPT Plus Apple Pay 带 Passkey 30D - 全面保修") {
				return nil, errors.New("unexpected Plus delivery contract")
			}
		}
		if p.ID == FangfangGmailVIPProductID {
			format, _, _ := strings.Cut(p.Description, "\n")
			switch strings.Join(strings.Fields(format), "") {
			case "格式：Gmail|密码|双重验证", "格式：Gmail|pass|2FA":
			default:
				return nil, errors.New("unexpected Fang Fang Gmail VIP delivery format")
			}
		}
		price, err := fangfangAmount(p.Price.Amount, false)
		requirements := strings.TrimSpace(string(p.Requirements))
		if err != nil || seen[id] || p.Price.Currency != "USD" || p.Type != "account" || p.Availability.Available == nil || *p.Availability.Available < 0 || strings.TrimSpace(p.Name) == "" || (requirements != "" && requirements != "null" && requirements != "{}") {
			return nil, errors.New("invalid reviewed Fang Fang product")
		}
		seen[id] = true
		stock := constants.ProductStockStatusInStock
		if *p.Availability.Available == 0 {
			stock = constants.ProductStockStatusOutOfStock
		}
		description := html.EscapeString(p.Description)
		items = append(items, UpstreamProduct{ID: id, Title: jsonmap.JSON{"zh-CN": p.Name}, Description: jsonmap.JSON{"zh-CN": description}, Content: jsonmap.JSON{"zh-CN": description}, PriceAmount: price.String(), Currency: "USD", FulfillmentType: constants.FulfillmentTypeAuto, IsActive: true, SKUs: []UpstreamSKU{{ID: id, SKUCode: p.ID, PriceAmount: price.String(), StockStatus: stock, StockQuantity: *p.Availability.Available, IsActive: true}}})
	}
	return items, nil
}

func (a *fangfangAdapter) ListProducts(ctx context.Context, opts ListProductsOpts) (*ProductListResult, error) {
	items, err := a.reviewedProducts(ctx, 0)
	if err != nil {
		return nil, err
	}
	total := len(items)
	if opts.PageSize > 0 {
		page := opts.Page
		if page < 1 {
			page = 1
		}
		if page-1 > total/opts.PageSize {
			items = []UpstreamProduct{}
		} else {
			items = items[(page-1)*opts.PageSize:]
			if len(items) > opts.PageSize {
				items = items[:opts.PageSize]
			}
		}
	}
	return &ProductListResult{Total: total, Items: items, IncludesInactive: false}, nil
}
func (a *fangfangAdapter) GetProduct(ctx context.Context, id uint) (*UpstreamProduct, error) {
	if id == 0 {
		return nil, ErrUpstreamProductUnavailable
	}
	items, err := a.reviewedProducts(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(items) != 1 {
		return nil, ErrUpstreamProductUnavailable
	}
	return &items[0], nil
}
func (a *fangfangAdapter) CreateOrder(context.Context, CreateUpstreamOrderReq) (*CreateUpstreamOrderResp, error) {
	return &CreateUpstreamOrderResp{OK: false, ErrorCode: "invalid_request", ErrorMessage: "Fang Fang purchasing is not enabled; read-only integration"}, nil
}
func (a *fangfangAdapter) GetOrder(context.Context, uint) (*UpstreamOrderDetail, error) {
	return nil, errors.New("Fang Fang order lookup is not enabled")
}
func (a *fangfangAdapter) CancelOrder(context.Context, uint) error {
	return errors.New("Fang Fang cancellation is not enabled")
}
func (a *fangfangAdapter) DownloadImage(context.Context, string) (string, error) {
	return "", errors.New("Fang Fang image download is not enabled")
}
