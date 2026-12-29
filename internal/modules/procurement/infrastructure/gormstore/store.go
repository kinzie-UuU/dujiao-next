package gormstore

import (
	"errors"
	"maps"
	"reflect"
	"time"

	"github.com/dujiao-next/internal/constants"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	backupstate "github.com/dujiao-next/internal/modules/procurement/backupstate"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	"github.com/dujiao-next/internal/modules/procurement/infrastructure/orderreader"
	securestoreserializer "github.com/dujiao-next/internal/securestore/serializer"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

type Store struct {
	db *gorm.DB
}

var _ procurementcontract.Repository = (*Store)(nil)

func New(db *gorm.DB) *Store { return &Store{db: db} }

func (s *Store) GetByID(id uint) (*procurementdomain.Order, error) {
	var order procurementdomain.Order
	if err := preloadProcurement(s.active()).First(&order, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if err := s.attachLocalOrder(&order); err != nil {
		return nil, err
	}
	return &order, nil
}

func (s *Store) GetByLocalOrderID(localOrderID uint) (*procurementdomain.Order, error) {
	// Include soft-deleted history: deleting visibility never licenses a new purchase.
	var order procurementdomain.Order
	if err := s.db.Unscoped().Where("local_order_id = ?", localOrderID).First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &order, nil
}

func (s *Store) GetByLocalOrderNo(localOrderNo string) (*procurementdomain.Order, error) {
	return s.first("local_order_no = ?", localOrderNo)
}

func (s *Store) first(query string, argument any) (*procurementdomain.Order, error) {
	var order procurementdomain.Order
	if err := preloadProcurement(s.active().Where(query, argument)).First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if err := s.attachLocalOrder(&order); err != nil {
		return nil, err
	}
	return &order, nil
}

func (s *Store) Create(order *procurementdomain.Order) error {
	return s.db.Omit(clause.Associations).Create(order).Error
}

func (s *Store) UpdateStatus(id uint, fromStatus, toStatus string, updates map[string]interface{}) (bool, error) {
	if _, receipt := updates["upstream_order_no"]; receipt {
		var changed bool
		err := s.db.Transaction(func(tx *gorm.DB) error {
			var proc procurementdomain.Order
			if err := tx.First(&proc, id).Error; err != nil {
				return err
			}
			// Serialize every receipt binding by supplier connection, including normal
			// responses and administrator reconciliation, before checking uniqueness.
			if err := tx.Table("site_connections").Where("id = ?", proc.ConnectionID).UpdateColumn("updated_at", gorm.Expr("updated_at")).Error; err != nil {
				return err
			}
			var connection struct{ ID uint }
			if err := tx.Table("site_connections").Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", proc.ConnectionID).Take(&connection).Error; err != nil {
				return err
			}
			var count int64
			number, _ := updates["upstream_order_no"].(string)
			upstreamID, _ := updates["upstream_order_id"].(uint)
			if err := tx.Model(&procurementdomain.Order{}).Where("connection_id = ? AND id <> ? AND ((upstream_order_no <> '' AND upstream_order_no = ?) OR (upstream_order_id > 0 AND upstream_order_id = ?))", proc.ConnectionID, id, number, upstreamID).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return errors.New("supplier receipt already belongs to another procurement")
			}
			var err error
			changed, err = (&Store{db: tx}).updateStatus(id, fromStatus, toStatus, updates)
			return err
		})
		return changed, err
	}
	return s.updateStatus(id, fromStatus, toStatus, updates)
}

func (s *Store) updateStatus(id uint, fromStatus, toStatus string, updates map[string]interface{}) (bool, error) {
	if updates == nil {
		updates = map[string]interface{}{}
	}
	// Map updates bypass GORM field serializers. Serialize the fulfillment material
	// before it reaches the SQL driver (including refund callback updates).
	for _, field := range []string{"upstream_payload", "submission_fulfillment"} {
		payload, ok := updates[field]
		if !ok {
			continue
		}
		updates = maps.Clone(updates)
		codec, registered := schema.GetSerializer(securestoreserializer.StringSerializerName)
		if !registered {
			return false, errors.New("secure string serializer unavailable")
		}
		value, err := codec.Value(s.db.Statement.Context, nil, reflect.Value{}, payload)
		if err != nil {
			return false, err
		}
		updates[field] = value
	}
	updates["status"] = toStatus
	result := s.db.Model(&procurementdomain.Order{}).
		Where("id = ? AND deleted_at IS NULL AND status = ?", id, fromStatus).
		Updates(updates)
	return result.RowsAffected == 1, result.Error
}

func (s *Store) List(filter procurementcontract.ListFilter) ([]procurementdomain.Order, int64, error) {
	query := applyFilter(s.active().Model(&procurementdomain.Order{}), filter)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	query = preloadProcurement(query.Order("created_at DESC"))
	if filter.Page > 0 && filter.PageSize > 0 {
		query = query.Offset((filter.Page - 1) * filter.PageSize).Limit(filter.PageSize)
	}
	var orders []procurementdomain.Order
	if err := query.Find(&orders).Error; err != nil {
		return nil, 0, err
	}
	if err := s.attachLocalOrders(orders); err != nil {
		return nil, 0, err
	}
	return orders, total, nil
}

func (s *Store) StatsByStatus(filter procurementcontract.ListFilter) (map[string]int64, error) {
	filter.Status = ""
	type row struct {
		Status string
		Count  int64
	}
	var rows []row
	query := applyFilter(s.active().Model(&procurementdomain.Order{}), filter)
	if err := query.Select("status, COUNT(*) as count").Group("status").Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make(map[string]int64, len(rows))
	for _, item := range rows {
		result[item.Status] = item.Count
	}
	return result, nil
}

func (s *Store) ListByConnectionAndTimeRange(connectionID uint, start, end time.Time) ([]procurementdomain.Order, error) {
	var orders []procurementdomain.Order
	query := preloadProcurement(s.active().Where(
		"connection_id = ? AND created_at >= ? AND created_at <= ?",
		connectionID, start, end,
	))
	if err := query.Find(&orders).Error; err != nil {
		return nil, err
	}
	if err := s.attachLocalOrders(orders); err != nil {
		return nil, err
	}
	return orders, nil
}

func (s *Store) active() *gorm.DB {
	return s.db.Where("procurement_orders.deleted_at IS NULL")
}

func preloadProcurement(query *gorm.DB) *gorm.DB {
	return query.Preload("Connection", "deleted_at IS NULL")
}

func applyFilter(query *gorm.DB, filter procurementcontract.ListFilter) *gorm.DB {
	if filter.ConnectionID > 0 {
		query = query.Where("connection_id = ?", filter.ConnectionID)
	}
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	if filter.LocalOrderNo != "" {
		query = query.Where("local_order_no = ?", filter.LocalOrderNo)
	}
	if filter.UpstreamOrderNo != "" {
		query = query.Where("upstream_order_no = ?", filter.UpstreamOrderNo)
	}
	if filter.CreatedFrom != nil {
		query = query.Where("created_at >= ?", *filter.CreatedFrom)
	}
	if filter.CreatedTo != nil {
		query = query.Where("created_at <= ?", *filter.CreatedTo)
	}
	return query
}

func (s *Store) attachLocalOrder(order *procurementdomain.Order) error {
	if order == nil || order.LocalOrderID == 0 {
		return nil
	}
	var local orderdomain.Order
	if err := s.db.
		Where("orders.deleted_at IS NULL").
		Preload("Items", "deleted_at IS NULL").
		First(&local, order.LocalOrderID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	snapshot := orderreader.MapOrder(local)
	order.LocalOrder = &snapshot
	return nil
}

func (s *Store) attachLocalOrders(orders []procurementdomain.Order) error {
	if len(orders) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(orders))
	for i := range orders {
		if orders[i].LocalOrderID > 0 {
			ids = append(ids, orders[i].LocalOrderID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var locals []orderdomain.Order
	if err := s.db.
		Where("orders.deleted_at IS NULL AND id IN ?", ids).
		Preload("Items", "deleted_at IS NULL").
		Find(&locals).Error; err != nil {
		return err
	}
	byID := make(map[uint]procurementdomain.LocalOrder, len(locals))
	for i := range locals {
		byID[locals[i].ID] = orderreader.MapOrder(locals[i])
	}
	for i := range orders {
		if snapshot, ok := byID[orders[i].LocalOrderID]; ok {
			snapshot := snapshot
			orders[i].LocalOrder = &snapshot
		}
	}
	return nil
}

// BeginSubmission durably claims the only permitted outbound attempt while holding
// the same parent/order fence as refunds. No network I/O occurs in this transaction.
func (s *Store) BeginSubmission(id uint, fromStatus, requestSHA256, connectionSHA256 string, at time.Time) (bool, error) {
	claimed := false
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var proc procurementdomain.Order
		if err := tx.First(&proc, id).Error; err != nil {
			return err
		}
		var snapshot orderdomain.Order
		if err := tx.First(&snapshot, proc.LocalOrderID).Error; err != nil {
			return err
		}
		rootID := snapshot.ID
		if snapshot.ParentID != nil {
			rootID = *snapshot.ParentID
		}
		if tx.Dialector.Name() == "sqlite" {
			if err := tx.Model(&orderdomain.Order{}).Where("id = ?", rootID).UpdateColumn("updated_at", gorm.Expr("updated_at")).Error; err != nil {
				return err
			}
		}
		var parent orderdomain.Order
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&parent, rootID).Error; err != nil {
			return err
		}
		var order orderdomain.Order
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, proc.LocalOrderID).Error; err != nil {
			return err
		}
		if order.DeliveryVersion != 1 || parent.DeliveryVersion != 1 || order.DeletedAt != nil || parent.DeletedAt != nil || (order.Status != constants.OrderStatusPaid && order.Status != constants.OrderStatusFulfilling) || (parent.Status != constants.OrderStatusPaid && parent.Status != constants.OrderStatusFulfilling && parent.Status != constants.OrderStatusPartiallyDelivered && parent.Status != constants.OrderStatusPartiallyRefunded) || order.RefundedAmount.IsPositive() {
			return procurementcontract.ErrStatusInvalid
		}
		// The backup reservation shares the root-order lock. Once any backup
		// claim exists, the primary may never submit for the same local order.
		// A durable not_sent terminal record proves no POST was permitted.
		var backupCount int64
		if err := tx.Model(&backupstate.Claim{}).Where("local_order_id = ? AND NOT (state = ? AND submitted_at IS NULL AND request_sha256 = '' AND connection_sha256 = '')", proc.LocalOrderID, backupstate.NotSent).Count(&backupCount).Error; err != nil {
			return err
		}
		if backupCount != 0 {
			return procurementcontract.ErrStatusInvalid
		}
		result := tx.Model(&procurementdomain.Order{}).Where("id = ? AND deleted_at IS NULL AND status = ? AND submission_version = 1 AND submission_request_sha256 = '' AND submitted_at IS NULL", id, fromStatus).Updates(map[string]interface{}{"status": constants.ProcurementStatusSubmitted, "submission_request_sha256": requestSHA256, "submission_connection_sha256": connectionSHA256, "submitted_at": at, "next_retry_at": nil, "error_message": "Upstream submission in progress; reconcile if receipt is unavailable", "updated_at": at})
		claimed = result.RowsAffected == 1
		return result.Error
	})
	return claimed, err
}

// Only durable, never-submitted purchases may be dispatched again. The same
// predicate is evaluated during the claim, not just when taking the snapshot.
func (s *Store) dispatchable(at time.Time) *gorm.DB {
	return s.db.Model(&procurementdomain.Order{}).
		Where("procurement_orders.deleted_at IS NULL AND submission_version = 1 AND status IN ?", []string{"pending", "failed"}).
		Where("submitted_at IS NULL AND submission_request_sha256 = '' AND submission_connection_sha256 = '' AND upstream_order_id = 0 AND upstream_order_no = ''").
		Where("(next_retry_at <= ?) OR (next_retry_at IS NULL AND updated_at <= ?)", at, at.Add(-time.Minute)).
		Where(`EXISTS (SELECT 1 FROM orders o WHERE o.id = procurement_orders.local_order_id AND o.deleted_at IS NULL
   AND o.delivery_version = 1 AND o.status IN ('paid','fulfilling') AND o.refunded_amount = 0
   AND (o.parent_id IS NULL OR EXISTS (SELECT 1 FROM orders p WHERE p.id = o.parent_id AND p.deleted_at IS NULL
     AND p.delivery_version = 1 AND p.status IN ('paid','fulfilling','partially_delivered','partially_refunded'))))`)
}

func (s *Store) ListDispatchable(at time.Time, limit int) ([]procurementdomain.Order, error) {
	var orders []procurementdomain.Order
	err := s.dispatchable(at).Order("id ASC").Limit(limit).Find(&orders).Error
	return orders, err
}

// A five-minute lease survives worker crashes, Redis loss and an ambiguous
// enqueue response. Duplicate queue tasks remain fenced by BeginSubmission.
func (s *Store) ClaimDispatch(id uint, at time.Time) (bool, error) {
	result := s.dispatchable(at).Where("procurement_orders.id = ?", id).Updates(map[string]interface{}{
		"next_retry_at": at.Add(5 * time.Minute), "updated_at": at,
	})
	return result.RowsAffected == 1, result.Error
}
