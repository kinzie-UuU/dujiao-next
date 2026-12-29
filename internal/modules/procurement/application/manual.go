package application

import (
	"context"
	"fmt"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
)

// RetryManual 手动重试失败的采购单
func (s *Service) RetryManual(id uint) error {
	procOrder, err := s.procRepo.GetByID(id)
	if err != nil {
		return fmt.Errorf("load procurement order: %w", err)
	}
	if procOrder == nil {
		return procurementcontract.ErrNotFound
	}

	if procOrder.Status == constants.ProcurementStatusSubmitted || procOrder.Status == constants.ProcurementStatusUncertain || (procOrder.SubmissionVersion == 0 && (procOrder.Status == "pending" || procOrder.Status == "failed" || procOrder.Status == "rejected")) {
		return procurementcontract.ErrStatusInvalid
	}

	if procOrder.UpstreamOrderID == 0 && procOrder.UpstreamOrderNo != "" {
		// This supplier has already accepted and charged this order.
		return procurementcontract.ErrStatusInvalid
	}
	if procOrder.SubmissionVersion != 1 || procOrder.SubmittedAt != nil || procOrder.SubmissionRequestSHA256 != "" || (procOrder.Status != "failed" && procOrder.Status != "rejected") {
		return procurementcontract.ErrStatusInvalid
	}

	local, err := s.deliveryOrder(procOrder.LocalOrderID)
	if err != nil {
		return err
	}
	if local == nil {
		return procurementcontract.ErrStatusInvalid
	}
	now := time.Now()
	updates := map[string]interface{}{
		"retry_count":   0,
		"next_retry_at": nil,
		"error_message": "",
		"updated_at":    now,
	}
	reset, err := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusPending, updates)
	if err != nil {
		return fmt.Errorf("reset procurement status: %w", err)
	}
	if !reset {
		return procurementcontract.ErrStatusInvalid
	}

	logger.Infow("procurement_manual_retry",
		"procurement_order_id", procOrder.ID,
	)

	return s.enqueuePending(procOrder)
}

// CancelManual 手动取消采购单
func (s *Service) CancelManual(id uint) error {
	procOrder, err := s.procRepo.GetByID(id)
	if err != nil {
		return fmt.Errorf("load procurement order: %w", err)
	}
	if procOrder == nil {
		return procurementcontract.ErrNotFound
	}

	if procOrder.Status == constants.ProcurementStatusSubmitted || procOrder.Status == constants.ProcurementStatusUncertain || (procOrder.SubmissionVersion == 0 && (procOrder.Status == "pending" || procOrder.Status == "failed" || procOrder.Status == "rejected")) {
		return procurementcontract.ErrStatusInvalid
	}

	// 已交付/已退款的不能取消
	if procOrder.Status == constants.ProcurementStatusFulfilled ||
		procOrder.Status == constants.ProcurementStatusCompleted ||
		procOrder.Status == constants.ProcurementStatusPartiallyRefunded ||
		procOrder.Status == constants.ProcurementStatusRefunded ||
		procOrder.Status == constants.ProcurementStatusCanceled {
		return procurementcontract.ErrStatusInvalid
	}

	// 已被上游接受：尝试取消上游订单
	if procOrder.Status == "accepted" && procOrder.UpstreamOrderID == 0 && procOrder.UpstreamOrderNo != "" {
		// Number-based NewZoe orders have no cancellation endpoint. Keep polling.
		return procurementcontract.ErrStatusInvalid
	}
	if procOrder.Status == "accepted" && procOrder.UpstreamOrderID > 0 {
		connection, err := s.connections.Open(procOrder.ConnectionID)
		if err == nil && connection != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if cancelErr := connection.CancelOrder(ctx, procOrder.UpstreamOrderID); cancelErr != nil {
				logger.Warnw("procurement_cancel_upstream_failed",
					"procurement_order_id", procOrder.ID,
					"upstream_order_id", procOrder.UpstreamOrderID,
					"error", cancelErr,
				)
			}
		}
	}

	now := time.Now()
	updates := map[string]interface{}{
		"error_message": "manually canceled",
		"updated_at":    now,
	}
	canceled, err := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusCanceled, updates)
	if err != nil {
		return fmt.Errorf("update procurement status: %w", err)
	}
	if !canceled {
		return procurementcontract.ErrStatusInvalid
	}

	logger.Infow("procurement_manual_cancel",
		"procurement_order_id", procOrder.ID,
	)
	return nil
}
