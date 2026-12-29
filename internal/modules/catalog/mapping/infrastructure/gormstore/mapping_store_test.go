package gormstore

import (
	"fmt"
	productstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	"testing"
	"time"

	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"

	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"

	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"

	"github.com/dujiao-next/internal/constants"
	mappingcontract "github.com/dujiao-next/internal/modules/catalog/mapping/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func setupMappingStoreTest(t *testing.T) (*MappingStore, *SKUMappingStore, *gorm.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:mapping_store_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&categorydomain.Category{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&siteconnectiondomain.Connection{},
		&mappingdomain.Mapping{},
		&mappingdomain.SKUMapping{},
	); err != nil {
		t.Fatalf("migrate mapping models failed: %v", err)
	}
	defaultCategory := categorydomain.Category{
		ID:       1,
		Slug:     "default-test-category",
		NameJSON: jsonmap.JSON{"zh-CN": "default"},
		IsActive: true,
	}
	if err := db.Create(&defaultCategory).Error; err != nil {
		t.Fatalf("seed default category failed: %v", err)
	}
	return NewMappingStore(db), NewSKUMappingStore(db), db
}

func TestReadOnlyQuoteDoesNotOverwriteNewerRequest(t *testing.T) {
	_, _, db := setupMappingStoreTest(t)
	if err := db.AutoMigrate(&mappingdomain.ReadOnlyBinding{}); err != nil {
		t.Fatal(err)
	}
	store := NewReadOnlyBindingStore(db)
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	quote := func(at time.Time, price string, stock int) *mappingdomain.ReadOnlyBinding {
		return &mappingdomain.ReadOnlyBinding{ConnectionID: 4, LocalProductID: 50, LocalSKUID: 85, UpstreamProductID: 1, UpstreamSKUCode: "supplier-item", Currency: "USD", UpstreamPrice: price, UpstreamStock: stock, QuotedAt: at}
	}
	newer := quote(now, "1.50", 2)
	if err := store.StoreReadOnlyQuote(newer); err != nil {
		t.Fatal(err)
	}
	older := quote(now.Add(-time.Second), "0.96", 10)
	if err := store.StoreReadOnlyQuote(older); err != nil {
		t.Fatal(err)
	}
	if older.UpstreamPrice != "1.50" || older.UpstreamStock != 2 || !older.QuotedAt.Equal(now) {
		t.Fatalf("stale quote overwrote latest: %+v", older)
	}
	latest := quote(now.Add(time.Second), "2.00", 1)
	if err := store.StoreReadOnlyQuote(latest); err != nil {
		t.Fatal(err)
	}
	if latest.UpstreamPrice != "2.00" || latest.UpstreamStock != 1 || !latest.QuotedAt.Equal(now.Add(time.Second)) {
		t.Fatalf("new quote was not stored: %+v", latest)
	}
}

func createMappedProduct(t *testing.T, db *gorm.DB, slug, title string) *productdomain.Product {
	t.Helper()
	product := &productdomain.Product{
		CategoryID:      1,
		Slug:            slug,
		TitleJSON:       jsonmap.JSON{"zh-CN": title},
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(100)),
		PurchaseType:    constants.ProductPurchaseMember,
		FulfillmentType: constants.FulfillmentTypeUpstream,
		IsMapped:        true,
		IsActive:        true,
	}
	if err := db.Create(product).Error; err != nil {
		t.Fatalf("create product failed: %v", err)
	}
	return product
}

func createMapping(t *testing.T, store *MappingStore, connectionID, localProductID, upstreamProductID uint, upstreamStatus string, isActive bool) *mappingdomain.Mapping {
	t.Helper()
	mapping := &mappingdomain.Mapping{
		ConnectionID:      connectionID,
		LocalProductID:    localProductID,
		UpstreamProductID: upstreamProductID,
		UpstreamStatus:    upstreamStatus,
		IsActive:          true,
	}
	if err := store.Create(mapping); err != nil {
		t.Fatalf("create mapping failed: %v", err)
	}
	// IsActive 带 default:true 标签，Create 会忽略 false 零值，停用需走 Update
	if !isActive {
		mapping.IsActive = false
		if err := store.Update(mapping); err != nil {
			t.Fatalf("deactivate mapping failed: %v", err)
		}
	}
	return mapping
}

func TestMappingStoreListFiltersAndPaginates(t *testing.T) {
	store, _, db := setupMappingStoreTest(t)

	rechargeCard := createMappedProduct(t, db, "recharge-card", "上游充值卡")
	plainProduct := createMappedProduct(t, db, "plain-product", "普通商品")
	otherSite := createMappedProduct(t, db, "other-site", "另一站点商品")

	createMapping(t, store, 1, rechargeCard.ID, 1001, mappingdomain.UpstreamStatusActive, true)
	inactive := createMapping(t, store, 1, plainProduct.ID, 1002, mappingdomain.UpstreamStatusInactive, false)
	createMapping(t, store, 2, otherSite.ID, 2001, mappingdomain.UpstreamStatusActive, true)

	if _, total, err := store.List(mappingcontract.ListFilter{}); err != nil || total != 3 {
		t.Fatalf("list all: total=%d err=%v, want 3", total, err)
	}
	if _, total, err := store.List(mappingcontract.ListFilter{ConnectionID: 1}); err != nil || total != 2 {
		t.Fatalf("list by connection: total=%d err=%v, want 2", total, err)
	}
	rows, total, err := store.List(mappingcontract.ListFilter{UpstreamStatus: mappingdomain.UpstreamStatusInactive})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != inactive.ID {
		t.Fatalf("list by upstream status: rows=%d total=%d err=%v, want the inactive mapping", len(rows), total, err)
	}
	if _, total, err := store.List(mappingcontract.ListFilter{ProductStatus: "active"}); err != nil || total != 2 {
		t.Fatalf("list by product status active: total=%d err=%v, want 2", total, err)
	}
	if _, total, err := store.List(mappingcontract.ListFilter{ProductStatus: "inactive"}); err != nil || total != 1 {
		t.Fatalf("list by product status inactive: total=%d err=%v, want 1", total, err)
	}
	rows, total, err = store.List(mappingcontract.ListFilter{Search: "充值"})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].LocalProductID != rechargeCard.ID {
		t.Fatalf("list by search: rows=%d total=%d err=%v, want the recharge card mapping", len(rows), total, err)
	}

	rows, total, err = store.List(mappingcontract.ListFilter{Page: 1, PageSize: 2})
	if err != nil || total != 3 || len(rows) != 2 {
		t.Fatalf("list page 1: rows=%d total=%d err=%v, want 2 rows of 3", len(rows), total, err)
	}
	rows, total, err = store.List(mappingcontract.ListFilter{Page: 2, PageSize: 2})
	if err != nil || total != 3 || len(rows) != 1 {
		t.Fatalf("list page 2: rows=%d total=%d err=%v, want 1 row of 3", len(rows), total, err)
	}
}

func TestMappingStoreDeleteByLocalProductRemovesSKUMappings(t *testing.T) {
	store, skuStore, db := setupMappingStoreTest(t)

	removed := createMappedProduct(t, db, "removed-product", "待删除商品")
	kept := createMappedProduct(t, db, "kept-product", "保留商品")
	removedMapping := createMapping(t, store, 1, removed.ID, 1001, mappingdomain.UpstreamStatusActive, true)
	keptMapping := createMapping(t, store, 1, kept.ID, 1002, mappingdomain.UpstreamStatusActive, true)

	for i, mappingID := range []uint{removedMapping.ID, removedMapping.ID, keptMapping.ID} {
		if err := skuStore.Create(&mappingdomain.SKUMapping{
			ProductMappingID: mappingID,
			LocalSKUID:       uint(100 + i),
			UpstreamSKUID:    uint(200 + i),
		}); err != nil {
			t.Fatalf("create sku mapping failed: %v", err)
		}
	}

	if err := store.DeleteByLocalProduct(removed.ID); err != nil {
		t.Fatalf("delete by local product failed: %v", err)
	}

	if mapping, err := store.GetByLocalProductID(removed.ID); err != nil || mapping != nil {
		t.Fatalf("removed mapping should be gone: mapping=%v err=%v", mapping, err)
	}
	if rows, err := skuStore.ListByProductMapping(removedMapping.ID); err != nil || len(rows) != 0 {
		t.Fatalf("removed sku mappings should be gone: rows=%d err=%v", len(rows), err)
	}
	var deletedMapping mappingdomain.Mapping
	if err := db.Where("id = ? AND deleted_at IS NOT NULL", removedMapping.ID).First(&deletedMapping).Error; err != nil {
		t.Fatalf("mapping must remain persisted with deleted_at: %v", err)
	}
	var deletedSKUCount int64
	if err := db.Model(&mappingdomain.SKUMapping{}).
		Where("product_mapping_id = ? AND deleted_at IS NOT NULL", removedMapping.ID).
		Count(&deletedSKUCount).Error; err != nil {
		t.Fatalf("count soft-deleted sku mappings: %v", err)
	}
	if deletedSKUCount != 2 {
		t.Fatalf("soft-deleted sku mappings = %d, want 2", deletedSKUCount)
	}
	if mapping, err := store.GetByLocalProductID(kept.ID); err != nil || mapping == nil {
		t.Fatalf("kept mapping should survive: mapping=%v err=%v", mapping, err)
	}
	if rows, err := skuStore.ListByProductMapping(keptMapping.ID); err != nil || len(rows) != 1 {
		t.Fatalf("kept sku mapping should survive: rows=%d err=%v", len(rows), err)
	}
}

func TestMappingStoreDeleteHidesMappingFromEveryReadPath(t *testing.T) {
	store, _, db := setupMappingStoreTest(t)
	product := createMappedProduct(t, db, "single-delete", "单条删除")
	mapping := createMapping(t, store, 9, product.ID, 9001, mappingdomain.UpstreamStatusActive, true)

	if err := store.Delete(mapping.ID); err != nil {
		t.Fatalf("delete mapping: %v", err)
	}

	if got, err := store.GetByID(mapping.ID); err != nil || got != nil {
		t.Fatalf("GetByID after delete = %#v, %v; want nil, nil", got, err)
	}
	if got, err := store.GetByConnectionAndUpstreamID(mapping.ConnectionID, mapping.UpstreamProductID); err != nil || got != nil {
		t.Fatalf("GetByConnectionAndUpstreamID after delete = %#v, %v; want nil, nil", got, err)
	}
	if rows, total, err := store.List(mappingcontract.ListFilter{}); err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("List after delete = rows %d total %d err %v; want empty", len(rows), total, err)
	}
	if rows, err := store.ListActiveByConnection(mapping.ConnectionID); err != nil || len(rows) != 0 {
		t.Fatalf("ListActiveByConnection after delete = rows %d err %v; want empty", len(rows), err)
	}
	if ids, err := store.ListUpstreamIDsByConnection(mapping.ConnectionID); err != nil || len(ids) != 0 {
		t.Fatalf("ListUpstreamIDsByConnection after delete = ids %v err %v; want empty", ids, err)
	}
}

func gmailStockFixture(t *testing.T) (*ReadOnlyBindingStore, *gorm.DB, mappingdomain.ReadOnlyBinding) {
	t.Helper()
	_, _, db := setupMappingStoreTest(t)
	for _, sql := range []string{"CREATE TABLE orders (id INTEGER PRIMARY KEY, status TEXT, updated_at DATETIME, deleted_at DATETIME)", "CREATE TABLE order_items (id INTEGER PRIMARY KEY, order_id INTEGER, product_id INTEGER, sku_id INTEGER, quantity INTEGER, deleted_at DATETIME)"} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AutoMigrate(&mappingdomain.ReadOnlyBinding{}); err != nil {
		t.Fatal(err)
	}
	conn := siteconnectiondomain.Connection{ID: 4, Name: "test", BaseURL: "https://canboso.com", Protocol: "fangfang-readonly", Status: "active", UpdatedAt: time.Now().Add(-time.Hour)}
	product := productdomain.Product{ID: 51, CategoryID: 1, Slug: "gmail-aged-2010-2022", TitleJSON: jsonmap.JSON{"en-US": "test"}, FulfillmentType: "manual", IsActive: true, ManualStockTotal: 8, ManualStockSold: 2}
	sku := productdomain.ProductSKU{ID: 86, ProductID: 51, SKUCode: "gmail", IsActive: true, ManualStockTotal: 8, ManualStockSold: 2}
	binding := mappingdomain.ReadOnlyBinding{ID: 2, ConnectionID: 4, LocalProductID: 51, LocalSKUID: 86, UpstreamProductID: 3, UpstreamSKUCode: productdomain.GmailSupplierProductID, Currency: "USD", UpstreamPrice: "1.49", UpstreamStock: 337, QuotedAt: time.Now().Add(-time.Hour)}
	for _, row := range []any{&conn, &product, &sku, &binding} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return NewReadOnlyBindingStore(db), db, binding
}
func readGmailSKU(t *testing.T, db *gorm.DB) productdomain.ProductSKU {
	t.Helper()
	var sku productdomain.ProductSKU
	if err := db.First(&sku, 86).Error; err != nil {
		t.Fatal(err)
	}
	return sku
}
func TestGmailStockMissingAndRestoredPreservesOwnership(t *testing.T) {
	store, db, b := gmailStockFixture(t)
	at := time.Now().UTC().Add(-time.Second)
	if got, err := store.PublishGmailStock(b, 0, "1.49", at, gmailConnectionVersion(db)); err != nil || got != 0 {
		t.Fatalf("empty got=%d err=%v", got, err)
	}
	sku := readGmailSKU(t, db)
	if sku.ManualStockSold != 2 || !sku.IsActive {
		t.Fatal("unrelated SKU fields changed")
	}
	if got, err := store.PublishGmailStock(b, 4, "1.49", at.Add(time.Millisecond), gmailConnectionVersion(db)); err != nil || got != 4 {
		t.Fatalf("restock got=%d err=%v", got, err)
	}
	if err := db.Model(&productdomain.ProductSKU{}).Where("id=86").Update("is_active", false).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := store.PublishGmailStock(b, 5, "1.49", at.Add(2*time.Millisecond), gmailConnectionVersion(db)); err != nil {
		t.Fatal(err)
	}
	if readGmailSKU(t, db).IsActive {
		t.Fatal("restock reenabled admin-disabled SKU")
	}
}
func TestGmailStockCountsReservationsAndOwedOrders(t *testing.T) {
	store, db, b := gmailStockFixture(t)
	started := time.Now().UTC().Add(-time.Second)
	if err := db.Model(&productdomain.ProductSKU{}).Where("id=86").Update("manual_stock_locked", 2).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO orders (id,status,updated_at) VALUES (1,'paid',?),(2,'delivered',?),(3,'delivered',?)", started.Add(-time.Hour), started.Add(time.Second), started.Add(-time.Hour).In(time.FixedZone("CST", 8*3600))).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO order_items (order_id,product_id,sku_id,quantity) VALUES (1,51,86,1),(2,51,86,1),(3,51,86,99)").Error; err != nil {
		t.Fatal(err)
	}
	if got, err := store.PublishGmailStock(b, 10, "1.49", started, gmailConnectionVersion(db)); err != nil || got != 6 {
		t.Fatalf("remaining=%d err=%v", got, err)
	}
	sku := readGmailSKU(t, db)
	if sku.ManualStockLocked != 2 || sku.ManualStockSold != 2 {
		t.Fatal("counters overwritten")
	}
	// A new local reservation between HTTP reads is retained; an older response
	// cannot restore the unit just reserved after the newer response.
	repo := productstore.NewSKUStore(db)
	if n, err := repo.ReserveManualStock(86, 1); err != nil || n != 1 {
		t.Fatalf("reserve n=%d err=%v", n, err)
	}
	if got, err := store.PublishGmailStock(b, 100, "1.49", started.Add(-time.Second), gmailConnectionVersion(db)); err != nil || got != 5 {
		t.Fatalf("out of order restored stock: %d %v", got, err)
	}
	if got, err := store.PublishGmailStock(b, 10, "1.49", started.Add(time.Millisecond), gmailConnectionVersion(db)); err != nil || got != 5 {
		t.Fatalf("concurrent reservation lost: %d %v", got, err)
	}
}
func TestGmailCancelCannotReopenSoldOutAndStaleCannotReserve(t *testing.T) {
	store, db, b := gmailStockFixture(t)
	repo := productstore.NewSKUStore(db)
	at := time.Now().UTC().Add(-time.Second)
	if _, err := store.PublishGmailStock(b, 3, "1.49", at, gmailConnectionVersion(db)); err != nil {
		t.Fatal(err)
	}
	if n, err := repo.ReserveManualStock(86, 1); err != nil || n != 1 {
		t.Fatalf("reserve=%d %v", n, err)
	}
	if _, err := store.PublishGmailStock(b, 0, "1.49", at.Add(time.Millisecond), gmailConnectionVersion(db)); err != nil {
		t.Fatal(err)
	}
	if n, err := repo.ReleaseManualStock(86, 1); err != nil || n != 1 {
		t.Fatalf("release=%d %v", n, err)
	}
	sku := readGmailSKU(t, db)
	if sku.ManualStockTotal != 0 || sku.ManualStockLocked != 0 {
		t.Fatal("cancel reopened sales")
	}
	if n, err := repo.ReserveManualStock(86, 1); err != nil || n != 0 {
		t.Fatalf("sold out reserve=%d %v", n, err)
	}
	db.Model(&productdomain.ProductSKU{}).Where("id=86").Update("manual_stock_total", 9)
	db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=2").Updates(map[string]any{"upstream_stock": 9, "quoted_at": at.Add(-time.Hour)})
	if n, err := repo.ReserveManualStock(86, 1); err != nil || n != 0 {
		t.Fatalf("stale reserve=%d %v", n, err)
	}
}
func TestGmailStockRejectsBindingDriftAndExpiredResponse(t *testing.T) {
	store, db, b := gmailStockFixture(t)
	db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=2").Update("quoted_at", time.Now().Add(-time.Hour))
	if got, err := store.PublishGmailStock(b, 10, "1.49", time.Now().Add(-11*time.Minute), gmailConnectionVersion(db)); err != nil || got != 0 {
		t.Fatalf("expired=%d %v", got, err)
	}
	db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=2").Update("upstream_sku_code", "other")
	if _, err := store.PublishGmailStock(b, 10, "1.49", time.Now(), gmailConnectionVersion(db)); err == nil {
		t.Fatal("binding drift accepted")
	}
}

func gmailConnectionVersion(db *gorm.DB) time.Time {
	var conn siteconnectiondomain.Connection
	db.First(&conn, 4)
	return conn.UpdatedAt
}

func TestGmailConnectionChangeDuringReadClosesInventory(t *testing.T) {
	store, db, b := gmailStockFixture(t)
	version := gmailConnectionVersion(db)
	started := time.Now().UTC()
	if err := db.Model(&siteconnectiondomain.Connection{}).Where("id=4").Updates(map[string]any{"api_secret": "rotated-ciphertext", "updated_at": version.Add(time.Second)}).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := store.PublishGmailStock(b, 12, "1.49", started, version); err != nil || got != 0 {
		t.Fatalf("rotated observation=%d %v", got, err)
	}
	if readGmailSKU(t, db).ManualStockTotal != 0 {
		t.Fatal("rotation left sellable stock")
	}
}
func TestGmailFutureQuoteCannotReserve(t *testing.T) {
	_, db, _ := gmailStockFixture(t)
	db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=2").Updates(map[string]any{"upstream_stock": 12, "quoted_at": time.Now().Add(time.Hour)})
	if n, err := productstore.NewSKUStore(db).ReserveManualStock(86, 1); err != nil || n != 0 {
		t.Fatalf("future quote reserve=%d %v", n, err)
	}
}

func TestGmailReservationComparesQuoteInstantsAcrossTimezones(t *testing.T) {
	_, db, _ := gmailStockFixture(t)
	at := time.Now().Add(-2 * time.Second)
	for _, stamp := range []string{at.UTC().Format(time.RFC3339Nano), at.In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05.999999999Z07:00")} {
		if err := db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=2").Updates(map[string]any{"quoted_at": stamp, "upstream_stock": 12}).Error; err != nil {
			t.Fatal(err)
		}
		if n, err := productstore.NewSKUStore(db).ReserveManualStock(86, 1); err != nil || n != 1 {
			t.Fatalf("same instant denied: n=%d err=%v stamp=%s", n, err, stamp)
		}
	}
	if err := db.Model(&siteconnectiondomain.Connection{}).Where("id=4").Update("api_secret", "rotated").Error; err != nil {
		t.Fatal(err)
	}
	if n, err := productstore.NewSKUStore(db).ReserveManualStock(86, 1); err != nil || n != 0 {
		t.Fatalf("connection newer than quote accepted: n=%d err=%v", n, err)
	}
}

func addGmailVIPStockFixture(t *testing.T, db *gorm.DB) mappingdomain.ReadOnlyBinding {
	t.Helper()
	p := productdomain.Product{ID: 9053, CategoryID: 1, Slug: "gmail-vip-example", TitleJSON: jsonmap.JSON{"en-US": "Gmail VIP"}, FulfillmentType: "manual", IsActive: true, ManualStockTotal: 7, ManualStockSold: 3}
	sku := productdomain.ProductSKU{ID: 9090, ProductID: 9053, SKUCode: "gmail-vip-example", IsActive: true, ManualStockTotal: 7, ManualStockSold: 3}
	b := mappingdomain.ReadOnlyBinding{ID: 4, ConnectionID: 4, LocalProductID: 9053, LocalSKUID: 9090, UpstreamProductID: 4, UpstreamSKUCode: productdomain.GmailVIPSupplierProductID, Currency: "USD", UpstreamPrice: "1.87", UpstreamStock: 7, QuotedAt: time.Now().Add(-time.Hour), CreatedAt: time.Date(2025, time.August, 11, 16, 0, 0, 0, time.UTC)}
	for _, row := range []any{&p, &sku, &b} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return b
}

func TestGmailVIPPublishAndReservationStayIsolated(t *testing.T) {
	store, db, aged := gmailStockFixture(t)
	vip := addGmailVIPStockFixture(t, db)
	for _, b := range []mappingdomain.ReadOnlyBinding{aged, vip} {
		got, err := store.GetGmailStockBinding(b.LocalProductID)
		if err != nil || got == nil || got.ID != b.ID {
			t.Fatalf("binding %+v %v", got, err)
		}
	}
	at := time.Now().UTC().Add(-time.Second)
	if err := db.Exec("INSERT INTO orders(id,status,updated_at) VALUES(1,'paid',?),(2,'delivered',?)", at.Add(-time.Hour), at.Add(time.Millisecond)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO order_items(order_id,product_id,sku_id,quantity) VALUES(1,9053,9090,1),(2,9053,9090,1),(1,51,86,20)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&productdomain.ProductSKU{}).Where("id=9090").Update("manual_stock_locked", 1).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := store.PublishGmailStock(vip, 8, "1.87", at, gmailConnectionVersion(db)); err != nil || got != 5 {
		t.Fatalf("remaining=%d %v", got, err)
	}
	if readGmailSKU(t, db).ManualStockTotal != 8 {
		t.Fatal("VIP changed aged inventory")
	}
	repo := productstore.NewSKUStore(db)
	if n, err := repo.ReserveManualStock(9090, 1); err != nil || n != 1 {
		t.Fatalf("reserve=%d %v", n, err)
	}
	if got, err := store.PublishGmailStock(vip, 100, "1.87", at.Add(-time.Second), gmailConnectionVersion(db)); err != nil || got != 4 {
		t.Fatalf("old VIP quote restored stock: %d %v", got, err)
	}
	if got, err := store.PublishGmailStock(vip, 0, "1.87", at.Add(2*time.Millisecond), gmailConnectionVersion(db)); err != nil || got != 0 {
		t.Fatalf("sold out=%d %v", got, err)
	}
	if n, err := repo.ReleaseManualStock(9090, 1); err != nil || n != 1 {
		t.Fatalf("release=%d %v", n, err)
	}
	var sku productdomain.ProductSKU
	db.First(&sku, 9090)
	if sku.ManualStockTotal != 0 || sku.ManualStockLocked != 1 || sku.ManualStockSold != 3 {
		t.Fatalf("bad VIP counters %+v", sku)
	}
	if n, err := repo.ReserveManualStock(9090, 1); err != nil || n != 0 {
		t.Fatalf("empty reserve=%d %v", n, err)
	}
	if readGmailSKU(t, db).ManualStockTotal != 8 {
		t.Fatal("VIP reservation changed aged inventory")
	}
}

func TestGmailVIPSameIDRequiresNewDeliveryBinding(t *testing.T) {
	store, db, _ := gmailStockFixture(t)
	b := addGmailVIPStockFixture(t, db)
	at := time.Now().UTC().Add(-time.Second)
	version := gmailConnectionVersion(db)
	if _, err := store.PublishGmailStock(b, 8, "1.87", at, version); err != nil {
		t.Fatal(err)
	}
	for _, activated := range []time.Time{b.CreatedAt.Add(-time.Second), at.Add(100 * time.Millisecond)} {
		if err := db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=4").Update("created_at", activated).Error; err != nil {
			t.Fatal(err)
		}
		if activated.Before(b.CreatedAt) {
			if _, err := store.GetGmailStockBinding(9053); err != mappingcontract.ErrReadOnlyBindingInvalid {
				t.Fatalf("phone-link binding admitted for 2FA stock: %v", err)
			}
			quote := b
			quote.QuotedAt = time.Now().UTC()
			if err := store.StoreReadOnlyQuote(&quote); err != mappingcontract.ErrReadOnlyBindingInvalid {
				t.Fatalf("phone-link binding refreshed: %v", err)
			}
		}
		if _, err := store.PublishGmailStock(b, 99, "1.87", at.Add(time.Millisecond), version); err != mappingcontract.ErrReadOnlyBindingConflict {
			t.Fatalf("stale pre-activation quote published: %v", err)
		}
		if n, err := productstore.NewSKUStore(db).ReserveManualStock(9090, 1); err != nil || n != 0 {
			t.Fatalf("reserved using pre-activation quote: %d %v", n, err)
		}
	}
}

func TestGmailVIPTransactionRejectsDriftAfterHTTP(t *testing.T) {
	for _, kind := range []string{"old-native", "wrong-sku", "price-cap", "expired", "future", "connection-rotation", "disabled-product", "wrong-slug", "extra-sku", "ordinary-mapping"} {
		t.Run(kind, func(t *testing.T) {
			store, db, _ := gmailStockFixture(t)
			b := addGmailVIPStockFixture(t, db)
			at := time.Now().UTC().Add(-time.Second)
			if _, err := store.PublishGmailStock(b, 5, "1.87", at, gmailConnectionVersion(db)); err != nil {
				t.Fatal(err)
			}
			var err error
			switch kind {
			case "old-native":
				err = db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=4").Update("upstream_sku_code", productdomain.GmailSupplierProductID).Error
			case "wrong-sku":
				err = db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=4").Update("local_sku_id", 91).Error
			case "price-cap":
				err = db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=4").Update("upstream_price", "1.87000001").Error
			case "expired":
				err = db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=4").Update("quoted_at", at.Add(-time.Hour)).Error
			case "future":
				err = db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=4").Update("quoted_at", at.Add(time.Hour)).Error
			case "connection-rotation":
				err = db.Model(&siteconnectiondomain.Connection{}).Where("id=4").Update("api_secret", "rotated").Error
			case "disabled-product":
				err = db.Model(&productdomain.Product{}).Where("id=9053").Update("is_active", false).Error
			case "wrong-slug":
				err = db.Model(&productdomain.Product{}).Where("id=9053").Update("slug", "another-product").Error
			case "extra-sku":
				err = db.Create(&productdomain.ProductSKU{ID: 91, ProductID: 9053, SKUCode: "extra", IsActive: true}).Error
			case "ordinary-mapping":
				err = db.Create(&mappingdomain.Mapping{ConnectionID: 4, LocalProductID: 9053, UpstreamProductID: 4, IsActive: true}).Error
			}
			if err != nil {
				t.Fatal(err)
			}
			if n, err := productstore.NewSKUStore(db).ReserveManualStock(9090, 1); err != nil || n != 0 {
				t.Fatalf("drift authorized reservation %d %v", n, err)
			}
		})
	}
}

func TestGmailVIPPublishingRejectsCrossedBindingAndConnectionVersion(t *testing.T) {
	store, db, _ := gmailStockFixture(t)
	vip := addGmailVIPStockFixture(t, db)
	bad := vip
	bad.LocalSKUID = 86
	if _, err := store.PublishGmailStock(bad, 9, "1.87", time.Now(), gmailConnectionVersion(db)); err == nil {
		t.Fatal("crossed SKU accepted")
	}
	version := gmailConnectionVersion(db)
	if err := db.Model(&siteconnectiondomain.Connection{}).Where("id=4").Update("api_secret", "rotated").Error; err != nil {
		t.Fatal(err)
	}
	if got, err := store.PublishGmailStock(vip, 9, "1.87", time.Now(), version); err != nil || got != 0 {
		t.Fatalf("connection race=%d %v", got, err)
	}
	if readGmailSKU(t, db).ManualStockTotal != 8 {
		t.Fatal("VIP failed publication modified aged inventory")
	}
}

func TestGmailReservationRequiresCanonicalSupplierPrice(t *testing.T) {
	for _, productID := range []uint{51, 9053, 41} {
		for _, price := range []string{"1.43garbage", "1.43\x00garbage", "1e0oops", "1e0", "01.2", "1.20", ".5", "1.", "1..2", "-1", "NaN", "", "0", "0.0", "1.430000000000000000001", "1.490000000000000000001", "0.000000001"} {
			t.Run(fmt.Sprintf("%d/%s", productID, price), func(t *testing.T) {
				store, db, b := gmailStockFixture(t)
				if productID == 9053 {
					b = addGmailVIPStockFixture(t, db)
				} else if productID == 41 {
					b = addPlusStockFixture(t, db)
				}
				at := time.Now().UTC().Add(-time.Second)
				if _, err := store.PublishGmailStock(b, 5, b.UpstreamPrice, at, gmailConnectionVersion(db)); err != nil {
					t.Fatal(err)
				}
				if err := db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=?", b.ID).Update("upstream_price", price).Error; err != nil {
					t.Fatal(err)
				}
				if n, err := productstore.NewSKUStore(db).ReserveManualStock(b.LocalSKUID, 1); err != nil || n != 0 {
					t.Fatalf("malformed price %q authorized: %d %v", price, n, err)
				}
			})
		}
	}
	for _, price := range []string{"0.00000001", "0.01", "1", "1.49", "1.501", "1.42999999", "1.43", "1.86999999", "1.87"} {
		t.Run("canonical/"+price, func(t *testing.T) {
			store, db, _ := gmailStockFixture(t)
			b := addGmailVIPStockFixture(t, db)
			if _, err := store.PublishGmailStock(b, 5, price, time.Now().UTC().Add(-time.Second), gmailConnectionVersion(db)); err != nil {
				t.Fatal(err)
			}
			if n, err := productstore.NewSKUStore(db).ReserveManualStock(9090, 1); err != nil || n != 1 {
				t.Fatalf("canonical price %q rejected: %d %v", price, n, err)
			}
		})
	}
}

func TestGmailInactivePinsKeepLocalZeroUntilFreshReactivatedQuote(t *testing.T) {
	for _, productID := range []uint{51, 9053, 41} {
		for _, disabled := range []string{"product", "sku", "both"} {
			t.Run(fmt.Sprintf("%d/%s", productID, disabled), func(t *testing.T) {
				store, db, b := gmailStockFixture(t)
				if productID == 9053 {
					b = addGmailVIPStockFixture(t, db)
				} else if productID == 41 {
					b = addPlusStockFixture(t, db)
				}
				if err := db.Model(&productdomain.ProductSKU{}).Where("id=?", b.LocalSKUID).Update("manual_stock_locked", 2).Error; err != nil {
					t.Fatal(err)
				}
				var beforeSKU productdomain.ProductSKU
				var beforeProduct productdomain.Product
				db.First(&beforeSKU, b.LocalSKUID)
				db.First(&beforeProduct, b.LocalProductID)
				if disabled != "sku" {
					if err := db.Model(&productdomain.Product{}).Where("id=?", b.LocalProductID).Update("is_active", false).Error; err != nil {
						t.Fatal(err)
					}
				}
				if disabled != "product" {
					if err := db.Model(&productdomain.ProductSKU{}).Where("id=?", b.LocalSKUID).Update("is_active", false).Error; err != nil {
						t.Fatal(err)
					}
				}
				at := time.Now().UTC().Add(-time.Second)
				for _, stamp := range []time.Time{at, at.Add(time.Millisecond), at.Add(-time.Millisecond)} {
					if got, err := store.PublishGmailStock(b, 10, b.UpstreamPrice, stamp, gmailConnectionVersion(db)); err != nil || got != 0 {
						t.Fatalf("inactive stock=%d %v", got, err)
					}
				}
				var sku productdomain.ProductSKU
				var product productdomain.Product
				var quote mappingdomain.ReadOnlyBinding
				db.First(&sku, b.LocalSKUID)
				db.First(&product, b.LocalProductID)
				db.First(&quote, b.ID)
				if sku.ManualStockTotal != 0 || product.ManualStockTotal != 0 || quote.UpstreamStock != 10 {
					t.Fatalf("supplier/local quote mixed: supplier=%d sku=%d product=%d", quote.UpstreamStock, sku.ManualStockTotal, product.ManualStockTotal)
				}
				if sku.IsActive != (disabled == "product") || product.IsActive != (disabled == "sku") || sku.ManualStockLocked != 2 || sku.ManualStockSold != beforeSKU.ManualStockSold || product.ManualStockLocked != beforeProduct.ManualStockLocked || product.ManualStockSold != beforeProduct.ManualStockSold {
					t.Fatal("admin state or accounting counters changed")
				}
				for _, target := range []struct {
					model any
					id    uint
				}{{&productdomain.Product{}, b.LocalProductID}, {&productdomain.ProductSKU{}, b.LocalSKUID}} {
					if err := db.Model(target.model).Where("id=?", target.id).Update("is_active", true).Error; err != nil {
						t.Fatal(err)
					}
				}
				// Merely reactivating or receiving an older response cannot restore supply.
				if got, err := store.PublishGmailStock(b, 99, b.UpstreamPrice, at, gmailConnectionVersion(db)); err != nil || got != 0 {
					t.Fatalf("stale reactivation=%d %v", got, err)
				}
				if got, err := store.PublishGmailStock(b, 10, b.UpstreamPrice, at.Add(2*time.Millisecond), gmailConnectionVersion(db)); err != nil || got != 8 {
					t.Fatalf("fresh reactivation=%d %v", got, err)
				}
				db.First(&sku, b.LocalSKUID)
				db.First(&product, b.LocalProductID)
				if sku.ManualStockTotal != 8 || product.ManualStockTotal != 8 || sku.ManualStockLocked != 2 || sku.ManualStockSold != beforeSKU.ManualStockSold || !sku.IsActive || !product.IsActive {
					t.Fatal("fresh restore changed ownership counters")
				}
			})
		}
	}
}

func addPlusStockFixture(t *testing.T, db *gorm.DB) mappingdomain.ReadOnlyBinding {
	t.Helper()
	p := productdomain.Product{ID: 41, CategoryID: 1, Slug: "gpt-plus-account-preorder", TitleJSON: jsonmap.JSON{"en-US": "Plus"}, FulfillmentType: "manual", IsActive: true, ManualStockTotal: 6, ManualStockSold: 5}
	sku := productdomain.ProductSKU{ID: 74, ProductID: 41, SKUCode: "gpt-plus-account-preorder-1m", IsActive: true, ManualStockTotal: 1, ManualStockSold: 5}
	b := mappingdomain.ReadOnlyBinding{ID: 3, ConnectionID: 4, LocalProductID: 41, LocalSKUID: 74, UpstreamProductID: 2, UpstreamSKUCode: productdomain.PlusSupplierProductID, Currency: "USD", UpstreamPrice: "3.66", UpstreamStock: 100, QuotedAt: time.Now().Add(-time.Hour), CreatedAt: time.Now().Add(-30 * time.Minute)}
	for _, row := range []any{&p, &sku, &b} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return b
}

func TestPlusSyncCountsHistoricalDebtButNotDeliveredOrSoldAgain(t *testing.T) {
	store, db, _ := gmailStockFixture(t)
	b := addPlusStockFixture(t, db)
	at := time.Now().UTC().Add(-time.Second)
	// A paid order predates the new supplier activation. The second order was delivered,
	// even though its old procurement claim remains preflight_rejected.
	for _, q := range []string{
		"CREATE TABLE backup_procurement_claims (id INTEGER PRIMARY KEY, local_order_id INTEGER, state TEXT)",
		"INSERT INTO backup_procurement_claims VALUES(6,81002,'preflight_rejected')",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec("INSERT INTO orders(id,status,updated_at) VALUES(81001,'paid',?),(81002,'delivered',?)", at.Add(-24*time.Hour), at.Add(-time.Hour).In(time.FixedZone("CST", 8*3600))).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO order_items(order_id,product_id,sku_id,quantity) VALUES(81001,41,74,1),(81002,41,74,1)").Error; err != nil {
		t.Fatal(err)
	}
	check := func(want, locked, sold int) {
		t.Helper()
		var sku productdomain.ProductSKU
		var p productdomain.Product
		var binding mappingdomain.ReadOnlyBinding
		for _, read := range []struct {
			row any
			id  uint
		}{{&sku, 74}, {&p, 41}, {&binding, 3}} {
			if err := db.First(read.row, read.id).Error; err != nil {
				t.Fatal(err)
			}
		}
		if sku.ManualStockTotal != want || sku.ManualStockLocked != locked || sku.ManualStockSold != sold || !binding.CreatedAt.Equal(b.CreatedAt) {
			t.Fatalf("counter/boundary drift: stock=%d locked=%d sold=%d", sku.ManualStockTotal, sku.ManualStockLocked, sku.ManualStockSold)
		}
		var statuses []struct {
			ID     int
			Status string
		}
		if err := db.Table("orders").Order("id").Scan(&statuses).Error; err != nil {
			t.Fatal(err)
		}
		if len(statuses) != 2 || statuses[0].ID != 81001 || statuses[0].Status != "paid" || statuses[1].ID != 81002 || statuses[1].Status != "delivered" {
			t.Fatal("historical orders changed")
		}
		var claim struct{ State string }
		if err := db.Table("backup_procurement_claims").Where("id=6").First(&claim).Error; err != nil || claim.State != "preflight_rejected" {
			t.Fatal("historical claim changed")
		}
		if readGmailSKU(t, db).ManualStockTotal != 8 || p.ManualStockSold != 5 {
			t.Fatal("unrelated stock or sold count changed")
		}
	}
	// Sync publishes the canonical decimal.String() representation just below $10.
	if got, err := store.PublishGmailStock(b, 100, "5.28999999", at, gmailConnectionVersion(db)); err != nil || got != 99 {
		t.Fatalf("100 less historical debt=%d %v", got, err)
	}
	check(99, 0, 5)
	var product productdomain.Product
	db.First(&product, 41)
	if product.ManualStockTotal != 99 {
		t.Fatal("product/SKU totals differ after sync")
	}
	repo := productstore.NewSKUStore(db)
	if n, err := repo.ReserveManualStock(74, 1); err != nil || n != 1 {
		t.Fatalf("reserve=%d %v", n, err)
	}
	check(98, 1, 5)
	if got, err := store.PublishGmailStock(b, 100, "3.66", at.Add(-time.Millisecond), gmailConnectionVersion(db)); err != nil || got != 98 {
		t.Fatalf("stale response restored reservation %d %v", got, err)
	}
	if got, err := store.PublishGmailStock(b, 0, "3.66", at.Add(time.Millisecond), gmailConnectionVersion(db)); err != nil || got != 0 {
		t.Fatalf("stop=%d %v", got, err)
	}
	if n, err := repo.ReleaseManualStock(74, 1); err != nil || n != 1 {
		t.Fatalf("cancel=%d %v", n, err)
	}
	check(0, 0, 5)
	if got, err := store.PublishGmailStock(b, 100, "3.66", at.Add(2*time.Millisecond), gmailConnectionVersion(db)); err != nil || got != 99 {
		t.Fatalf("restock=%d %v", got, err)
	}
	check(99, 0, 5)
}

func TestPlusSyncKeepsPaidConsumptionAndInFlightDeliveryConservative(t *testing.T) {
	store, db, _ := gmailStockFixture(t)
	b := addPlusStockFixture(t, db)
	at := time.Now().UTC().Add(-time.Second)
	if err := db.Exec("INSERT INTO orders(id,status,updated_at) VALUES(81001,'paid',?),(999,'delivered',?),(998,'delivered',?)", at.Add(-time.Hour), at.Add(time.Millisecond), at.Add(-time.Hour).In(time.FixedZone("CST", 8*3600))).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO order_items(order_id,product_id,sku_id,quantity) VALUES(81001,41,74,1),(999,41,74,1),(998,41,74,50)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&productdomain.ProductSKU{}).Where("id=74").Update("manual_stock_locked", 2).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := store.PublishGmailStock(b, 100, "3.66", at, gmailConnectionVersion(db)); err != nil || got != 96 {
		t.Fatalf("owed+locked+recent=%d %v", got, err)
	}
	// Payment moves one already reserved unit into sold without decrementing stock twice.
	if n, err := productstore.NewSKUStore(db).ConsumeManualStock(74, 1); err != nil || n != 1 {
		t.Fatalf("consume=%d %v", n, err)
	}
	var sku productdomain.ProductSKU
	db.First(&sku, 74)
	if sku.ManualStockTotal != 96 || sku.ManualStockLocked != 1 || sku.ManualStockSold != 6 {
		t.Fatal("payment accounting changed")
	}
	if err := db.Exec("INSERT INTO orders(id,status,updated_at) VALUES(1000,'paid',?)", at.Add(time.Millisecond)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO order_items(order_id,product_id,sku_id,quantity) VALUES(1000,41,74,1)").Error; err != nil {
		t.Fatal(err)
	}
	if got, err := store.PublishGmailStock(b, 100, "3.66", at.Add(time.Microsecond), gmailConnectionVersion(db)); err != nil || got != 96 {
		t.Fatalf("paid debt replaced lock incorrectly=%d %v", got, err)
	}
}

func TestPlusTransactionRejectsDriftAfterHTTP(t *testing.T) {
	for _, kind := range []string{"old-native", "previous-vip-native", "previous-vip-stable", "wrong-sku", "price-cap", "expired", "future", "connection-rotation", "disabled-product", "wrong-slug", "extra-sku", "ordinary-mapping"} {
		t.Run(kind, func(t *testing.T) {
			store, db, _ := gmailStockFixture(t)
			b := addPlusStockFixture(t, db)
			at := time.Now().UTC().Add(-time.Second)
			if _, err := store.PublishGmailStock(b, 5, "3.66", at, gmailConnectionVersion(db)); err != nil {
				t.Fatal(err)
			}
			var err error
			switch kind {
			case "old-native":
				err = db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=3").Update("upstream_sku_code", "fixture-plus-vip").Error
			case "previous-vip-native":
				err = db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=3").Update("upstream_sku_code", "fixture-plus-legacy").Error
			case "previous-vip-stable":
				err = db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=3").Update("upstream_product_id", 5).Error
			case "wrong-sku":
				err = db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=3").Update("local_sku_id", 91).Error
			case "price-cap":
				err = db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=3").Update("upstream_price", "10").Error
			case "expired":
				err = db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=3").Update("quoted_at", at.Add(-time.Hour)).Error
			case "future":
				err = db.Model(&mappingdomain.ReadOnlyBinding{}).Where("id=3").Update("quoted_at", at.Add(time.Hour)).Error
			case "connection-rotation":
				err = db.Model(&siteconnectiondomain.Connection{}).Where("id=4").Update("api_secret", "rotated").Error
			case "disabled-product":
				err = db.Model(&productdomain.Product{}).Where("id=41").Update("is_active", false).Error
			case "wrong-slug":
				err = db.Model(&productdomain.Product{}).Where("id=41").Update("slug", "another-product").Error
			case "extra-sku":
				err = db.Create(&productdomain.ProductSKU{ID: 91, ProductID: 41, SKUCode: "extra", IsActive: true}).Error
			case "ordinary-mapping":
				err = db.Create(&mappingdomain.Mapping{ConnectionID: 4, LocalProductID: 41, UpstreamProductID: 2, IsActive: true}).Error
			}
			if err != nil {
				t.Fatal(err)
			}
			if n, err := productstore.NewSKUStore(db).ReserveManualStock(74, 1); err != nil || n != 0 {
				t.Fatalf("drift authorized reservation %d %v", n, err)
			}
		})
	}
}
