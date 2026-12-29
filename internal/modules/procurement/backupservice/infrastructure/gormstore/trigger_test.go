package gormstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/dujiao-next/internal/constants"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	"github.com/dujiao-next/internal/modules/procurement/backupservice"
	claimstore "github.com/dujiao-next/internal/modules/procurement/backupstate/infrastructure/gormstore"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"testing"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	backupstate "github.com/dujiao-next/internal/modules/procurement/backupstate"
	"github.com/dujiao-next/internal/queue"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type enqueueStub struct {
	payloads []queue.BackupProcurementSubmitPayload
	err      error
}

func (s *enqueueStub) EnqueueBackupProcurementSubmit(payload queue.BackupProcurementSubmitPayload) error {
	s.payloads = append(s.payloads, payload)
	return s.err
}

func triggerDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:paid_trigger_%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&orderdomain.Order{}, &orderdomain.OrderItem{}, &backupstate.Claim{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPaidTriggerIgnoresUnpinnedOrders(t *testing.T) {
	db := triggerDB(t)
	order := orderdomain.Order{DeliveryVersion: 1, OrderNo: "other", Status: "paid", Currency: "CNY"}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&orderdomain.OrderItem{OrderID: order.ID, ProductID: 1, SKUID: 2, Quantity: 1, FulfillmentType: "manual", TitleJSON: map[string]interface{}{"zh-CN": "x"}}).Error; err != nil {
		t.Fatal(err)
	}
	stub := &enqueueStub{}
	if err := (&PaidTrigger{DB: db, Queue: stub}).OnOrderPaid(order.ID); err != nil {
		t.Fatal(err)
	}
	if len(stub.payloads) != 0 {
		t.Fatalf("unexpected enqueue: %+v", stub.payloads)
	}
}

func assertHistoricalClaimBlocked(t *testing.T, db *gorm.DB, queue *enqueueStub, orderID, claimID uint) {
	t.Helper()
	for _, oldParent := range []bool{false, true} {
		tx := db.Begin()
		row := tx.Table("orders").Where("id = ?", orderID)
		if oldParent {
			root := orderdomain.Order{OrderNo: "legacy-parent", Status: "paid", Currency: "CNY"}
			if err := tx.Create(&root).Error; err != nil {
				t.Fatal(err)
			}
			if err := row.Update("parent_id", root.ID).Error; err != nil {
				t.Fatal(err)
			}
		} else if err := row.Update("delivery_version", 0).Error; err != nil {
			t.Fatal(err)
		}
		before := len(queue.payloads)
		if err := (&PaidTrigger{DB: tx, Queue: queue}).OnOrderPaid(orderID); err != nil || len(queue.payloads) != before {
			t.Fatal("historical claim enqueued")
		}
		if _, started, err := claimstore.BeginBound(context.Background(), tx, claimID, func(string) (string, error) {
			t.Fatal("historical claim decrypted")
			return "", nil
		}, StructuralPolicy, time.Now()); err == nil || started {
			t.Fatal("historical claim started")
		}
		worker := backupservice.Worker{Store: &ReceiptStore{DB: tx}}
		if err := worker.Run(context.Background(), claimID); !errors.Is(err, backupservice.ErrDenied) {
			t.Fatal("historical claim resumed")
		}
		if err := tx.Model(&backupstate.Claim{}).Where("id = ?", claimID).Update("state", backupstate.Submitted).Error; err != nil {
			t.Fatal(err)
		}
		if err := worker.Run(context.Background(), claimID); !errors.Is(err, backupservice.ErrDenied) {
			t.Fatal("historical submitted claim resumed")
		}
		if err := tx.Rollback().Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestPaidGmailUsesDistinctSnapshotAndBlocksOldPlus(t *testing.T) {
	db := triggerDB(t)
	if err := db.AutoMigrate(&mappingdomain.ReadOnlyBinding{}, &siteconnectiondomain.Connection{}, &fulfillmentdomain.Fulfillment{}, &procurementdomain.Order{}, &backupstate.Gate{}); err != nil {
		t.Fatal(err)
	}
	order := orderdomain.Order{DeliveryVersion: 1, OrderNo: "gmail-paid", Status: "paid", Currency: "CNY"}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	rows := []any{
		&orderdomain.OrderItem{OrderID: order.ID, ProductID: 51, SKUID: 86, Quantity: 1, FulfillmentType: "manual", TitleJSON: map[string]interface{}{"zh-CN": "Gmail老号"}},
		&siteconnectiondomain.Connection{ID: 4, Name: "Fang", BaseURL: "https://canboso.com", Protocol: constants.ConnectionProtocolFangfang, Status: constants.ConnectionStatusActive, ApiKey: "marker", ApiSecret: "cipher"},
		&mappingdomain.ReadOnlyBinding{ConnectionID: 4, LocalProductID: 51, LocalSKUID: 86, UpstreamProductID: 3, UpstreamSKUCode: backupstate.UpstreamGmailProductID, Currency: "USD"},
		&backupstate.Gate{ID: 1, Enabled: true},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	queue := &enqueueStub{}
	trigger := &PaidTrigger{DB: db, Queue: queue}
	if err := trigger.OnOrderPaid(order.ID); err != nil {
		t.Fatal(err)
	}
	if err := trigger.OnOrderPaid(order.ID); err != nil {
		t.Fatal(err)
	}
	var claims []backupstate.Claim
	if err := db.Find(&claims).Error; err != nil || len(claims) != 1 || claims[0].Product != backupstate.Gmail {
		t.Fatalf("wrong or duplicate claim: %+v %v", claims, err)
	}
	var snap struct {
		UpstreamProductID string `json:"upstream_product_id"`
		PreflightMaxUSD   string `json:"preflight_max_usd"`
	}
	if err := json.Unmarshal([]byte(claims[0].SnapshotJSON), &snap); err != nil || snap.UpstreamProductID != backupstate.UpstreamGmailProductID || snap.PreflightMaxUSD != "1.49" {
		t.Fatalf("wrong purchase snapshot %+v %v", snap, err)
	}
	assertHistoricalClaimBlocked(t, db, queue, order.ID, claims[0].ID)
	attempt, started, err := claimstore.BeginBound(context.Background(), db, claims[0].ID, func(string) (string, error) { return "synthetic-key", nil }, StructuralPolicy, time.Now())
	if err != nil || !started || attempt.Request.ProductID != backupstate.UpstreamGmailProductID {
		t.Fatalf("correct Gmail begin failed: %v", err)
	}
	if _, started, err := claimstore.BeginBound(context.Background(), db, claims[0].ID, func(string) (string, error) { t.Fatal("duplicate decrypt"); return "", nil }, StructuralPolicy, time.Now()); err == nil || started {
		t.Fatal("duplicate begin accepted")
	}
	if err := db.Model(&backupstate.Claim{}).Where("id = ?", claims[0].ID).Updates(map[string]interface{}{"product": backupstate.Plus, "snapshot_json": fmt.Sprintf(`{"version":1,"quantity":1,"local_product_id":51,"local_sku_id":86,"upstream_product_id":%q}`, backupstate.UpstreamPlusProductID)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := StructuralPolicy(db, claims[0].ID); err == nil {
		t.Fatal("historical Plus allowed new submission")
	}
}

func TestPlusAutomaticOnlyForPaymentsAfterBinding(t *testing.T) {
	for _, tc := range []struct {
		name     string
		offset   time.Duration
		missing  bool
		quantity int
		eligible bool
	}{{"old-paid", -time.Hour, false, 1, false}, {"exact-cutoff", 0, false, 1, false}, {"no-paid-time", time.Hour, true, 1, false}, {"new-paid", time.Hour, false, 1, true}, {"quantity-two", time.Hour, false, 2, false}} {
		t.Run(tc.name, func(t *testing.T) {
			db := triggerDB(t)
			if err := db.AutoMigrate(&mappingdomain.ReadOnlyBinding{}, &siteconnectiondomain.Connection{}, &fulfillmentdomain.Fulfillment{}, &procurementdomain.Order{}, &backupstate.Gate{}); err != nil {
				t.Fatal(err)
			}
			cutoff := time.Date(2026, 11, 20, 10, 0, 0, 0, time.FixedZone("CST", 8*3600))
			paid := cutoff.Add(tc.offset).UTC()
			order := orderdomain.Order{DeliveryVersion: 1, OrderNo: "PLUS-" + tc.name, Status: "paid", Currency: "CNY", PaidAt: &paid}
			if tc.missing {
				order.PaidAt = nil
			}
			if err := db.Create(&order).Error; err != nil {
				t.Fatal(err)
			}
			for _, row := range []any{
				&orderdomain.OrderItem{OrderID: order.ID, ProductID: 41, SKUID: 74, Quantity: tc.quantity, FulfillmentType: "manual", TitleJSON: map[string]interface{}{"zh-CN": "Plus"}},
				&siteconnectiondomain.Connection{ID: 4, Name: "Fang", BaseURL: "https://canboso.com", Protocol: constants.ConnectionProtocolFangfang, Status: constants.ConnectionStatusActive, ApiKey: "marker", ApiSecret: "cipher"},
				&mappingdomain.ReadOnlyBinding{ConnectionID: 4, LocalProductID: 41, LocalSKUID: 74, UpstreamProductID: backupstate.UpstreamPlusStableID, UpstreamSKUCode: backupstate.UpstreamPlusProductID, Currency: "USD", CreatedAt: cutoff},
				&backupstate.Gate{ID: 1, Enabled: true},
			} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			queue := &enqueueStub{}
			trigger := &PaidTrigger{DB: db, Queue: queue}
			for i := 0; i < 2; i++ {
				err := trigger.OnOrderPaid(order.ID)
				if tc.eligible && err != nil {
					t.Fatal(err)
				}
			}
			var claims []backupstate.Claim
			if err := db.Find(&claims).Error; err != nil {
				t.Fatal(err)
			}
			if !tc.eligible {
				if len(claims) != 0 || len(queue.payloads) != 0 {
					t.Fatal("historical/invalid order purchased")
				}
				return
			}
			if len(claims) != 1 || claims[0].Product != backupstate.Plus {
				t.Fatal("wrong or duplicate Plus claim")
			}
			var snap struct {
				UpstreamProductID string `json:"upstream_product_id"`
				PreflightMaxUSD   string `json:"preflight_max_usd"`
			}
			if json.Unmarshal([]byte(claims[0].SnapshotJSON), &snap) != nil || snap.UpstreamProductID != backupstate.UpstreamPlusProductID || snap.PreflightMaxUSD != "5.28999999" {
				t.Fatal("wrong Plus snapshot")
			}
			// A stale queued claim must also fail at Begin if paid-time eligibility is lost.
			if err := db.Model(&order).Update("paid_at", cutoff).Error; err != nil {
				t.Fatal(err)
			}
			if _, started, err := claimstore.BeginBound(context.Background(), db, claims[0].ID, func(string) (string, error) { t.Fatal("old payment reached decrypt"); return "", nil }, StructuralPolicy, time.Now()); err == nil || started {
				t.Fatal("old queued payment accepted")
			}
			if err := db.Model(&order).Update("paid_at", cutoff.Add(tc.offset).UTC()).Error; err != nil {
				t.Fatal(err)
			}
			assertHistoricalClaimBlocked(t, db, queue, order.ID, claims[0].ID)
			attempt, started, err := claimstore.BeginBound(context.Background(), db, claims[0].ID, func(string) (string, error) { return "synthetic", nil }, StructuralPolicy, time.Now())
			if err != nil || !started || attempt.Request.ProductID != backupstate.UpstreamPlusProductID {
				t.Fatalf("Plus Begin=%v", err)
			}
			if _, started, err := claimstore.BeginBound(context.Background(), db, claims[0].ID, func(string) (string, error) { t.Fatal("repeat decrypt"); return "", nil }, StructuralPolicy, time.Now()); err == nil || started {
				t.Fatal("repeat purchase")
			}
		})
	}
}

func TestPaidGmailVIPUsesDistinctSnapshotAndRejectsReplay(t *testing.T) {
	db := triggerDB(t)
	if err := db.AutoMigrate(&mappingdomain.ReadOnlyBinding{}, &siteconnectiondomain.Connection{}, &fulfillmentdomain.Fulfillment{}, &procurementdomain.Order{}, &backupstate.Gate{}); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Date(2025, 8, 12, 4, 0, 0, 0, time.UTC)
	paid := cutoff.Add(time.Minute)
	order := orderdomain.Order{DeliveryVersion: 1, OrderNo: "gmail-paid", Status: "paid", Currency: "CNY", PaidAt: &paid}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	rows := []any{
		&orderdomain.OrderItem{OrderID: order.ID, ProductID: 9053, SKUID: 9090, Quantity: 1, FulfillmentType: "manual", TitleJSON: map[string]interface{}{"zh-CN": "Gmail VIP"}},
		&siteconnectiondomain.Connection{ID: 4, Name: "Fang", BaseURL: "https://canboso.com", Protocol: constants.ConnectionProtocolFangfang, Status: constants.ConnectionStatusActive, ApiKey: "marker", ApiSecret: "cipher"},
		&siteconnectiondomain.Connection{ID: 5, Name: "Fang second", BaseURL: "https://canboso.com", Protocol: constants.ConnectionProtocolFangfang, Status: constants.ConnectionStatusActive, ApiKey: "marker", ApiSecret: "cipher"},
		&mappingdomain.ReadOnlyBinding{ConnectionID: 4, LocalProductID: 9053, LocalSKUID: 9090, UpstreamProductID: 4, UpstreamSKUCode: backupstate.UpstreamGmailVIPProductID, Currency: "USD", CreatedAt: cutoff},
		&backupstate.Gate{ID: 1, Enabled: true},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	queue := &enqueueStub{}
	trigger := &PaidTrigger{DB: db, Queue: queue}
	// A replay must not reinterpret a phone/link order as a two-factor order.
	binding := db.Model(&mappingdomain.ReadOnlyBinding{}).Where("local_sku_id = ?", 9090)
	for _, created := range []time.Time{cutoff.Add(-7 * 24 * time.Hour), paid, paid.Add(time.Second)} {
		if err := binding.Session(&gorm.Session{}).Update("created_at", created).Error; err != nil {
			t.Fatal(err)
		}
		if err := trigger.OnOrderPaid(order.ID); err != nil || len(queue.payloads) != 0 {
			t.Fatalf("VIP cutoff mishandled: %v", err)
		}
	}
	if err := binding.Session(&gorm.Session{}).Update("created_at", cutoff).Error; err != nil {
		t.Fatal(err)
	}
	// A different same-origin connection must not activate the fixed VIP binding.
	if err := db.Model(&mappingdomain.ReadOnlyBinding{}).Where("local_sku_id = ?", 9090).Update("connection_id", 5).Error; err != nil {
		t.Fatal(err)
	}
	if err := trigger.OnOrderPaid(order.ID); err == nil {
		t.Fatal("wrong VIP connection accepted")
	}
	var deniedClaims int64
	if err := db.Model(&backupstate.Claim{}).Count(&deniedClaims).Error; err != nil || deniedClaims != 0 {
		t.Fatal("failed VIP snapshot left claim")
	}
	if err := db.Model(&mappingdomain.ReadOnlyBinding{}).Where("local_sku_id = ?", 9090).Update("connection_id", 4).Error; err != nil {
		t.Fatal(err)
	}
	if err := trigger.OnOrderPaid(order.ID); err != nil {
		t.Fatal(err)
	}
	if err := trigger.OnOrderPaid(order.ID); err != nil {
		t.Fatal(err)
	}
	var claims []backupstate.Claim
	if err := db.Find(&claims).Error; err != nil || len(claims) != 1 || claims[0].Product != backupstate.GmailVIP {
		t.Fatalf("wrong or duplicate claim: %+v %v", claims, err)
	}
	var snap struct {
		UpstreamProductID string `json:"upstream_product_id"`
		PreflightMaxUSD   string `json:"preflight_max_usd"`
	}
	if err := json.Unmarshal([]byte(claims[0].SnapshotJSON), &snap); err != nil || snap.UpstreamProductID != backupstate.UpstreamGmailVIPProductID || snap.PreflightMaxUSD != "1.87" {
		t.Fatalf("wrong purchase snapshot %+v %v", snap, err)
	}
	// Snapshot identity/price drift must be rejected before credentials are decrypted.
	original := claims[0].SnapshotJSON
	for _, patch := range []map[string]any{
		{"upstream_product_id": backupstate.UpstreamGmailProductID},
		{"preflight_max_usd": "2.00"},
		{"preflight_max_usd": "1.43"},
		{"local_sku_id": 86},
		{"connection_id": 5},
	} {
		var altered map[string]any
		if err := json.Unmarshal([]byte(original), &altered); err != nil {
			t.Fatal(err)
		}
		for k, v := range patch {
			altered[k] = v
		}
		encoded, _ := json.Marshal(altered)
		if err := db.Model(&backupstate.Claim{}).Where("id = ?", claims[0].ID).Update("snapshot_json", string(encoded)).Error; err != nil {
			t.Fatal(err)
		}
		if _, started, err := claimstore.BeginBound(context.Background(), db, claims[0].ID, func(string) (string, error) { t.Fatal("unsafe VIP snapshot decrypted"); return "", nil }, StructuralPolicy, time.Now()); err == nil || started {
			t.Fatal("unsafe VIP snapshot accepted")
		}
	}
	if err := db.Model(&backupstate.Claim{}).Where("id = ?", claims[0].ID).Update("snapshot_json", original).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&mappingdomain.ReadOnlyBinding{}).Where("local_sku_id = ?", 9090).Update("upstream_product_id", 3).Error; err != nil {
		t.Fatal(err)
	}
	if _, started, err := claimstore.BeginBound(context.Background(), db, claims[0].ID, func(string) (string, error) { t.Fatal("wrong stable ID decrypted"); return "", nil }, StructuralPolicy, time.Now()); err == nil || started {
		t.Fatal("wrong VIP stable ID accepted")
	}
	if err := db.Model(&mappingdomain.ReadOnlyBinding{}).Where("local_sku_id = ?", 9090).Update("upstream_product_id", 4).Error; err != nil {
		t.Fatal(err)
	}
	if err := binding.Session(&gorm.Session{}).Update("created_at", paid).Error; err != nil {
		t.Fatal(err)
	}
	if _, started, err := claimstore.BeginBound(context.Background(), db, claims[0].ID, func(string) (string, error) { t.Fatal("historical VIP payment reached decrypt"); return "", nil }, StructuralPolicy, time.Now()); err == nil || started {
		t.Fatal("VIP purchase allowed after rebinding")
	}
	if err := binding.Session(&gorm.Session{}).Update("created_at", cutoff).Error; err != nil {
		t.Fatal(err)
	}
	assertHistoricalClaimBlocked(t, db, queue, order.ID, claims[0].ID)
	attempt, started, err := claimstore.BeginBound(context.Background(), db, claims[0].ID, func(string) (string, error) { return "synthetic-key", nil }, StructuralPolicy, time.Now())
	if err != nil || !started || attempt.Request.ProductID != backupstate.UpstreamGmailVIPProductID || attempt.Request.PreflightMaxUSD != "1.87" {
		t.Fatalf("correct Gmail begin failed: %v", err)
	}
	if _, started, err := claimstore.BeginBound(context.Background(), db, claims[0].ID, func(string) (string, error) { t.Fatal("duplicate decrypt"); return "", nil }, StructuralPolicy, time.Now()); err == nil || started {
		t.Fatal("duplicate begin accepted")
	}
	if err := db.Model(&backupstate.Claim{}).Where("id = ?", claims[0].ID).Updates(map[string]interface{}{"product": backupstate.Plus, "snapshot_json": fmt.Sprintf(`{"version":1,"quantity":1,"local_product_id":9053,"local_sku_id":9090,"upstream_product_id":%q}`, backupstate.UpstreamPlusProductID)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := StructuralPolicy(db, claims[0].ID); err == nil {
		t.Fatal("historical Plus allowed new submission")
	}
}

func TestPlusRebindingDoesNotReplayEarlierPaidOrders(t *testing.T) {
	for _, kind := range []string{"new cutoff", "created before binding", "created at binding", "old stable", "wrong connection", "wrong currency"} {
		t.Run(kind, func(t *testing.T) {
			db := triggerDB(t)
			if err := db.AutoMigrate(&mappingdomain.ReadOnlyBinding{}); err != nil {
				t.Fatal(err)
			}
			cutoff := time.Date(2025, 8, 6, 10, 0, 0, 0, time.FixedZone("CST", 8*3600))
			paid := cutoff.Add(-time.Hour).UTC()
			b := mappingdomain.ReadOnlyBinding{ConnectionID: 4, LocalProductID: 41, LocalSKUID: 74, UpstreamProductID: backupstate.UpstreamPlusStableID, UpstreamSKUCode: backupstate.UpstreamPlusProductID, Currency: "USD", CreatedAt: cutoff}
			if kind != "new cutoff" {
				paid = cutoff.Add(time.Hour).UTC()
			}
			switch kind {
			case "old stable":
				b.UpstreamProductID = 6
			case "wrong connection":
				b.ConnectionID = 9
			case "wrong currency":
				b.Currency = "VND"
			}
			if err := db.Create(&b).Error; err != nil {
				t.Fatal(err)
			}
			for _, id := range []uint{81001, 81002} {
				order := orderdomain.Order{DeliveryVersion: 1, ID: id, OrderNo: fmt.Sprintf("HISTORY-%d", id), Status: "paid", Currency: "CNY", PaidAt: &paid}
				if kind == "created before binding" {
					order.CreatedAt = cutoff.Add(-time.Minute)
				} else if kind == "created at binding" {
					order.CreatedAt = cutoff
				}
				if err := db.Create(&order).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Create(&orderdomain.OrderItem{OrderID: id, ProductID: 41, SKUID: 74, Quantity: 1, FulfillmentType: "manual", TitleJSON: map[string]interface{}{"zh-CN": "Plus"}}).Error; err != nil {
					t.Fatal(err)
				}
				q := &enqueueStub{}
				for i := 0; i < 2; i++ {
					if err := (&PaidTrigger{DB: db, Queue: q}).OnOrderPaid(id); err != nil {
						t.Fatal(err)
					}
				}
				var count int64
				if err := db.Model(&backupstate.Claim{}).Where("local_order_id = ?", id).Count(&count).Error; err != nil {
					t.Fatal(err)
				}
				if count != 0 || len(q.payloads) != 0 {
					t.Fatal("historical or mismatched binding started purchase")
				}
				var after orderdomain.Order
				if err := db.First(&after, id).Error; err != nil || after.Status != "paid" || !after.PaidAt.Equal(paid) {
					t.Fatal("historical order changed")
				}
			}
		})
	}
}
