package gormstore

import (
	"context"
	orderstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	backupstate "github.com/dujiao-next/internal/modules/procurement/backupstate"
	receiptstore "github.com/dujiao-next/internal/modules/procurement/receipts/infrastructure/gormstore"
	"strings"
	"testing"
	"time"
)

func TestPreflightRejectedPreservesPermanentFence(t *testing.T) {
	for _, scenario := range []string{"fresh", "wrong_hash", "uncertain", "completed", "receipt"} {
		t.Run(scenario, func(t *testing.T) {
			db := claimDB(t)
			if err := db.AutoMigrate(&receiptstore.PurchaseReceipt{}); err != nil {
				t.Fatal(err)
			}
			in := seedClaim(t, db, backupstate.Gmail)
			c, err := claim(db, in)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			hash := strings.Repeat("a", 64)
			c.State = backupstate.Submitted
			c.SubmittedAt = &now
			c.RequestSHA256 = hash
			c.ConnectionSHA256 = strings.Repeat("b", 64)
			c.SnapshotJSON = `{"immutable":true}`
			if scenario == "uncertain" {
				c.State = backupstate.Uncertain
			}
			if scenario == "completed" {
				c.State = backupstate.Completed
			}
			if err := db.Save(c).Error; err != nil {
				t.Fatal(err)
			}
			if scenario == "receipt" {
				if err := db.Exec("INSERT INTO procurement_purchase_receipts (owner_kind,owner_id,attempt_hash,http_status,response_ciphertext,created_at) VALUES (?,?,?,?,?,?)", "backup_claim", c.ID, hash, 200, "encrypted-fixture", now).Error; err != nil {
					t.Fatal(err)
				}
			}
			usedHash := hash
			if scenario == "wrong_hash" {
				usedHash = strings.Repeat("c", 64)
			}
			err = MarkPreflightRejected(context.Background(), db, c.ID, usedHash)
			if (err == nil) != (scenario == "fresh") {
				t.Fatalf("wrong outcome: %v", err)
			}
			var got backupstate.Claim
			if err := db.First(&got, c.ID).Error; err != nil {
				t.Fatal(err)
			}
			expected := c.State
			if scenario == "fresh" {
				expected = backupstate.PreflightRejected
			}
			if got.State != expected || got.RequestSHA256 != hash || got.ConnectionSHA256 != c.ConnectionSHA256 || got.SnapshotJSON != c.SnapshotJSON || got.SubmittedAt == nil {
				t.Fatal("identity or historical state changed")
			}
			if _, err := claim(db, in); err == nil {
				t.Fatal("duplicate claim allowed")
			}
			if scenario == "fresh" {
				if err := orderstore.New(db, "synthetic-secret").AssertNoUncertainProcurement(in.orderID); err == nil {
					t.Fatal("preflight rejection must not bypass refund/manual delivery reconciliation")
				}
				if err := MarkPreflightRejected(context.Background(), db, c.ID, hash); err == nil {
					t.Fatal("terminal transition repeated")
				}
			}
		})
	}
}
