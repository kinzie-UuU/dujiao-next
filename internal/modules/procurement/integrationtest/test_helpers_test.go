package procurement_test

import (
	"fmt"
	"testing"
	"time"

	fulfillmentdomain "uuuaigc.com/api/internal/modules/fulfillment/domain"
	orderdomain "uuuaigc.com/api/internal/modules/order/domain"
	ordergormstore "uuuaigc.com/api/internal/modules/order/infrastructure/gormstore"

	mappingdomain "uuuaigc.com/api/internal/modules/catalog/mapping/domain"

	siteconnectiondomain "uuuaigc.com/api/internal/modules/siteconnection/domain"

	"uuuaigc.com/api/internal/config"
	mappinggormstore "uuuaigc.com/api/internal/modules/catalog/mapping/infrastructure/gormstore"
	procurementapp "uuuaigc.com/api/internal/modules/procurement/application"
	backupstate "uuuaigc.com/api/internal/modules/procurement/backupstate"
	procurementcontract "uuuaigc.com/api/internal/modules/procurement/contract"
	procurementdomain "uuuaigc.com/api/internal/modules/procurement/domain"
	procurementgormstore "uuuaigc.com/api/internal/modules/procurement/infrastructure/gormstore"
	procurementmapping "uuuaigc.com/api/internal/modules/procurement/infrastructure/mappingreader"
	procurementorder "uuuaigc.com/api/internal/modules/procurement/infrastructure/orderreader"
	procurementupstream "uuuaigc.com/api/internal/modules/procurement/infrastructure/upstreamgateway"
	siteconnectionapp "uuuaigc.com/api/internal/modules/siteconnection/application"
	siteconnectiongormstore "uuuaigc.com/api/internal/modules/siteconnection/infrastructure/gormstore"
	"uuuaigc.com/api/internal/platform/database/gormdb"
	"uuuaigc.com/api/internal/shared/jsonmap"
	"uuuaigc.com/api/internal/shared/money"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type ListFilter = procurementcontract.ListFilter
type ProcurementOrder = procurementdomain.Order

var (
	ErrExists = procurementcontract.ErrExists
)

func newTestSiteConnectionService(db *gorm.DB, secretKey, uploadsDir string) *siteconnectionapp.Service {
	return siteconnectionapp.NewService(siteconnectiongormstore.New(db), secretKey, uploadsDir)
}

func setupProcurementTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:procurement_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&orderdomain.OrderRefundRecord{},
		&fulfillmentdomain.Fulfillment{},
		&procurementdomain.Order{},
		&backupstate.Claim{},
		&siteconnectiondomain.Connection{},
		&mappingdomain.Mapping{},
		&mappingdomain.SKUMapping{},
	); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	gormdb.DB = db
	return db
}

func createProcTestOrder(t *testing.T, db *gorm.DB, orderNo, status, fulfillmentType string) *orderdomain.Order {
	t.Helper()
	order := &orderdomain.Order{
		DeliveryVersion: 1,
		OrderNo:         orderNo,
		UserID:          1,
		Status:          status,
		Currency:        "CNY",
		OriginalAmount:  money.FromDecimal(decimal.NewFromInt(100)),
		TotalAmount:     money.FromDecimal(decimal.NewFromInt(100)),
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}
	item := &orderdomain.OrderItem{
		OrderID:         order.ID,
		ProductID:       1,
		SKUID:           1,
		Quantity:        1,
		FulfillmentType: fulfillmentType,
		TitleJSON:       jsonmap.JSON{"zh-CN": "Test Product"},
		UnitPrice:       money.FromDecimal(decimal.NewFromInt(100)),
		TotalPrice:      money.FromDecimal(decimal.NewFromInt(100)),
	}
	if err := db.Create(item).Error; err != nil {
		t.Fatalf("create order item failed: %v", err)
	}
	var loaded orderdomain.Order
	if err := db.Preload("Items").First(&loaded, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	return &loaded
}

func createTestProcurementOrder(t *testing.T, db *gorm.DB, connID, localOrderID uint, localOrderNo, status string) *ProcurementOrder {
	t.Helper()
	order := &ProcurementOrder{
		SubmissionVersion: 1,
		ConnectionID:      connID,
		LocalOrderID:      localOrderID,
		LocalOrderNo:      localOrderNo,
		Status:            status,
		LocalSellAmount:   money.FromDecimal(decimal.NewFromInt(100)),
		Currency:          "CNY",
		TraceID:           "test-trace-id",
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create procurement order failed: %v", err)
	}
	return order
}

func newTestProcurementService(db *gorm.DB, connections *siteconnectionapp.Service) *procurementapp.Service {
	return newTestProcurementServiceWithQueue(db, connections, nil)
}

func newTestProcurementServiceWithQueue(db *gorm.DB, connections *siteconnectionapp.Service, queue procurementcontract.Enqueuer) *procurementapp.Service {
	orders := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	return procurementapp.NewService(procurementapp.Options{
		Queue:           queue,
		Repository:      procurementgormstore.New(db),
		Orders:          procurementorder.New(orders),
		ProductMappings: procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
		SKUMappings:     procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
		Connections:     procurementupstream.New(connections),
		OrderLifecycle:  procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
	})
}
