package application

import (
	"errors"
	"fmt"
	"github.com/dujiao-next/internal/constants"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	promotiondomain "github.com/dujiao-next/internal/modules/promotion/domain"
	promotiongormstore "github.com/dujiao-next/internal/modules/promotion/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"testing"
	"time"
)

type gmailOrderStockEnsurer struct {
	db    *gorm.DB
	fail  bool
	calls int
}

func (g *gmailOrderStockEnsurer) EnsureUpstreamStockForOrder(skuID uint, quantity int) error {
	g.calls++
	if g.fail {
		return errors.New("supplier unavailable")
	}
	// This database write succeeds with a single connection only when the
	// preflight is outside the order transaction; it also emulates restocking.
	return g.db.Model(&productdomain.ProductSKU{}).Where("id = ?", skuID).Update("manual_stock_total", quantity).Error
}
func TestGmailManualOrderChecksLiveStockBeforeAccepting(t *testing.T) {
	for _, productID := range []uint{productdomain.GmailProductID, productdomain.GmailVIPProductID, productdomain.PlusProductID} {
		policy, _ := productdomain.GmailStockPolicyForProduct(productID)
		for _, fail := range []bool{true, false} {
			t.Run(fmt.Sprintf("%d-%v", productID, fail), func(t *testing.T) {
				db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:gmail_order_%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
				if err != nil {
					t.Fatal(err)
				}
				sqlDB, _ := db.DB()
				sqlDB.SetMaxOpenConns(1)
				if err := db.AutoMigrate(&categorydomain.Category{}, &productdomain.Product{}, &productdomain.ProductSKU{}, &promotiondomain.Promotion{}); err != nil {
					t.Fatal(err)
				}
				category := categorydomain.Category{Slug: "gmail-test", NameJSON: jsonmap.JSON{"en-US": "test"}}
				if err := db.Create(&category).Error; err != nil {
					t.Fatal(err)
				}
				p := productdomain.Product{ID: policy.ProductID, CategoryID: category.ID, Slug: policy.Slug, TitleJSON: jsonmap.JSON{"en-US": "Gmail"}, PriceAmount: money.FromDecimal(decimal.NewFromInt(38)), PurchaseType: constants.ProductPurchaseMember, FulfillmentType: constants.FulfillmentTypeManual, IsActive: true}
				sku := productdomain.ProductSKU{ID: policy.SKUID, ProductID: policy.ProductID, SKUCode: productdomain.DefaultSKUCode, PriceAmount: p.PriceAmount, IsActive: true, ManualStockTotal: 0}
				if err := db.Create(&p).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Create(&sku).Error; err != nil {
					t.Fatal(err)
				}
				ensurer := &gmailOrderStockEnsurer{db: db, fail: fail}
				svc := NewOrderService(OrderServiceOptions{ProductStore: productgormstore.NewProductStore(db), ProductSKUStore: productgormstore.NewSKUStore(db), PromotionRepo: promotiongormstore.New(db), ProductMappingService: ensurer, ExpireMinutes: 15})
				_, err = svc.buildOrderResult(orderCreateParams{UserID: 1, Items: []CreateOrderItem{{ProductID: policy.ProductID, SKUID: policy.SKUID, Quantity: 1}}})
				if ensurer.calls != 1 {
					t.Fatalf("live reads=%d", ensurer.calls)
				}
				if fail && !errors.Is(err, ErrManualStockInsufficient) {
					t.Fatalf("unavailable err=%v", err)
				}
				if !fail && err != nil {
					t.Fatalf("restock not usable: %v", err)
				}
			})
		}
	}
}
