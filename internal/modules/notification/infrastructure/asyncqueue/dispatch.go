package asyncqueue

import (
	"uuuaigc.com/api/internal/modules/notification/contract"
	"uuuaigc.com/api/internal/queue"

	"github.com/hibiken/asynq"
)

type Client struct {
	queue *queue.Client
}

func New(client *queue.Client) *Client {
	return &Client{queue: client}
}

func (c *Client) EnqueueNotificationDispatch(payload queue.NotificationDispatchPayload, maxRetry int) error {
	if c == nil || c.queue == nil {
		return nil
	}
	if maxRetry < 0 {
		maxRetry = 0
	}
	return c.queue.EnqueueNotificationDispatch(payload, asynq.MaxRetry(maxRetry))
}

var _ contract.DispatchQueue = (*Client)(nil)
