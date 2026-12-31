package application

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
	mappingcontract "uuuaigc.com/api/internal/modules/catalog/mapping/contract"
	mappingdomain "uuuaigc.com/api/internal/modules/catalog/mapping/domain"
	productdomain "uuuaigc.com/api/internal/modules/catalog/product/domain"
	siteconnectiondomain "uuuaigc.com/api/internal/modules/siteconnection/domain"
	"uuuaigc.com/api/internal/upstream"

	settingsintegration "uuuaigc.com/api/internal/modules/settings/schema/integration"
)

// fakeSettingsProvider 以固定同步间隔实现 SettingsProvider。
type fakeSettingsProvider struct {
	interval time.Duration
}

func (f fakeSettingsProvider) GetUpstreamSyncConfig(fallbackInterval string) (settingsintegration.UpstreamSyncConfig, error) {
	cfg := settingsintegration.DefaultUpstreamSyncConfig()
	cfg.IntervalMinutes = int(f.interval / time.Minute)
	return cfg, nil
}

func (f fakeSettingsProvider) GetUpstreamSyncInterval(fallbackInterval string) (time.Duration, error) {
	return f.interval, nil
}

func TestComputeFullSyncIntervalFloorsAt24h(t *testing.T) {
	svc := &Service{settings: fakeSettingsProvider{interval: 5 * time.Minute}}

	// 5m 同步间隔 × 3 = 15m < 24h，期望落到 24h floor
	got := svc.computeFullSyncInterval()
	if got != fullSyncIntervalFloor {
		t.Fatalf("expected floor=24h, got %v", got)
	}
}

func TestComputeFullSyncIntervalScalesWithLongInterval(t *testing.T) {
	svc := &Service{settings: fakeSettingsProvider{interval: 12 * time.Hour}}

	// 12h * 3 = 36h，应使用 scaled 值
	got := svc.computeFullSyncInterval()
	want := 36 * time.Hour
	if got != want {
		t.Fatalf("expected %v, got %v", want, got)
	}
}

func TestComputeFullSyncIntervalWithoutSettings(t *testing.T) {
	svc := &Service{}
	got := svc.computeFullSyncInterval()
	if got != fullSyncIntervalFloor {
		t.Fatalf("expected floor when settings=nil, got %v", got)
	}
}

type gmailTestStore struct {
	mappingcontract.ReadOnlyBindingRepository
	binding   *mappingdomain.ReadOnlyBinding
	stock     int
	calls     int
	bindings  map[uint]*mappingdomain.ReadOnlyBinding
	published map[uint]int
}

func (s *gmailTestStore) GetGmailStockBinding(productID uint) (*mappingdomain.ReadOnlyBinding, error) {
	if s.bindings != nil {
		return s.bindings[productID], nil
	}
	if s.binding != nil && s.binding.LocalProductID == productID {
		return s.binding, nil
	}
	return nil, nil
}
func (s *gmailTestStore) PublishGmailStock(b mappingdomain.ReadOnlyBinding, stock int, _ string, _ time.Time, _ time.Time) (int, error) {
	s.stock = stock
	if s.published == nil {
		s.published = map[uint]int{}
	}
	s.published[b.LocalProductID] = stock
	s.calls++
	return stock, nil
}

type gmailTestAdapter struct {
	upstream.Adapter
	product  *upstream.UpstreamProduct
	err      error
	calls    int
	products map[uint]*upstream.UpstreamProduct
	errors   map[uint]error
}

func (a *gmailTestAdapter) GetProduct(ctx context.Context, id uint) (*upstream.UpstreamProduct, error) {
	a.calls++
	if _, ok := ctx.Deadline(); !ok {
		panic("supplier call needs deadline")
	}
	if a.products != nil {
		return a.products[id], a.errors[id]
	}
	return a.product, a.err
}

type gmailTestConnections struct {
	mappingcontract.ConnectionProvider
	adapter  *gmailTestAdapter
	inactive bool
}

func (c gmailTestConnections) GetByID(_ uint) (*siteconnectiondomain.Connection, error) {
	status := "active"
	if c.inactive {
		status = "disabled"
	}
	return &siteconnectiondomain.Connection{ID: 4, Protocol: "fangfang-readonly", BaseURL: "https://canboso.com", Status: status}, nil
}
func (c gmailTestConnections) GetAdapter(_ *siteconnectiondomain.Connection) (upstream.Adapter, error) {
	return c.adapter, nil
}
func gmailTestService(stock int) (*Service, *gmailTestStore, *gmailTestAdapter) {
	store := &gmailTestStore{binding: &mappingdomain.ReadOnlyBinding{ID: 2, ConnectionID: 4, LocalProductID: 51, LocalSKUID: 86, UpstreamProductID: 3, UpstreamSKUCode: productdomain.GmailSupplierProductID, Currency: "USD", UpstreamPrice: "1.49"}}
	adapter := &gmailTestAdapter{product: &upstream.UpstreamProduct{ID: 3, IsActive: true, Currency: "USD", SKUs: []upstream.UpstreamSKU{{ID: 3, SKUCode: productdomain.GmailSupplierProductID, IsActive: true, StockQuantity: stock, PriceAmount: "1.49"}}}}
	return &Service{readOnlyBindings: store, connections: gmailTestConnections{adapter: adapter}}, store, adapter
}
func TestGmailPreorderAlwaysReadsSupplierAndFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name    string
		stock   int
		err     error
		wantErr bool
	}{{"available", 3, nil, false}, {"empty", 0, nil, true}, {"timeout", 3, context.DeadlineExceeded, true}} {
		t.Run(tc.name, func(t *testing.T) {
			svc, store, adapter := gmailTestService(tc.stock)
			adapter.err = tc.err
			adapter.product.SKUs[0].PriceAmount = "1.49"
			err := svc.EnsureUpstreamStockForOrder(86, 1)
			if (err != nil) != tc.wantErr || adapter.calls != 1 || store.calls != 1 {
				t.Fatalf("err=%v reads=%d writes=%d", err, adapter.calls, store.calls)
			}
			if tc.err != nil && store.stock != 0 {
				t.Fatal("failed read left sellable stock")
			}
		})
	}
	svc, _, adapter := gmailTestService(3)
	if err := svc.EnsureUpstreamStockForOrder(85, 1); err != nil || adapter.calls != 0 {
		t.Fatal("unreviewed stock behavior changed")
	}
}
func TestGmailSupplyIdentityAndPriceArePurchaseCompatible(t *testing.T) {
	for _, kind := range []string{"wrong-id", "price-cap", "disabled", "inactive-supplier"} {
		t.Run(kind, func(t *testing.T) {
			svc, store, a := gmailTestService(7)
			switch kind {
			case "wrong-id":
				a.product.SKUs[0].SKUCode = "other"
			case "price-cap":
				a.product.SKUs[0].PriceAmount = "1.49000001"
			case "disabled":
				a.product.IsActive = false
			case "inactive-supplier":
				svc.connections = gmailTestConnections{adapter: a, inactive: true}
			}
			_, err := svc.SyncGmailStock()
			if !errors.Is(err, mappingcontract.ErrUpstreamStockInsufficient) || store.stock != 0 {
				t.Fatalf("err=%v stock=%d", err, store.stock)
			}
		})
	}
}

type noGmailNormalMappings struct {
	mappingcontract.MappingRepository
}

func (noGmailNormalMappings) ListAllActive() ([]mappingdomain.Mapping, error) { return nil, nil }
func TestStockJobSyncsGmailWithoutConventionalMappings(t *testing.T) {
	svc, store, adapter := gmailTestService(5)
	svc.mappings = noGmailNormalMappings{}
	if err := svc.SyncAllStock(settingsintegration.DefaultUpstreamSyncConfig()); err != nil {
		t.Fatal(err)
	}
	if store.stock != 5 || adapter.calls != 1 {
		t.Fatalf("Gmail missing from job: stock=%d calls=%d", store.stock, adapter.calls)
	}
}

func TestStockJobDistinguishesSoldOutFromFailedQuote(t *testing.T) {
	svc, store, adapter := gmailTestService(0)
	svc.mappings = noGmailNormalMappings{}
	if err := svc.SyncAllStock(settingsintegration.DefaultUpstreamSyncConfig()); err != nil || store.stock != 0 {
		t.Fatalf("valid zero stock: stock=%d err=%v", store.stock, err)
	}
	adapter.err = errors.New("private supplier detail")
	err := svc.SyncAllStock(settingsintegration.DefaultUpstreamSyncConfig())
	if !errors.Is(err, mappingcontract.ErrUpstreamStockInsufficient) || store.stock != 0 || err.Error() != "product 51: catalog read failed: "+mappingcontract.ErrUpstreamStockInsufficient.Error() {
		t.Fatalf("failed quote: stock=%d err=%v", store.stock, err)
	}
	if err := svc.EnsureUpstreamStockForOrder(86, 1); err != mappingcontract.ErrUpstreamStockInsufficient {
		t.Fatalf("unexpected customer-facing error: %v", err)
	}
}

func TestGmailVIPStockIsIndependentAndAlwaysAttempted(t *testing.T) {
	for _, failed := range []uint{0, 3, 4} {
		t.Run(fmt.Sprint(failed), func(t *testing.T) {
			svc, store, adapter := gmailTestService(5)
			vip, _ := productdomain.GmailStockPolicyForProduct(productdomain.GmailVIPProductID)
			store.bindings = map[uint]*mappingdomain.ReadOnlyBinding{51: store.binding, vip.ProductID: {ID: 4, ConnectionID: 4, LocalProductID: vip.ProductID, LocalSKUID: vip.SKUID, UpstreamProductID: vip.UpstreamID, UpstreamSKUCode: vip.SupplierProductID, Currency: "USD", UpstreamPrice: vip.MaxUSD}}
			adapter.products = map[uint]*upstream.UpstreamProduct{3: adapter.product, 4: {ID: 4, IsActive: true, Currency: "USD", SKUs: []upstream.UpstreamSKU{{ID: 4, SKUCode: vip.SupplierProductID, IsActive: true, StockQuantity: 9, PriceAmount: vip.MaxUSD}}}}
			adapter.errors = map[uint]error{failed: context.DeadlineExceeded}
			svc.mappings = noGmailNormalMappings{}
			err := svc.SyncAllStock(settingsintegration.DefaultUpstreamSyncConfig())
			if (err != nil) != (failed != 0) || adapter.calls != 2 || store.calls != 2 {
				t.Fatalf("err=%v reads=%d writes=%d", err, adapter.calls, store.calls)
			}
			aged, vipStock := 5, 9
			if failed == 3 {
				aged = 0
			}
			if failed == 4 {
				vipStock = 0
			}
			if store.published[51] != aged || store.published[9053] != vipStock {
				t.Fatalf("stock leaked: %+v", store.published)
			}
		})
	}
}

func TestGmailVIPPreorderRejectsOldIdentityAndPriceDrift(t *testing.T) {
	for _, kind := range []string{"available", "wrong-product", "old-sku", "price-cap", "absent-binding"} {
		t.Run(kind, func(t *testing.T) {
			svc, store, adapter := gmailTestService(5)
			policy, _ := productdomain.GmailStockPolicyForProduct(9053)
			store.binding = &mappingdomain.ReadOnlyBinding{ID: 4, ConnectionID: 4, LocalProductID: 9053, LocalSKUID: 9090, UpstreamProductID: 4, UpstreamSKUCode: policy.SupplierProductID, Currency: "USD", UpstreamPrice: policy.MaxUSD}
			adapter.product.ID = 4
			adapter.product.SKUs[0].ID = 4
			adapter.product.SKUs[0].SKUCode = policy.SupplierProductID
			adapter.product.SKUs[0].PriceAmount = "1.87"
			switch kind {
			case "wrong-product":
				adapter.product.ID = 3
			case "old-sku":
				adapter.product.SKUs[0].SKUCode = productdomain.GmailSupplierProductID
			case "price-cap":
				adapter.product.SKUs[0].PriceAmount = "1.87000001"
			case "absent-binding":
				store.binding = nil
			}
			err := svc.EnsureUpstreamStockForOrder(9090, 1)
			if (err != nil) != (kind != "available") {
				t.Fatalf("err=%v", err)
			}
			if kind != "available" && store.stock != 0 {
				t.Fatal("invalid VIP supply left stock")
			}
			if _, changed := store.published[51]; changed {
				t.Fatal("VIP check touched old Gmail")
			}
		})
	}
}

func TestPlusStockJobIsIndependentFromGmailFailures(t *testing.T) {
	for _, failed := range []uint{0, 3, 4, 2} {
		t.Run(fmt.Sprint(failed), func(t *testing.T) {
			svc, store, adapter := gmailTestService(5)
			store.bindings = map[uint]*mappingdomain.ReadOnlyBinding{}
			adapter.products = map[uint]*upstream.UpstreamProduct{}
			for _, productID := range []uint{51, 9053, 41} {
				p, ok := productdomain.GmailStockPolicyForProduct(productID)
				if !ok {
					t.Fatal("missing policy")
				}
				store.bindings[productID] = &mappingdomain.ReadOnlyBinding{ID: p.UpstreamID, ConnectionID: 4, LocalProductID: p.ProductID, LocalSKUID: p.SKUID, UpstreamProductID: p.UpstreamID, UpstreamSKUCode: p.SupplierProductID, Currency: "USD", UpstreamPrice: p.MaxUSD}
				adapter.products[p.UpstreamID] = &upstream.UpstreamProduct{ID: p.UpstreamID, IsActive: true, Currency: "USD", SKUs: []upstream.UpstreamSKU{{ID: p.UpstreamID, SKUCode: p.SupplierProductID, IsActive: true, StockQuantity: 100, PriceAmount: p.MaxUSD}}}
			}
			adapter.errors = map[uint]error{failed: context.DeadlineExceeded}
			svc.mappings = noGmailNormalMappings{}
			err := svc.SyncAllStock(settingsintegration.DefaultUpstreamSyncConfig())
			if (err != nil) != (failed != 0) || adapter.calls != 3 || store.calls != 3 {
				t.Fatalf("err=%v reads=%d writes=%d", err, adapter.calls, store.calls)
			}
			for _, productID := range []uint{51, 9053, 41} {
				p, _ := productdomain.GmailStockPolicyForProduct(productID)
				want := 100
				if p.UpstreamID == failed {
					want = 0
				}
				if store.published[productID] != want {
					t.Fatalf("cross-product stock=%+v", store.published)
				}
			}
		})
	}
}

func TestPlusPreorderReadsLiveSupplyAndRecoversAfterFailure(t *testing.T) {
	for _, kind := range []string{"timeout", "absent product", "sold out", "price cap", "fraction over cap", "old native", "old stable", "previous VIP native", "previous VIP stable", "inactive"} {
		t.Run(kind, func(t *testing.T) {
			svc, store, adapter := gmailTestService(100)
			policy, _ := productdomain.GmailStockPolicyForProduct(productdomain.PlusProductID)
			store.binding = &mappingdomain.ReadOnlyBinding{ID: 3, ConnectionID: 4, LocalProductID: 41, LocalSKUID: 74, UpstreamProductID: 2, UpstreamSKUCode: policy.SupplierProductID, Currency: "USD", UpstreamPrice: policy.MaxUSD}
			good := &upstream.UpstreamProduct{ID: 2, IsActive: true, Currency: "USD", SKUs: []upstream.UpstreamSKU{{ID: 2, SKUCode: "6a4b4d7d1827db4ca39bb8be", IsActive: true, StockQuantity: 100, PriceAmount: "5.28999999"}}}
			adapter.product = good
			if err := svc.EnsureUpstreamStockForOrder(74, 1); err != nil || store.stock != 100 {
				t.Fatalf("initial=%d %v", store.stock, err)
			}
			bad := *good
			bad.SKUs = append([]upstream.UpstreamSKU(nil), good.SKUs...)
			adapter.product = &bad
			switch kind {
			case "timeout":
				adapter.err = context.DeadlineExceeded
			case "absent product":
				adapter.product = nil
			case "sold out":
				bad.SKUs[0].StockQuantity = 0
			case "price cap":
				bad.SKUs[0].PriceAmount = "10"
			case "fraction over cap":
				bad.SKUs[0].PriceAmount = "10.00000001"
			case "old native":
				bad.SKUs[0].SKUCode = "fixture-plus-vip"
			case "old stable":
				bad.ID = 6
				bad.SKUs[0].ID = 6
			case "previous VIP native":
				bad.SKUs[0].SKUCode = "fixture-plus-legacy"
			case "previous VIP stable":
				bad.ID = 5
				bad.SKUs[0].ID = 5
			case "inactive":
				bad.IsActive = false
			}
			if err := svc.EnsureUpstreamStockForOrder(74, 1); !errors.Is(err, mappingcontract.ErrUpstreamStockInsufficient) || store.stock != 0 {
				t.Fatalf("failure stock=%d err=%v", store.stock, err)
			}
			adapter.product = good
			adapter.err = nil
			if err := svc.EnsureUpstreamStockForOrder(74, 1); err != nil || store.stock != 100 {
				t.Fatalf("restore=%d %v", store.stock, err)
			}
			if adapter.calls != 3 {
				t.Fatalf("cached supplier reads: %d", adapter.calls)
			}
			if _, ok := store.published[51]; ok {
				t.Fatal("Plus touched Gmail")
			}
		})
	}
}

type unavailableStockStore struct {
	*gmailTestStore
	failure error
}

func (s unavailableStockStore) PublishGmailStock(mappingdomain.ReadOnlyBinding, int, string, time.Time, time.Time) (int, error) {
	return 0, s.failure
}

func TestStockHoldRequiresConfirmedClosureAndRecovers(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure error
		price   string
		hold    string
	}{
		{"changed delivery", upstream.ErrDeliveryContractChanged, "", mappingcontract.HoldDeliveryContract},
		{"missing item", upstream.ErrUpstreamProductUnavailable, "", mappingcontract.HoldProductMissing},
		{"over ceiling", nil, "999999", mappingcontract.HoldPriceCap},
		{"invalid quote", nil, "invalid", ""},
		{"read failure", errors.New("synthetic transport detail"), "", ""},
		{"mixed", errors.Join(upstream.ErrDeliveryContractChanged, errors.New("synthetic failure")), "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, store, adapter := gmailTestService(5)
			svc.mappings = noGmailNormalMappings{}
			cfg := settingsintegration.DefaultUpstreamSyncConfig()
			sku := &adapter.product.SKUs[0]
			original := sku.PriceAmount
			if tc.price != "" {
				sku.PriceAmount = tc.price
			}
			adapter.err = tc.failure
			store.stock = 5
			err := svc.SyncAllStock(cfg)
			var hold *mappingcontract.StockHold
			if !errors.Is(err, mappingcontract.ErrUpstreamStockInsufficient) || store.stock != 0 || store.calls != 1 ||
				errors.As(err, &hold) != (tc.hold != "") {
				t.Fatalf("unexpected closure: stock=%d err=%v", store.stock, err)
			}
			if hold != nil && (hold.Reason != tc.hold || hold.ProductID != productdomain.GmailProductID) {
				t.Fatalf("wrong hold: %v", hold)
			}
			if got := svc.EnsureUpstreamStockForOrder(store.binding.LocalSKUID, 1); got != mappingcontract.ErrUpstreamStockInsufficient || store.stock != 0 {
				t.Fatalf("pre-order allowed or exposed supplier details: %v", got)
			}
			adapter.err = nil
			sku.PriceAmount = original
			if err := svc.SyncAllStock(cfg); err != nil || store.stock != 5 || adapter.calls != 3 {
				t.Fatalf("fresh compliant quote did not recover: %d %v", store.stock, err)
			}
		})
	}
}

func TestStockHoldNeverOverridesPersistenceFailure(t *testing.T) {
	svc, store, adapter := gmailTestService(5)
	failure := errors.New("storage failed")
	svc.readOnlyBindings = unavailableStockStore{store, failure}
	adapter.err = upstream.ErrDeliveryContractChanged
	if _, err := svc.SyncGmailStock(); err != failure {
		t.Fatalf("write failure masked: %v", err)
	}
}
