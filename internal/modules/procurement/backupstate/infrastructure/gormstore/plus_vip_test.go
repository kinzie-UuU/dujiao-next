package gormstore

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	backupstate "github.com/dujiao-next/internal/modules/procurement/backupstate"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"gorm.io/gorm"
)

func TestPlusVIPRejectsHistoricalSnapshotAndBindingDrift(t *testing.T) {
	for _, kind := range []string{"retired VIP snapshot", "old snapshot", "previous VIP snapshot", "previous VIP stable ID", "old stable ID", "wrong connection", "previous cap", "wrong cap"} {
		t.Run(kind, func(t *testing.T) {
			db := claimDB(t)
			if err := db.AutoMigrate(&mappingdomain.ReadOnlyBinding{}, &siteconnectiondomain.Connection{}); err != nil {
				t.Fatal(err)
			}
			in := seedClaim(t, db, backupstate.Plus)
			c, err := claim(db, in)
			if err != nil {
				t.Fatal(err)
			}
			conn := siteconnectiondomain.Connection{ID: 4, Name: "test", BaseURL: "https://canboso.com", Protocol: "fangfang-readonly", Status: "active", ApiKey: "marker", ApiSecret: "synthetic-cipher"}
			b := mappingdomain.ReadOnlyBinding{ConnectionID: 4, LocalProductID: 41, LocalSKUID: 74, UpstreamProductID: backupstate.UpstreamPlusStableID, UpstreamSKUCode: backupstate.UpstreamPlusProductID, Currency: "USD", CreatedAt: time.Date(2025, 8, 12, 4, 0, 0, 0, time.UTC)}
			if err := db.Create(&conn).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&b).Error; err != nil {
				t.Fatal(err)
			}
			if err := prepareSnapshot(db, c.ID, time.Now()); err != nil {
				t.Fatal(err)
			}
			var saved backupstate.Claim
			if err := db.First(&saved, c.ID).Error; err != nil {
				t.Fatal(err)
			}
			var snap purchaseSnapshot
			if err := json.Unmarshal([]byte(saved.SnapshotJSON), &snap); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "retired VIP snapshot":
				snap.UpstreamProductID = "fixture-plus-vip"
				snap.PreflightMaxUSD = "4.00"
			case "old snapshot":
				snap.UpstreamProductID = "6a4b4d7d1827db4ca39bb8be"
				snap.PreflightMaxUSD = "5.29"
			case "previous VIP snapshot":
				snap.UpstreamProductID = "fixture-plus-legacy"
				snap.PreflightMaxUSD = "3.59"
			case "previous VIP stable ID":
				if err := db.Model(&b).Update("upstream_product_id", 5).Error; err != nil {
					t.Fatal(err)
				}
			case "old stable ID":
				if err := db.Model(&b).Update("upstream_product_id", 6).Error; err != nil {
					t.Fatal(err)
				}
			case "wrong connection":
				snap.ConnectionID = 9
			case "previous cap":
				snap.PreflightMaxUSD = "3.66"
			case "wrong cap":
				snap.PreflightMaxUSD = "4.90"
			}
			raw, _ := json.Marshal(snap)
			if err := db.Model(&saved).Update("snapshot_json", string(raw)).Error; err != nil {
				t.Fatal(err)
			}
			if _, started, err := beginBound(context.Background(), db, c.ID, func(string) (string, error) { t.Fatal("invalid identity reached credentials"); return "", nil }, func(*gorm.DB, uint) error { return nil }, time.Now()); err == nil || started {
				t.Fatal("stale/invalid purchase allowed")
			}
			var after backupstate.Claim
			if err := db.First(&after, c.ID).Error; err != nil {
				t.Fatal(err)
			}
			if after.State != backupstate.Claimed || after.RequestSHA256 != "" || after.SnapshotJSON != string(raw) {
				t.Fatal("rejected historical claim mutated")
			}
		})
	}
}

func TestPlusVIPDeliveryContract(t *testing.T) {
	raw := []byte(`{"success":true,"order":{"orderCode":"VIP1","status":"completed","productId":"fixture-plus-legacy","productType":"account","quantity":1,"bonusQuantity":0,"finalQuantity":1},"payment":{"amount":"3.59","currency":"USD"},"delivery":{"accounts":[{"user":"vip@example.com","password":"synthetic","verifyEmail":"JBSWY3DPEHPK3PXP"}]}}`)
	const previous = "fixture-plus-legacy"
	if _, err := parseVerifiedDeliveryPayload(backupstate.Plus, previous, 1, "3.59", raw); err != nil {
		t.Fatalf("previous VIP receipt recovery failed: %v", err)
	}
	if _, err := parseVerifiedDeliveryPayload(backupstate.Plus, previous, 1, "3.66", raw); err == nil {
		t.Fatal("previous VIP receipt used new cap")
	}
	raw = []byte(strings.NewReplacer(previous, "fixture-plus-vip", "3.59", "3.66").Replace(string(raw)))
	if _, err := parseVerifiedDeliveryPayload(backupstate.Plus, "fixture-plus-vip", 1, "3.66", raw); err != nil {
		t.Fatalf("previous Plus cap receipt recovery failed: %v", err)
	}
	raw = []byte(strings.Replace(string(raw), "3.66", "4.00", 1))
	if _, err := parseVerifiedDeliveryPayload(backupstate.Plus, "fixture-plus-vip", 1, "3.66", raw); err == nil {
		t.Fatal("historical receipt exceeded its original cap")
	}
	got, err := parseVerifiedDeliveryPayload(backupstate.Plus, "fixture-plus-vip", 1, "4.00", raw)
	if err != nil || got != "vip@example.com----synthetic----JBSWY3DPEHPK3PXP" {
		t.Fatalf("invalid VIP delivery: %v", err)
	}
	for _, bad := range []string{strings.Replace(string(raw), "4.00", "4.01", 1), strings.Replace(string(raw), "4.00", "0.00", 1), strings.Replace(string(raw), "JBSWY3DPEHPK3PXP", "", 1), strings.Replace(string(raw), "fixture-plus-vip", "6a4b4d7d1827db4ca39bb8be", 1)} {
		if _, err := parseVerifiedDeliveryPayload(backupstate.Plus, "fixture-plus-vip", 1, "4.00", []byte(bad)); err == nil {
			t.Fatal("invalid VIP receipt accepted")
		}
	}
}
