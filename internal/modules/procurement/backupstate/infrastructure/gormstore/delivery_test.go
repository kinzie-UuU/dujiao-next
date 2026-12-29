package gormstore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	backupstate "github.com/dujiao-next/internal/modules/procurement/backupstate"
	receiptstore "github.com/dujiao-next/internal/modules/procurement/receipts/infrastructure/gormstore"
	securestoreserializer "github.com/dujiao-next/internal/securestore/serializer"
)

func TestDeliveryBindsSavedResponseButFailsClosedWithoutVerifiedContract(t *testing.T) {
	if err := securestoreserializer.Configure("test-only-backup-receipt-encryption"); err != nil {
		t.Fatal(err)
	}
	db := claimDB(t)
	if err := db.AutoMigrate(&receiptstore.PurchaseReceipt{}); err != nil {
		t.Fatal(err)
	}
	in := seedClaim(t, db, backupstate.Plus)
	c, err := claim(db, in)
	if err != nil {
		t.Fatal(err)
	}
	h := strings.Repeat("a", 64)
	if err := transition(db, c.ID, backupstate.Claimed, backupstate.Submitted, h, h, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&backupstate.Claim{}).Where("id = ?", c.ID).Update("snapshot_json", fmt.Sprintf(`{"version":1,"claim_id":%d,"upstream_product_id":%q,"quantity":1,"preflight_max_usd":%q}`, c.ID, "6a4b4d7d1827db4ca39bb8be", "4.90")).Error; err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"success":true,"delivery":{"accounts":[{"user":"test","password":"secret"}]}}`)
	if err := receiptstore.SavePurchaseReceipt(context.Background(), db, "backup_claim", c.ID, h, 200, raw); err != nil {
		t.Fatal(err)
	}
	if err := deliverReceipt(db, c.ID, strings.Repeat("b", 64)); !errors.Is(err, errReceipt) {
		t.Fatalf("mismatched request not rejected: %v", err)
	}
	if err := deliverReceipt(db, c.ID, h); !errors.Is(err, errDeliveryPolicy) {
		t.Fatalf("unverified response not rejected: %v", err)
	}
	got, status, err := receiptstore.ReadPurchaseReceipt(context.Background(), db, "backup_claim", c.ID, h)
	if err != nil || status != 200 || string(got) != string(raw) {
		t.Fatal("original receipt not preserved")
	}
	var stored backupstate.Claim
	if err := db.First(&stored, c.ID).Error; err != nil || stored.State != backupstate.Submitted {
		t.Fatal("claim state changed")
	}
}

func TestHistoricalPlusSubmittedReceiptCompletesAfterVIPRebinding(t *testing.T) {
	t.Run("previous product", func(t *testing.T) { checkHistoricalPlusReceipt(t, "6a4b4d7d1827db4ca39bb8be", "5.29") })
	t.Run("previous cap", func(t *testing.T) { checkHistoricalPlusReceipt(t, "fixture-plus-vip", "3.66") })
}

func checkHistoricalPlusReceipt(t *testing.T, native, cap string) {
	t.Helper()
	if err := securestoreserializer.Configure("test-only-backup-receipt-encryption"); err != nil {
		t.Fatal(err)
	}
	db := claimDB(t)
	if err := db.AutoMigrate(&receiptstore.PurchaseReceipt{}, &mappingdomain.ReadOnlyBinding{}); err != nil {
		t.Fatal(err)
	}
	// Recovery must honor the saved old request even after the live binding is replaced.
	if err := db.Create(&mappingdomain.ReadOnlyBinding{ConnectionID: 4, LocalProductID: 41, LocalSKUID: 74, UpstreamProductID: backupstate.UpstreamPlusStableID, UpstreamSKUCode: backupstate.UpstreamPlusProductID, Currency: "USD", CreatedAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	in := seedClaim(t, db, backupstate.Plus)
	c, err := claim(db, in)
	if err != nil {
		t.Fatal(err)
	}
	h := strings.Repeat("a", 64)
	if err := transition(db, c.ID, backupstate.Claimed, backupstate.Submitted, h, h, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&backupstate.Claim{}).Where("id = ?", c.ID).Update("snapshot_json", fmt.Sprintf(`{"version":1,"claim_id":%d,"upstream_product_id":%q,"quantity":1,"preflight_max_usd":%q}`, c.ID, native, cap)).Error; err != nil {
		t.Fatal(err)
	}
	raw := []byte(fmt.Sprintf(`{"success":true,"order":{"orderCode":"ORDER2","status":"completed","productId":%q,"productType":"account","quantity":1,"bonusQuantity":0,"finalQuantity":1},"payment":{"amount":%q,"currency":"USD"},"delivery":{"accounts":[{"user":"plus@example.com","password":"secret-pass","verifyEmail":"JBSWY3DPEHPK3PXP","otherInfo":null,"expiryText":null}]}}`, native, cap))
	if err := receiptstore.SavePurchaseReceipt(context.Background(), db, "backup_claim", c.ID, h, 200, raw); err != nil {
		t.Fatal(err)
	}
	if err := deliverReceipt(db, c.ID, h); err != nil {
		t.Fatal(err)
	}
	var stored backupstate.Claim
	if err := db.First(&stored, c.ID).Error; err != nil || stored.State != backupstate.Completed {
		t.Fatal("claim not completed")
	}
	if !strings.Contains(stored.SnapshotJSON, native) || !strings.Contains(stored.SnapshotJSON, cap) {
		t.Fatal("historical purchase snapshot changed")
	}
	gotRaw, status, err := receiptstore.ReadPurchaseReceipt(context.Background(), db, "backup_claim", c.ID, h)
	if err != nil || status != 200 || string(gotRaw) != string(raw) {
		t.Fatal("historical purchase receipt changed")
	}
	var fulfillment fulfillmentdomain.Fulfillment
	if err := db.Where("order_id = ?", c.LocalOrderID).First(&fulfillment).Error; err != nil || !strings.Contains(fulfillment.Payload, "plus@example.com") {
		t.Fatalf("fulfillment missing: %v", err)
	}
	var order orderdomain.Order
	if err := db.First(&order, c.LocalOrderID).Error; err != nil || order.Status != "delivered" {
		t.Fatalf("order not delivered: %v", err)
	}
	if err := deliverReceipt(db, c.ID, h); err != nil {
		t.Fatal(err)
	}
}

func TestHistoricalMisboundPlusNeverFulfillsGmail(t *testing.T) {
	db := claimDB(t)
	in := seedClaim(t, db, backupstate.Gmail)
	c, err := claim(db, in)
	if err != nil {
		t.Fatal(err)
	}
	h := strings.Repeat("a", 64)
	if err := transition(db, c.ID, backupstate.Claimed, backupstate.Submitted, h, h, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&backupstate.Claim{}).Where("id = ?", c.ID).Update("product", backupstate.Plus).Error; err != nil {
		t.Fatal(err)
	}
	if err := deliverReceipt(db, c.ID, h); !errors.Is(err, errDeliveryPolicy) {
		t.Fatalf("misbound Plus was not blocked: %v", err)
	}
	var stored backupstate.Claim
	if err := db.First(&stored, c.ID).Error; err != nil || stored.State != backupstate.Submitted {
		t.Fatal("historical claim changed")
	}
	var count int64
	db.Model(&fulfillmentdomain.Fulfillment{}).Count(&count)
	if count != 0 {
		t.Fatal("wrong product delivered")
	}
}

func TestGmailDeliverySynchronizesParentWithoutDuplicateFulfillment(t *testing.T) {
	for _, tc := range []struct{ name, sibling, want string }{{"only child", "", "delivered"}, {"other paid", "paid", "partially_delivered"}, {"other refunded", "refunded", "partially_refunded"}} {
		t.Run(tc.name, func(t *testing.T) {
			if err := securestoreserializer.Configure("test-only-gmail-parent-receipt"); err != nil {
				t.Fatal(err)
			}
			db := claimDB(t)
			if err := db.AutoMigrate(&receiptstore.PurchaseReceipt{}); err != nil {
				t.Fatal(err)
			}
			in := seedClaim(t, db, backupstate.Gmail)
			parent := orderdomain.Order{DeliveryVersion: 1, OrderNo: "parent", Status: "paid", Currency: "CNY"}
			if err := db.Create(&parent).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&orderdomain.Order{}).Where("id = ?", in.orderID).Update("parent_id", parent.ID).Error; err != nil {
				t.Fatal(err)
			}
			if tc.sibling != "" {
				if err := db.Create(&orderdomain.Order{DeliveryVersion: 1, OrderNo: "sibling", ParentID: &parent.ID, Status: tc.sibling, Currency: "CNY"}).Error; err != nil {
					t.Fatal(err)
				}
			}
			c, err := claim(db, in)
			if err != nil {
				t.Fatal(err)
			}
			h := strings.Repeat("a", 64)
			if err := transition(db, c.ID, backupstate.Claimed, backupstate.Submitted, h, h, time.Now()); err != nil {
				t.Fatal(err)
			}
			snap := fmt.Sprintf(`{"version":1,"claim_id":%d,"upstream_product_id":%q,"quantity":1,"preflight_max_usd":"1.49"}`, c.ID, backupstate.UpstreamGmailProductID)
			if err := db.Model(&backupstate.Claim{}).Where("id = ?", c.ID).Update("snapshot_json", snap).Error; err != nil {
				t.Fatal(err)
			}
			raw := []byte(`{"success":true,"order":{"orderCode":"ORDER_GMAIL_PARENT","status":"completed","productId":"6ae37dc5ed8e0e40e4de28b7","productType":"account","quantity":1,"bonusQuantity":0,"finalQuantity":1},"payment":{"amount":1.49,"currency":"USD"},"delivery":{"accounts":[{"user":"aged@gmail.com","password":"synthetic","verifyEmail":"recovery@example.net"}]}}`)
			if err := receiptstore.SavePurchaseReceipt(context.Background(), db, "backup_claim", c.ID, h, 200, raw); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				if err := deliverReceipt(db, c.ID, h); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.First(&parent, parent.ID).Error; err != nil || parent.Status != tc.want {
				t.Fatalf("parent status=%s error=%v", parent.Status, err)
			}
			var count int64
			db.Model(&fulfillmentdomain.Fulfillment{}).Where("order_id = ?", c.LocalOrderID).Count(&count)
			if count != 1 {
				t.Fatal("duplicate fulfillment")
			}
			for _, terminal := range []string{"canceled", "refunded"} {
				if err := db.Model(&parent).Update("status", terminal).Error; err != nil {
					t.Fatal(err)
				}
				if err := deliverReceipt(db, c.ID, h); err != nil {
					t.Fatal(err)
				}
				if err := db.First(&parent, parent.ID).Error; err != nil || parent.Status != terminal {
					t.Fatal("terminal parent was overwritten")
				}
			}
		})
	}
}

func TestGmailVIPReceiptCompletesOnceAndPreservesParent(t *testing.T) {
	for _, tc := range []struct{ name, sibling, want string }{{"only child", "", "delivered"}, {"other paid", "paid", "partially_delivered"}, {"other refunded", "refunded", "partially_refunded"}} {
		t.Run(tc.name, func(t *testing.T) {
			if err := securestoreserializer.Configure("test-only-gmail-parent-receipt"); err != nil {
				t.Fatal(err)
			}
			db := claimDB(t)
			if err := db.AutoMigrate(&receiptstore.PurchaseReceipt{}); err != nil {
				t.Fatal(err)
			}
			in := seedClaim(t, db, backupstate.GmailVIP)
			parent := orderdomain.Order{DeliveryVersion: 1, OrderNo: "parent", Status: "paid", Currency: "CNY"}
			if err := db.Create(&parent).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&orderdomain.Order{}).Where("id = ?", in.orderID).Update("parent_id", parent.ID).Error; err != nil {
				t.Fatal(err)
			}
			if tc.sibling != "" {
				if err := db.Create(&orderdomain.Order{DeliveryVersion: 1, OrderNo: "sibling", ParentID: &parent.ID, Status: tc.sibling, Currency: "CNY"}).Error; err != nil {
					t.Fatal(err)
				}
			}
			c, err := claim(db, in)
			if err != nil {
				t.Fatal(err)
			}
			h := strings.Repeat("a", 64)
			if err := transition(db, c.ID, backupstate.Claimed, backupstate.Submitted, h, h, time.Now()); err != nil {
				t.Fatal(err)
			}
			snap := fmt.Sprintf(`{"version":1,"claim_id":%d,"upstream_product_id":%q,"quantity":1,"local_product_id":9053,"local_sku_id":9090,"preflight_max_usd":"1.43"}`, c.ID, backupstate.UpstreamGmailVIPProductID)
			if err := db.Model(&backupstate.Claim{}).Where("id = ?", c.ID).Update("snapshot_json", snap).Error; err != nil {
				t.Fatal(err)
			}
			raw := []byte(`{"success":true,"order":{"orderCode":"ORDER_GMAIL_PARENT","status":"completed","productId":"fixture-gmail-vip-example","productType":"account","quantity":1,"bonusQuantity":0,"finalQuantity":1},"payment":{"amount":1.43,"currency":"USD"},"delivery":{"accounts":[{"user":"vip@gmail.com|synthetic|+12025550123|https://otp.example/code?token=test","password":""}]}}`)
			if err := receiptstore.SavePurchaseReceipt(context.Background(), db, "backup_claim", c.ID, h, 200, raw); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				if err := deliverReceipt(db, c.ID, h); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.First(&parent, parent.ID).Error; err != nil || parent.Status != tc.want {
				t.Fatalf("parent status=%s error=%v", parent.Status, err)
			}
			var count int64
			db.Model(&fulfillmentdomain.Fulfillment{}).Where("order_id = ?", c.LocalOrderID).Count(&count)
			if count != 1 {
				t.Fatal("duplicate fulfillment")
			}
			for _, terminal := range []string{"canceled", "refunded"} {
				if err := db.Model(&parent).Update("status", terminal).Error; err != nil {
					t.Fatal(err)
				}
				if err := deliverReceipt(db, c.ID, h); err != nil {
					t.Fatal(err)
				}
				if err := db.First(&parent, parent.ID).Error; err != nil || parent.Status != terminal {
					t.Fatal("terminal parent was overwritten")
				}
			}
		})
	}
}
