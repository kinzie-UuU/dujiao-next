package queueadapter

import (
	"time"

	procurementcontract "uuuaigc.com/api/internal/modules/procurement/contract"
	"uuuaigc.com/api/internal/queue"

	"github.com/hibiken/asynq"
)

type Client interface {
	EnqueueProcurementSubmit(payload queue.ProcurementSubmitPayload, opts ...asynq.Option) error
	EnqueueProcurementPollStatus(payload queue.ProcurementPollStatusPayload, delay time.Duration) error
}

type Enqueuer struct{ client Client }

var _ procurementcontract.Enqueuer = (*Enqueuer)(nil)

func New(client Client) procurementcontract.Enqueuer {
	if client == nil {
		return nil
	}
	return &Enqueuer{client: client}
}

func (e *Enqueuer) EnqueueSubmit(orderID uint) error {
	return e.client.EnqueueProcurementSubmit(queue.ProcurementSubmitPayload{ProcurementOrderID: orderID})
}

func (e *Enqueuer) EnqueuePoll(orderID uint, delay time.Duration) error {
	return e.client.EnqueueProcurementPollStatus(queue.ProcurementPollStatusPayload{ProcurementOrderID: orderID}, delay)
}
