package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"uuuaigc.com/api/internal/logger"
	mappingcontract "uuuaigc.com/api/internal/modules/catalog/mapping/contract"
	backupservice "uuuaigc.com/api/internal/modules/procurement/backupservice"
	backupgormstore "uuuaigc.com/api/internal/modules/procurement/backupservice/infrastructure/gormstore"
	"uuuaigc.com/api/internal/platform/database/gormdb"
	"uuuaigc.com/api/internal/queue"

	"github.com/hibiken/asynq"
)

// handleUpstreamSyncStock 处理上游库存同步任务。
func (c *Consumer) handleUpstreamSyncStock(_ context.Context, task *asynq.Task) error {
	if c == nil || c.ProductMappingService == nil {
		logger.Debugw("worker_upstream_sync_stock_skip_nil", "consumer_nil", c == nil)
		return nil
	}
	cfg, _ := c.SettingService.GetUpstreamSyncConfig("5m")
	return stockSyncResult(task, c.ProductMappingService.SyncAllStock(cfg))
}

func stockSyncResult(task *asynq.Task, err error) error {
	if err == nil {
		return nil
	}
	if task != nil && task.Type() == queue.TaskUpstreamSyncStock && len(task.Payload()) == 0 && reportStockHolds(err) {
		// Revalidate at the next scheduled sync. Immediate whole-catalog
		// retries cannot correct an unchanged supplier contract or price.
		return nil
	}
	logger.Warnw("worker_upstream_sync_stock_failed", "error", err)
	return err
}

// errors.As alone would consume unrelated failures in the same sync.
func reportStockHolds(err error) bool {
	switch e := err.(type) {
	case interface{ Unwrap() []error }:
		children := e.Unwrap()
		onlyHolds := len(children) > 0
		for _, child := range children {
			if !reportStockHolds(child) {
				onlyHolds = false
			}
		}
		return onlyHolds
	case *mappingcontract.StockHold:
		if e.CanAwaitNextSync() {
			logger.Warnw("worker_upstream_stock_hold", "product_id", e.ProductID, "reason", e.Reason)
			return true
		}
	}
	return false
}

// handleProcurementSubmit 处理采购单提交上游任务。
func (c *Consumer) handleProcurementSubmit(_ context.Context, task *asynq.Task) error {
	if c == nil || task == nil || c.ProcurementOrderService == nil {
		logger.Debugw("worker_procurement_submit_skip_nil")
		return nil
	}
	var payload queue.ProcurementSubmitPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		logger.Warnw("worker_procurement_submit_unmarshal_failed", "error", err)
		return err
	}
	if payload.ProcurementOrderID == 0 {
		return nil
	}
	if err := c.ProcurementOrderService.SubmitToUpstream(payload.ProcurementOrderID); err != nil {
		logger.Warnw("worker_procurement_submit_failed",
			"procurement_order_id", payload.ProcurementOrderID,
			"error", err,
		)
		return err
	}
	return nil
}

// handleProcurementPollStatus 处理采购单轮询上游状态任务。
func (c *Consumer) handleProcurementPollStatus(_ context.Context, task *asynq.Task) error {
	if c == nil || task == nil || c.ProcurementOrderService == nil {
		logger.Debugw("worker_procurement_poll_skip_nil")
		return nil
	}
	var payload queue.ProcurementPollStatusPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		logger.Warnw("worker_procurement_poll_unmarshal_failed", "error", err)
		return err
	}
	if payload.ProcurementOrderID == 0 {
		return nil
	}
	if err := c.ProcurementOrderService.PollUpstreamStatus(payload.ProcurementOrderID); err != nil {
		logger.Warnw("worker_procurement_poll_failed",
			"procurement_order_id", payload.ProcurementOrderID,
			"error", err,
		)
		return err
	}
	return nil
}

// handleProcurementSyncAccepted 处理 accepted 采购单的定时巡检任务。
func (c *Consumer) handleProcurementSyncAccepted(_ context.Context, _ *asynq.Task) error {
	if c == nil || c.ProcurementOrderService == nil {
		logger.Debugw("worker_procurement_sync_accepted_skip_nil")
		return nil
	}
	c.ProcurementOrderService.SyncAcceptedOrders()
	return nil
}

// handleDownstreamCallback 处理下游回调发送任务。
func (c *Consumer) handleDownstreamCallback(ctx context.Context, task *asynq.Task) error {
	if c == nil || task == nil || c.DownstreamCallbackService == nil {
		logger.Debugw("worker_downstream_callback_skip_nil")
		return nil
	}
	var payload queue.DownstreamCallbackPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		logger.Warnw("worker_downstream_callback_unmarshal_failed", "error", err)
		return err
	}
	if payload.DownstreamOrderRefID == 0 {
		return nil
	}
	if err := c.DownstreamCallbackService.SendCallback(ctx, payload.DownstreamOrderRefID); err != nil {
		logger.Warnw("worker_downstream_callback_failed",
			"ref_id", payload.DownstreamOrderRefID,
			"error", err,
		)
		return err
	}
	return nil
}

func (c *Consumer) handleProcurementRetryPending(_ context.Context, _ *asynq.Task) error {
	if c == nil || c.ProcurementOrderService == nil {
		return nil
	}
	return c.ProcurementOrderService.RetryPendingSubmissions()
}

// handleBackupProcurementSubmit runs the fail-closed Fang backup purchase worker.
// Gate closed, inactive connection, or unverified delivery contracts all refuse purchase/delivery.
func (c *Consumer) handleBackupProcurementSubmit(ctx context.Context, task *asynq.Task) error {
	if c == nil || task == nil || c.SiteConnectionService == nil || gormdb.DB == nil {
		logger.Warnw("worker_backup_procurement_submit_unavailable")
		return errors.New("backup procurement worker unavailable")
	}
	var payload queue.BackupProcurementSubmitPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil || payload.ClaimID == 0 {
		logger.Warnw("worker_backup_procurement_submit_invalid_payload")
		return fmt.Errorf("backup procurement invalid payload: %w", asynq.SkipRetry)
	}
	store := &backupgormstore.ReceiptStore{
		DB: gormdb.DB,
		Controller: &backupgormstore.Controller{
			DB:      gormdb.DB,
			Decrypt: c.SiteConnectionService.DecryptSecret,
			Policy:  backupgormstore.StructuralPolicy,
		},
	}
	if err := (backupservice.Worker{Store: store}).Run(ctx, payload.ClaimID); err != nil {
		logger.Warnw("worker_backup_procurement_submit_failed", "claim_id", payload.ClaimID, "error", err)
		if errors.Is(err, backupservice.ErrDeferred) {
			// Gate closed (still Claimed) or delivery-only resume after a saved receipt.
			return err
		}
		// Uncertain / denied / missing deps: never replay PurchaseOnce.
		return fmt.Errorf("backup procurement terminal: %w", asynq.SkipRetry)
	}
	return nil
}
