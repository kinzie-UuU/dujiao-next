package consumer

import (
	"strings"
	"testing"
	fulfillmentdomain "uuuaigc.com/api/internal/modules/fulfillment/domain"
	orderdomain "uuuaigc.com/api/internal/modules/order/domain"
)

func TestCustomerDeliveryOmitsUpstreamReference(t *testing.T) {
	f := &fulfillmentdomain.Fulfillment{Type: "manual", Payload: "credential\n上游订单：PRIVATE"}
	for _, o := range []*orderdomain.Order{{Fulfillment: f}, {Children: []orderdomain.Order{{OrderNo: "DJLOCAL", Fulfillment: f}}}} {
		got := buildOrderFulfillmentEmailPayload(o)
		if strings.Contains(got, "PRIVATE") || !strings.Contains(got, "credential") {
			t.Fatalf("customer output=%q", got)
		}
	}
	if !strings.Contains(f.Payload, "PRIVATE") {
		t.Fatal("stored receipt mutated")
	}
}
