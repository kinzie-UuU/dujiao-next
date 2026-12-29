package queueadapter

import (
	"errors"
	"fmt"
	"testing"

	"github.com/dujiao-next/internal/queue"
	"github.com/hibiken/asynq"
)

func TestAutoFulfillmentQueueRetry(t *testing.T) {
	lost := errors.New("lost acknowledgement")
	conflict := fmt.Errorf("asynq: %w", asynq.ErrTaskIDConflict)
	for _, tc := range []struct {
		name     string
		attempts []error
		want     error
	}{
		{"success", []error{nil}, nil},
		{"accepted", []error{conflict}, nil},
		{"retry", []error{lost, nil}, nil},
		{"already queued", []error{lost, conflict}, nil},
		{"persistent error", []error{lost, lost}, lost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 0
			err := enqueueAutoFulfill(42, func(payload queue.OrderAutoFulfillPayload, opts ...asynq.Option) error {
				if payload.OrderID != 42 || len(opts) != 2 || opts[0].Type() != asynq.TaskIDOpt || opts[0].Value() != "order-auto-42" || opts[1].Value() != 3 {
					t.Fatal("changed order identity or retry policy")
				}
				if n >= len(tc.attempts) {
					t.Fatal("unexpected enqueue")
				}
				n++
				return tc.attempts[n-1]
			})
			if n != len(tc.attempts) || !errors.Is(err, tc.want) {
				t.Fatalf("attempts=%d error=%v", n, err)
			}
		})
	}
}
