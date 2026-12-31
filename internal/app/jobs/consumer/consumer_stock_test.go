package consumer

import (
	"errors"
	"testing"

	"github.com/hibiken/asynq"
	mappingcontract "uuuaigc.com/api/internal/modules/catalog/mapping/contract"
	"uuuaigc.com/api/internal/queue"
)

func TestStockSyncOnlyDefersKnownHoldsOnScheduledTask(t *testing.T) {
	task := queue.NewUpstreamSyncStockTask()
	hold := &mappingcontract.StockHold{ProductID: 1, Reason: mappingcontract.HoldDeliveryContract}
	closed := errors.Join(errors.Join(hold, &mappingcontract.StockHold{ProductID: 2, Reason: mappingcontract.HoldProductMissing}),
		&mappingcontract.StockHold{ProductID: 3, Reason: mappingcontract.HoldPriceCap})
	if stockSyncResult(task, closed) != nil {
		t.Fatal("confirmed holds would schedule redundant immediate retries")
	}
	transient := errors.New("transport failed")
	for _, problem := range []error{transient, errors.New(hold.Error()), mappingcontract.ErrUpstreamStockInsufficient,
		errors.Join(hold, transient), errors.Join(transient, closed), &mappingcontract.StockHold{ProductID: 1, Reason: "unknown"}} {
		if stockSyncResult(task, problem) != problem {
			t.Fatalf("retry lost: %v", problem)
		}
	}
	for _, other := range []*asynq.Task{nil, asynq.NewTask("different", nil), asynq.NewTask(queue.TaskUpstreamSyncStock, []byte("{}"))} {
		if stockSyncResult(other, closed) != closed {
			t.Fatal("unreviewed job was acknowledged")
		}
	}
}
