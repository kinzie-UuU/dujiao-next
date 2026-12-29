package gormstore

import (
	"encoding/json"
	"testing"

	backupstate "github.com/dujiao-next/internal/modules/procurement/backupstate"
)

func TestGmailVIPReceiptRejectsCrossProductAndIncompleteFields(t *testing.T) {
	const account = "vip@gmail.com|synthetic|JBSWY3DPEHPK3PXP"
	const phone = "vip@gmail.com|synthetic|+12025550123|https://otp.example/code?token=synthetic"
	for _, tc := range []struct {
		name, product, amount, user string
		ok                          bool
	}{
		{"valid", backupstate.UpstreamGmailVIPProductID, "1.87", account, true},
		{"discount", backupstate.UpstreamGmailVIPProductID, "1.43", account, true},
		{"historical phone format", backupstate.UpstreamGmailVIPProductID, "1.43", phone, false},
		{"old Gmail product", backupstate.UpstreamGmailProductID, "1.43", account, false},
		{"over cap", backupstate.UpstreamGmailVIPProductID, "1.88", account, false},
		{"negative amount", backupstate.UpstreamGmailVIPProductID, "-1", account, false},
		{"unknown format", backupstate.UpstreamGmailVIPProductID, "1.43", "vip@gmail.com", false},
		{"old format", backupstate.UpstreamGmailVIPProductID, "1.43", "vip@gmail.com|synthetic|recovery@example.com|JBSWY3DPEHPK3PXP", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(map[string]any{"success": true, "order": map[string]any{"orderCode": "VIP_RECEIPT_TEST", "status": "completed", "productId": tc.product, "productType": "account", "quantity": 1, "bonusQuantity": 0, "finalQuantity": 1}, "payment": map[string]any{"amount": json.Number(tc.amount), "currency": "USD"}, "delivery": map[string]any{"accounts": []any{map[string]any{"user": tc.user, "password": ""}}}})
			payload, err := parseVerifiedDeliveryPayload(backupstate.GmailVIP, backupstate.UpstreamGmailVIPProductID, 1, backupstate.GmailVIPPreflightMaxUSD, raw)
			if (err == nil) != tc.ok {
				t.Fatal("unexpected VIP receipt decision")
			}
			if tc.ok && payload != "vip@gmail.com----synthetic----JBSWY3DPEHPK3PXP" {
				t.Fatal("private delivery fields changed")
			}
			legacy, err := parseVerifiedDeliveryPayload(backupstate.GmailVIP, backupstate.UpstreamGmailVIPProductID, 1, "1.43", raw)
			if tc.user == phone {
				if err != nil || legacy != "vip@gmail.com----synthetic----+12025550123----https://otp.example/code?token=synthetic" {
					t.Fatal("legacy phone receipt recovery failed")
				}
			} else if err == nil {
				t.Fatal("unexpected account delivered under the legacy phone contract")
			}
			if _, err := parseVerifiedDeliveryPayload(backupstate.GmailVIP, backupstate.UpstreamGmailProductID, 1, backupstate.GmailVIPPreflightMaxUSD, raw); err == nil {
				t.Fatal("VIP accepted mismatched snapshot identity")
			}
			if _, err := parseVerifiedDeliveryPayload(backupstate.GmailVIP, backupstate.UpstreamGmailVIPProductID, 1, "2.00", raw); err == nil {
				t.Fatal("VIP accepted changed snapshot limit")
			}
		})
	}
}
