package application_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	. "github.com/dujiao-next/internal/modules/fulfillment/application"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	fulfillmentgormstore "github.com/dujiao-next/internal/modules/fulfillment/infrastructure/gormstore"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	"github.com/dujiao-next/internal/modules/procurement/backupstate"

	"github.com/dujiao-next/internal/constants"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func setupFulfillmentServiceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:fulfillment_service_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&backupstate.Claim{},
		&cardsecretdomain.Secret{},
		&cardsecretdomain.Batch{},
	); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	gormdb.DB = db
	return db
}

func TestCreateAutoFulfillmentRespectsSKUBoundary(t *testing.T) {
	db := setupFulfillmentServiceTestDB(t)
	now := time.Now()

	order := &orderdomain.Order{
		OrderNo:                 "FULFILL-SKU-001",
		DeliveryVersion:         1,
		UserID:                  1,
		Status:                  constants.OrderStatusPaid,
		Currency:                "CNY",
		OriginalAmount:          money.FromDecimal(decimal.NewFromInt(10)),
		DiscountAmount:          money.FromDecimal(decimal.Zero),
		PromotionDiscountAmount: money.FromDecimal(decimal.Zero),
		TotalAmount:             money.FromDecimal(decimal.NewFromInt(10)),
		WalletPaidAmount:        money.FromDecimal(decimal.Zero),
		OnlinePaidAmount:        money.FromDecimal(decimal.NewFromInt(10)),
		RefundedAmount:          money.FromDecimal(decimal.Zero),
		CreatedAt:               now,
		UpdatedAt:               now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}

	orderItem := &orderdomain.OrderItem{
		OrderID:         order.ID,
		ProductID:       100,
		SKUID:           1001,
		TitleJSON:       jsonmap.JSON{"zh-CN": "测试商品"},
		UnitPrice:       money.FromDecimal(decimal.NewFromInt(10)),
		Quantity:        1,
		TotalPrice:      money.FromDecimal(decimal.NewFromInt(10)),
		FulfillmentType: constants.FulfillmentTypeAuto,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(orderItem).Error; err != nil {
		t.Fatalf("create order item failed: %v", err)
	}

	secretTarget := &cardsecretdomain.Secret{
		ProductID: 100,
		SKUID:     1001,
		Secret:    "SECRET-SKU-1001",
		Status:    cardsecretdomain.StatusAvailable,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(secretTarget).Error; err != nil {
		t.Fatalf("create target secret failed: %v", err)
	}
	secretOther := &cardsecretdomain.Secret{
		ProductID: 100,
		SKUID:     1002,
		Secret:    "SECRET-SKU-1002",
		Status:    cardsecretdomain.StatusAvailable,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(secretOther).Error; err != nil {
		t.Fatalf("create other secret failed: %v", err)
	}

	svc := New(Options{
		OrderStore:       ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
		FulfillmentStore: fulfillmentgormstore.New(db),
	})

	result, err := svc.CreateAuto(order.ID)
	if err != nil {
		t.Fatalf("create auto fulfillment failed: %v", err)
	}
	if result == nil {
		t.Fatalf("fulfillment should not be nil")
	}
	if !strings.Contains(result.Payload, "SECRET-SKU-1001") {
		t.Fatalf("payload should contain target sku secret, got: %s", result.Payload)
	}
	if strings.Contains(result.Payload, "SECRET-SKU-1002") {
		t.Fatalf("payload should not contain other sku secret, got: %s", result.Payload)
	}

	var targetAfter cardsecretdomain.Secret
	if err := db.First(&targetAfter, secretTarget.ID).Error; err != nil {
		t.Fatalf("query target secret failed: %v", err)
	}
	if targetAfter.Status != cardsecretdomain.StatusUsed {
		t.Fatalf("target secret status want used got %s", targetAfter.Status)
	}

	var otherAfter cardsecretdomain.Secret
	if err := db.First(&otherAfter, secretOther.ID).Error; err != nil {
		t.Fatalf("query other secret failed: %v", err)
	}
	if otherAfter.Status != cardsecretdomain.StatusAvailable {
		t.Fatalf("other secret status should stay available got %s", otherAfter.Status)
	}

	var orderAfter orderdomain.Order
	if err := db.First(&orderAfter, order.ID).Error; err != nil {
		t.Fatalf("query order failed: %v", err)
	}
	if orderAfter.Status != constants.OrderStatusCompleted {
		t.Fatalf("order status want completed got %s", orderAfter.Status)
	}
}

func TestAutoDeliveryNewOrdersAndInventory(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		parentVersion, childVersion uint
		want                        error
	}{
		{"normal", 1, 1, nil},
		{"legacy", 0, 0, ErrOrderStatusInvalid},
		{"legacy parent", 0, 1, ErrOrderStatusInvalid},
		{"legacy child", 1, 0, ErrOrderStatusInvalid},
		{"closed parent", 1, 1, ErrOrderStatusInvalid},
		{"multiple copies", 1, 1, ErrCardSecretInsufficient},
		{"used in previous batch", 1, 1, ErrCardSecretInsufficient},
		{"deleted used in previous batch", 1, 1, ErrCardSecretInsufficient},
		{"older reserved copy", 1, 1, ErrCardSecretInsufficient},
		{"missing", 1, 1, ErrCardSecretInsufficient},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupFulfillmentServiceTestDB(t)
			sqlDB, _ := db.DB()
			defer sqlDB.Close()
			create := func(value any) {
				t.Helper()
				if err := db.Create(value).Error; err != nil {
					t.Fatal(err)
				}
			}
			parent := orderdomain.Order{OrderNo: "TEST-PARENT", DeliveryVersion: tc.parentVersion, Status: constants.OrderStatusPaid, Currency: "CNY"}
			if tc.name == "closed parent" {
				parent.Status = constants.OrderStatusDelivered
			}
			create(&parent)
			order := orderdomain.Order{OrderNo: "TEST-CHILD", ParentID: &parent.ID, DeliveryVersion: tc.childVersion, Status: constants.OrderStatusPaid, Currency: "CNY"}
			create(&order)
			create(&orderdomain.OrderItem{OrderID: order.ID, ProductID: 8, SKUID: 9, TitleJSON: jsonmap.JSON{"en": "sample"}, Quantity: 3, FulfillmentType: constants.FulfillmentTypeAuto})
			prev, batch, other := uint(1), uint(2), uint(500)
			now := time.Now()
			if strings.Contains(tc.name, "previous batch") || tc.name == "older reserved copy" {
				// The conflicting card may not be in the first page of historical stock.
				filler := make([]cardsecretdomain.Secret, 200)
				for i := range filler {
					filler[i] = cardsecretdomain.Secret{ProductID: 8, SKUID: 9, Secret: fmt.Sprintf("fixture-old-%d", i), Status: cardsecretdomain.StatusUsed, OrderID: &other}
				}
				create(&filler)
				old := cardsecretdomain.Secret{ProductID: 8, SKUID: 9, BatchID: &prev, Secret: " fixture-1 ", Status: cardsecretdomain.StatusUsed, OrderID: &other, UsedAt: &now}
				if tc.name == "older reserved copy" {
					old.Status = cardsecretdomain.StatusReserved
					old.UsedAt = nil
				}
				if strings.HasPrefix(tc.name, "deleted") {
					old.DeletedAt = &now
				}
				create(&old)
			}
			for i := 0; i < 3; i++ {
				card := cardsecretdomain.Secret{ProductID: 8, SKUID: 9, BatchID: &batch, Secret: fmt.Sprintf("fixture-%d", i), Status: cardsecretdomain.StatusAvailable}
				if i == 0 {
					card.OrderID = &order.ID
					card.Status = cardsecretdomain.StatusReserved
				}
				if tc.name == "multiple copies" && i == 2 {
					card.Secret = "fixture-0"
				}
				if tc.name == "missing" && i == 2 {
					continue
				}
				create(&card)
			}
			svc := New(Options{OrderStore: ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes"), FulfillmentStore: fulfillmentgormstore.New(db)})
			result, err := svc.CreateAuto(order.ID)
			if err != tc.want {
				t.Fatalf("wrong result %v", err)
			}
			var delivered, used int64
			if tc.want == nil {
				delivered, used = 1, 3
				if result == nil || result.Payload != "fixture-0\nfixture-1\nfixture-2" {
					t.Fatal("unexpected delivery")
				}
				if _, err := svc.CreateAuto(order.ID); err != ErrOrderStatusInvalid {
					t.Fatalf("replay: %v", err)
				}
			} else if result != nil {
				t.Fatal("unexpected delivery")
			}
			var n int64
			if err := db.Model(&fulfillmentdomain.Fulfillment{}).Where("order_id=?", order.ID).Count(&n).Error; err != nil || n != delivered {
				t.Fatalf("fulfillments=%d err=%v", n, err)
			}
			if err := db.Model(&cardsecretdomain.Secret{}).Where("order_id=? AND status=?", order.ID, cardsecretdomain.StatusUsed).Count(&n).Error; err != nil || n != used {
				t.Fatalf("used=%d err=%v", n, err)
			}
		})
	}
}
