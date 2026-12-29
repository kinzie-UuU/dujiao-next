package gormstore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	backupservice "github.com/dujiao-next/internal/modules/procurement/backupservice"
	backupstate "github.com/dujiao-next/internal/modules/procurement/backupstate"
	receiptstore "github.com/dujiao-next/internal/modules/procurement/receipts/infrastructure/gormstore"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	securestoreserializer "github.com/dujiao-next/internal/securestore/serializer"
	"github.com/dujiao-next/internal/upstream"
	"gorm.io/gorm"
)

type syntheticBoundClient struct{ calls *int }

func (c syntheticBoundClient) PurchaseOnce(context.Context, upstream.FangfangPurchaseRequest) (*upstream.FangfangPurchaseResult, error) {
	*c.calls++
	return &upstream.FangfangPurchaseResult{HTTPStatus: 200, RawResponse: []byte(`{"delivery":"synthetic-secret"}`)}, nil
}

type syntheticController struct {
	db    *gorm.DB
	calls *int
}

func (c syntheticController) Begin(ctx context.Context, id uint) (backupservice.Attempt, bool, error) {
	attempt, started, err := beginBound(ctx, c.db, id, func(string) (string, error) { return "synthetic-key", nil }, func(*gorm.DB, uint) error { return nil }, time.Now())
	if err == nil && started {
		attempt.Client = syntheticBoundClient{calls: c.calls}
	}
	return attempt, started, err
}
func (c syntheticController) ResumeSubmitted(ctx context.Context, id uint) (backupservice.Attempt, bool, error) {
	var claim backupstate.Claim
	if err := c.db.WithContext(ctx).First(&claim, id).Error; err != nil {
		return backupservice.Attempt{}, false, err
	}
	if claim.State != backupstate.Submitted {
		return backupservice.Attempt{}, false, nil
	}
	if claim.RequestSHA256 == "" {
		return backupservice.Attempt{}, false, errors.New("submitted backup claim missing attempt hash")
	}
	var count int64
	if err := c.db.WithContext(ctx).Model(&receiptstore.PurchaseReceipt{}).
		Where("owner_kind = ? AND owner_id = ? AND attempt_hash = ?", "backup_claim", claim.ID, claim.RequestSHA256).
		Count(&count).Error; err != nil {
		return backupservice.Attempt{}, false, err
	}
	if count == 0 {
		return backupservice.Attempt{}, false, errors.New("submitted backup claim missing receipt")
	}
	return backupservice.Attempt{ClaimID: claim.ID, AttemptHash: claim.RequestSHA256}, true, nil
}
func (c syntheticController) MarkUncertain(ctx context.Context, attempt backupservice.Attempt) error {
	return MarkUncertain(ctx, c.db, attempt.ClaimID, attempt.AttemptHash)
}
func (c syntheticController) MarkPreflightRejected(ctx context.Context, attempt backupservice.Attempt) error {
	return MarkPreflightRejected(ctx, c.db, attempt.ClaimID, attempt.AttemptHash)
}
func (c syntheticController) SaveReceipt(ctx context.Context, attempt backupservice.Attempt, status int, raw []byte) error {
	return receiptstore.SavePurchaseReceipt(ctx, c.db, "backup_claim", attempt.ClaimID, attempt.AttemptHash, status, raw)
}
func (c syntheticController) DeliverSaved(ctx context.Context, attempt backupservice.Attempt) error {
	return CheckSavedDelivery(ctx, c.db, attempt.ClaimID, attempt.AttemptHash)
}

// This synthetic test makes no external request and deliberately keeps customer
// delivery blocked until the supplier's account contract is confirmed.
func TestBoundWorkerPersistsReceiptAndNeverRepurchases(t *testing.T) {
	if err := securestoreserializer.Configure("synthetic-backup-test-key"); err != nil {
		t.Fatal(err)
	}
	db := claimDB(t)
	if err := db.AutoMigrate(&mappingdomain.ReadOnlyBinding{}, &siteconnectiondomain.Connection{}, &receiptstore.PurchaseReceipt{}); err != nil {
		t.Fatal(err)
	}
	in := seedClaim(t, db, backupstate.Plus)
	claimRow, err := claim(db, in)
	if err != nil {
		t.Fatal(err)
	}
	conn := siteconnectiondomain.Connection{ID: 4, Name: "synthetic", BaseURL: "https://canboso.com", Protocol: constants.ConnectionProtocolFangfang, Status: constants.ConnectionStatusActive, ApiKey: "marker", ApiSecret: "synthetic-ciphertext"}
	if err := db.Create(&conn).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&mappingdomain.ReadOnlyBinding{ConnectionID: 4, LocalProductID: in.productID, LocalSKUID: in.skuID, UpstreamProductID: backupstate.UpstreamPlusStableID, UpstreamSKUCode: backupstate.UpstreamPlusProductID, Currency: "USD", CreatedAt: time.Date(2025, 8, 12, 4, 0, 0, 0, time.UTC)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := prepareSnapshot(db, claimRow.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	calls := 0
	controller := syntheticController{db: db, calls: &calls}
	worker := backupservice.Worker{Store: controller}
	if err := worker.Run(context.Background(), claimRow.ID); err == nil {
		t.Fatal("unverified delivery contract accepted")
	}
	if calls != 1 {
		t.Fatalf("supplier calls: %d", calls)
	}
	var saved backupstate.Claim
	if err := db.First(&saved, claimRow.ID).Error; err != nil || saved.State != backupstate.Submitted || saved.RequestSHA256 == "" {
		t.Fatalf("submission fence missing: %v", err)
	}
	var receipt receiptstore.PurchaseReceipt
	if err := db.First(&receipt).Error; err != nil || strings.Contains(receipt.ResponseCiphertext, "synthetic-secret") || !securestoreserializer.IsEncryptedString(receipt.ResponseCiphertext) {
		t.Fatal("encrypted receipt missing")
	}
	if err := worker.Run(context.Background(), claimRow.ID); !errors.Is(err, backupservice.ErrReconcile) || calls != 1 {
		t.Fatalf("expected manual reconciliation without repurchase: err=%v calls=%d", err, calls)
	}
	if err := CheckSavedDelivery(context.Background(), db, claimRow.ID, saved.RequestSHA256); !errors.Is(err, errDeliveryPolicy) {
		t.Fatal("unverified delivery was not blocked")
	}
}

// The replacement offers share a three-field display format, but require
// separate immutable snapshot identities and different supplier payloads.
func TestReissuedAccountsRecoverSavedReceiptWithoutBuyingAgain(t *testing.T) {
	if err := securestoreserializer.Configure("synthetic-reissued-test-key"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		product              backupstate.Product
		stable               uint
		native, cap, account string
	}{
		{backupstate.Plus, 2, "6a4b4d7d1827db4ca39bb8be", "5.28999999", `{"user":"vip@gmail.com","password":"synthetic","verifyEmail":"JBSWY3DPEHPK3PXP","otherInfo":"synthetic-passkey"}`},
		{backupstate.GmailVIP, 4, "fixture-gmail-vip-example", "1.87", `{"user":"vip@gmail.com|synthetic|JBSWY3DPEHPK3PXP"}`},
	} {
		t.Run(string(tc.product), func(t *testing.T) {
			db := claimDB(t)
			if err := db.AutoMigrate(&mappingdomain.ReadOnlyBinding{}, &siteconnectiondomain.Connection{}, &receiptstore.PurchaseReceipt{}); err != nil {
				t.Fatal(err)
			}
			in := seedClaim(t, db, tc.product)
			c, err := claim(db, in)
			if err != nil {
				t.Fatal(err)
			}
			conn := siteconnectiondomain.Connection{ID: 4, Name: "synthetic", BaseURL: "https://canboso.com", Protocol: constants.ConnectionProtocolFangfang, Status: constants.ConnectionStatusActive, ApiKey: "marker", ApiSecret: "synthetic-ciphertext"}
			if err := db.Create(&conn).Error; err != nil {
				t.Fatal(err)
			}
			b := mappingdomain.ReadOnlyBinding{ConnectionID: 4, LocalProductID: in.productID, LocalSKUID: in.skuID, UpstreamProductID: tc.stable, UpstreamSKUCode: tc.native, Currency: "USD", CreatedAt: time.Date(2025, 8, 12, 4, 0, 0, 0, time.UTC)}
			if err := db.Create(&b).Error; err != nil {
				t.Fatal(err)
			}
			if err := prepareSnapshot(db, c.ID, time.Now()); err != nil {
				t.Fatal(err)
			}
			calls := 0
			controller := syntheticController{db: db, calls: &calls}
			ctx := context.Background()
			a, started, err := controller.Begin(ctx, c.ID)
			if err != nil || !started || a.Request.ProductID != tc.native || a.Request.PreflightMaxUSD != tc.cap {
				t.Fatalf("wrong request snapshot: %v", err)
			}
			raw := fmt.Sprintf(`{"success":true,"order":{"orderCode":"REISSUE","status":"completed","productId":%q,"productType":"account","quantity":1,"bonusQuantity":0,"finalQuantity":1},"payment":{"amount":%s,"currency":"USD"},"delivery":{"accounts":[%s]}}`, tc.native, tc.cap, tc.account)
			if err := controller.SaveReceipt(ctx, a, 200, []byte(raw)); err != nil {
				t.Fatal(err)
			}
			// An already submitted historical claim must leave its saved receipt
			// untouched, even if a stale worker calls delivery directly.
			tx := db.Begin()
			if err := tx.Table("orders").Where("id = ?", in.orderID).Update("delivery_version", 0).Error; err != nil {
				t.Fatal(err)
			}
			if err := CheckSavedDelivery(ctx, tx, c.ID, a.AttemptHash); err == nil {
				t.Fatal("historical receipt delivered")
			}
			if err := tx.Rollback().Error; err != nil {
				t.Fatal(err)
			}
			worker := backupservice.Worker{Store: controller}
			if err := worker.Run(ctx, c.ID); err != nil || calls != 0 {
				t.Fatalf("delivery-only resume failed: %v", err)
			}
			if err := controller.DeliverSaved(ctx, a); err != nil {
				t.Fatal(err)
			}
			var rows []fulfillmentdomain.Fulfillment
			want := "vip@gmail.com----synthetic----JBSWY3DPEHPK3PXP"
			if tc.product == backupstate.Plus {
				want += "----synthetic-passkey"
			}
			if err := db.Where("order_id = ?", in.orderID).Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].Payload != want {
				t.Fatal("incorrect or duplicate fulfillment")
			}
		})
	}
}
