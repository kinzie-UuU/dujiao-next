package procurement_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	"github.com/dujiao-next/internal/constants"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
)

// ── PollUpstreamStatus test ──

func TestPollUpstreamStatus_Delivered(t *testing.T) {
	db := setupProcurementTestDB(t)

	order := createProcTestOrder(t, db, "PROC-POLL-001", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		now := time.Now()
		json.NewEncoder(w).Encode(map[string]any{
			"order_id": 999,
			"order_no": "UP-999",
			"status":   "delivered",
			"amount":   "50.00",
			"currency": "CNY",
			"fulfillment": map[string]any{
				"type":         "auto",
				"status":       "delivered",
				"payload":      "KEY-001\nKEY-002",
				"delivered_at": now.Format(time.RFC3339),
			},
		})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "poll-upstream", BaseURL: server.URL,
		ApiKey: "key", ApiSecret: "secret", Protocol: constants.ConnectionProtocolDujiaoNext,
	})

	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, "accepted")
	db.Model(proc).Updates(map[string]interface{}{
		"upstream_order_id": uint(999),
		"upstream_order_no": "UP-999",
	})

	svc := newTestProcurementService(db, connSvc)

	if err := svc.PollUpstreamStatus(proc.ID); err != nil {
		t.Fatalf("PollUpstreamStatus: %v", err)
	}

	// 验证采购单状态 = fulfilled
	var updatedProc ProcurementOrder
	db.First(&updatedProc, proc.ID)
	if updatedProc.Status != "fulfilled" {
		t.Errorf("expected procurement status 'fulfilled', got %q", updatedProc.Status)
	}

	// 验证本地订单状态 = delivered
	var updatedOrder orderdomain.Order
	db.First(&updatedOrder, order.ID)
	if updatedOrder.Status != constants.OrderStatusDelivered {
		t.Errorf("expected order status %q, got %q", constants.OrderStatusDelivered, updatedOrder.Status)
	}
}

func TestPollUpstreamStatus_FulfilledMappedToDelivered(t *testing.T) {
	db := setupProcurementTestDB(t)

	order := createProcTestOrder(t, db, "PROC-POLL-FULLFILLED-001", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		now := time.Now()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"order_id": 1001,
			"order_no": "UP-1001",
			"status":   "fulfilled",
			"amount":   "50.00",
			"currency": "CNY",
			"fulfillment": map[string]any{
				"type":         "auto",
				"status":       "delivered",
				"payload":      "KEY-003\nKEY-004",
				"delivered_at": now.Format(time.RFC3339),
			},
		})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "poll-upstream-fulfilled", BaseURL: server.URL,
		ApiKey: "key", ApiSecret: "secret", Protocol: constants.ConnectionProtocolDujiaoNext,
	})

	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, "accepted")
	db.Model(proc).Updates(map[string]interface{}{
		"upstream_order_id": uint(1001),
		"upstream_order_no": "UP-1001",
	})

	svc := newTestProcurementService(db, connSvc)
	if err := svc.PollUpstreamStatus(proc.ID); err != nil {
		t.Fatalf("PollUpstreamStatus: %v", err)
	}

	var updatedProc ProcurementOrder
	db.First(&updatedProc, proc.ID)
	if updatedProc.Status != "fulfilled" {
		t.Errorf("expected procurement status 'fulfilled', got %q", updatedProc.Status)
	}

	var updatedOrder orderdomain.Order
	db.First(&updatedOrder, order.ID)
	if updatedOrder.Status != constants.OrderStatusDelivered {
		t.Errorf("expected order status %q, got %q", constants.OrderStatusDelivered, updatedOrder.Status)
	}
}

func TestNewZoeMusePaidProcurementLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name     string
		quantity int
		changes  map[string]any
		deliver  bool
	}{
		{"valid", 3, nil, true},
		// The supplier's count and material agree but the purchase was for three.
		{"wrong-quantity", 2, nil, false},
		{"legacy", 3, map[string]any{"submission_version": 0, "submitted_at": nil, "submission_request_sha256": "", "submission_connection_sha256": ""}, false},
		{"request-drift", 3, map[string]any{"submission_request_sha256": strings.Repeat("a", 64)}, false},
		{"connection-drift", 3, map[string]any{"submission_connection_sha256": strings.Repeat("b", 64)}, false},
	} {
		for _, first := range []string{"poll", "sync"} {
			t.Run(tc.name+"/"+first+"-first", func(t *testing.T) {
				db := setupProcurementTestDB(t)
				order := createProcTestOrder(t, db, "LOCAL-MUSE", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
				if err := db.Model(&order.Items[0]).Updates(map[string]any{"quantity": 3, "unit_price": 9, "total_price": 27}).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Model(order).Updates(map[string]any{"original_amount": 27, "total_amount": 27}).Error; err != nil {
					t.Fatal(err)
				}
				connections := newTestSiteConnectionService(db, "test-key", t.TempDir())
				conn, err := connections.Create(siteconnectionapp.CreateInput{
					Name: "NewZoe", BaseURL: "https://shop.newzoe.cloud", ApiKey: "test-key",
					ApiSecret: "test-secret", Protocol: constants.ConnectionProtocolNewzoe,
				})
				if err != nil {
					t.Fatal(err)
				}
				pm := &mappingdomain.Mapping{ConnectionID: conn.ID, LocalProductID: 1, UpstreamProductID: 21, IsActive: true}
				if err := db.Create(pm).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Create(&mappingdomain.SKUMapping{ProductMappingID: pm.ID, LocalSKUID: 1, UpstreamSKUID: 21, UpstreamIsActive: true}).Error; err != nil {
					t.Fatal(err)
				}

				supplier := mockMuseSupplier(t, order.OrderNo, tc.quantity)
				svc := newTestProcurementService(db, connections)
				if err := svc.CreateForOrder(order.ID); err != nil {
					t.Fatal(err)
				}
				proc, err := svc.GetByLocalOrderNo(order.OrderNo)
				if err != nil || proc == nil {
					t.Fatalf("no procurement: %v", err)
				}
				if err := svc.SubmitToUpstream(proc.ID); err != nil {
					t.Fatal(err)
				}
				if tc.changes != nil {
					if err := db.Model(proc).Updates(tc.changes).Error; err != nil {
						t.Fatal(err)
					}
				}
				poll := func() {
					if err := svc.PollUpstreamStatus(proc.ID); err != nil {
						t.Fatal(err)
					}
				}
				firstCheck, secondCheck := poll, svc.SyncAcceptedOrders
				if first == "sync" {
					firstCheck, secondCheck = secondCheck, firstCheck
				}
				for _, check := range []func(){firstCheck, secondCheck} {
					check()
					// A previously in-flight poll cannot publish after the receipt is held.
					if !tc.deliver {
						if err := svc.HandleUpstreamCallback(proc.ID, "delivered", nil); err != nil {
							t.Fatal(err)
						}
					}
					if err := svc.SubmitToUpstream(proc.ID); err == nil || supplier.submits != 1 {
						t.Fatalf("purchase replay risk: submits=%d, err=%v", supplier.submits, err)
					}
					var results []fulfillmentdomain.Fulfillment
					if err := db.Unscoped().Where("order_id = ?", order.ID).Find(&results).Error; err != nil {
						t.Fatal(err)
					}
					var local orderdomain.Order
					if err := db.First(&local, order.ID).Error; err != nil {
						t.Fatal(err)
					}
					current, err := svc.GetByLocalOrderNo(order.OrderNo)
					if err != nil || current == nil || current.UpstreamOrderNo != "NZ-MUSE" {
						t.Fatalf("lost supplier receipt: %v", err)
					}
					if !tc.deliver {
						if len(results) != 0 || local.Status != constants.OrderStatusFulfilling ||
							current.Status != constants.ProcurementStatusUncertain || current.UpstreamPayload != "" || current.SubmissionFulfillment != "" {
							t.Fatalf("unsafe delivery: local=%s procurement=%s count=%d", local.Status, current.Status, len(results))
						}
						continue
					}
					want := supplier.payload
					if supplier.deliveries != 1 || len(results) != 1 ||
						results[0].Status != constants.FulfillmentStatusDelivered || results[0].Payload != want || current.UpstreamPayload != want ||
						local.Status != constants.OrderStatusDelivered || current.Status != constants.ProcurementStatusFulfilled {
						t.Fatalf("expected one Muse delivery without instructions: local=%s procurement=%s fetches=%d count=%d", local.Status, current.Status, supplier.deliveries, len(results))
					}
				}
			})
		}
	}
}

type museSupplier struct {
	submits, deliveries int
	payload             string
}

func mockMuseSupplier(t *testing.T, orderNo string, quantity int) *museSupplier {
	t.Helper()
	accounts := []string{
		"a@example.com | https://generator.email/a@example.com",
		"b@example.com | https://generator.email/b@example.com",
		"c@example.com | https://generator.email/c@example.com",
	}
	items := append([]string{
		"You can use https://generator.email/inbox6/ with the email address to quickly view the verification code.",
		"For example: https://generator.email/inbox6/demo@example.com  ",
		"Replace demo@example.com with the email address you obtained.",
	}, accounts[:quantity]...)
	supplier := &museSupplier{payload: strings.Join(accounts, "\n")}
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = newZoeTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "shop.newzoe.cloud" {
			t.Fatalf("unexpected host %s", r.URL.Host)
		}
		var body string
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/orders":
			supplier.submits++
			var request struct {
				ProductID     uint   `json:"product_id"`
				Quantity      int    `json:"quantity"`
				PaymentMethod string `json:"payment_method"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatal(err)
			}
			if request.ProductID != 21 || request.Quantity != 3 || request.PaymentMethod != "balance" || r.Header.Get("Idempotency-Key") != orderNo {
				t.Fatal("wrong Muse purchase or idempotency key")
			}
			body = `{"order":{"id":"NZ-MUSE","status":"processing","payment_received":true,"amount":"15.00","currency":"CNY","quantity":3}}`
		case "GET /api/v1/orders/NZ-MUSE":
			body = fmt.Sprintf(`{"order":{"id":"NZ-MUSE","status":"completed","payment_received":true,"fulfilled":true,"product":{"id":21},"amount":"15.00","currency":"CNY","quantity":%d}}`, quantity)
		case "GET /api/v1/orders/NZ-MUSE/delivery":
			supplier.deliveries++
			encoded, err := json.Marshal(items)
			if err != nil {
				t.Fatal(err)
			}
			body = fmt.Sprintf(`{"delivery":{"available":true,"status":"completed","type":"automatic","items":%s,"content":%q}}`, encoded, strings.Join(items, "\n"))
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"ok":true,"data":` + body + `}`)), Request: r}, nil
	})
	return supplier
}

func TestLegacyOrdersIgnoreDelayedAutomation(t *testing.T) {
	for _, old := range []string{"root", "child", "both"} {
		t.Run(old, func(t *testing.T) {
			db := setupProcurementTestDB(t)
			svc := newTestProcurementService(db, newTestSiteConnectionService(db, "test-key", t.TempDir()))
			root := createProcTestOrder(t, db, "OLD", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
			child := createProcTestOrder(t, db, "OLD-1", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
			if err := db.Model(child).Update("parent_id", root.ID).Error; err != nil {
				t.Fatal(err)
			}
			for key, id := range map[string]uint{"root": root.ID, "child": child.ID} {
				if key == old || old == "both" {
					if err := db.Exec("UPDATE orders SET delivery_version = 0 WHERE id = ?", id).Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			for _, id := range []uint{root.ID, child.ID} {
				if err := svc.CreateForOrder(id); err != nil {
					t.Fatal(err)
				}
			}
			var count int64
			if err := db.Model(&ProcurementOrder{}).Count(&count).Error; err != nil || count != 0 {
				t.Fatal("created a historical procurement")
			}
			proc := createTestProcurementOrder(t, db, 1, child.ID, child.OrderNo, "pending")
			if err := svc.SubmitToUpstream(proc.ID); err != nil {
				t.Fatal(err)
			}
			current, err := svc.GetByLocalOrderNo(child.OrderNo)
			if err != nil || current.Status != "pending" || current.SubmittedAt != nil || current.RetryCount != 0 {
				t.Fatal("legacy purchase changed")
			}
			if err := db.Model(proc).Updates(map[string]any{"status": "accepted", "upstream_order_no": "OLD-UPSTREAM", "submission_fulfillment": ""}).Error; err != nil {
				t.Fatal(err)
			}
			if err := svc.PollUpstreamStatus(proc.ID); err != nil {
				t.Fatal(err)
			}
			svc.SyncAcceptedOrders()
			if err := svc.HandleUpstreamCallback(proc.ID, "delivered", nil); err != nil {
				t.Fatal(err)
			}
			current, err = svc.GetByLocalOrderNo(child.OrderNo)
			if err != nil || current.Status != "accepted" || current.RetryCount != 0 {
				t.Fatal("legacy receipt changed")
			}
			if err := db.Model(&fulfillmentdomain.Fulfillment{}).Count(&count).Error; err != nil || count != 0 {
				t.Fatal("legacy delivery created")
			}
		})
	}
}
