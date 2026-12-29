package gormstore

import (
	"errors"
	"github.com/dujiao-next/internal/constants"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"gorm.io/gorm/clause"
	"time"

	mappingcontract "github.com/dujiao-next/internal/modules/catalog/mapping/contract"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	"github.com/dujiao-next/internal/persistence/gormutil"

	"gorm.io/gorm"
)

// MappingStore 是 Catalog 上游映射端口的 GORM 实现。
type MappingStore struct {
	db *gorm.DB
}

var _ mappingcontract.MappingRepository = (*MappingStore)(nil)

func NewMappingStore(db *gorm.DB) *MappingStore {
	return &MappingStore{db: db}
}

// WithTx 绑定事务
func (r *MappingStore) WithTx(tx *gorm.DB) *MappingStore {
	if tx == nil {
		return r
	}
	return NewMappingStore(tx)
}

// BindTx 将事务内 store 暴露为导入用例所需的窄写入端口。
func (r *MappingStore) BindTx(tx *gorm.DB) mappingcontract.MappingRepository {
	return r.WithTx(tx)
}

func (r *MappingStore) GetByID(id uint) (*mappingdomain.Mapping, error) {
	var m mappingdomain.Mapping
	if err := r.db.Where("product_mappings.deleted_at IS NULL").Preload("Connection", "deleted_at IS NULL").Preload("Product", "deleted_at IS NULL").First(&m, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (r *MappingStore) GetByLocalProductID(productID uint) (*mappingdomain.Mapping, error) {
	var m mappingdomain.Mapping
	if err := r.db.Where("deleted_at IS NULL AND local_product_id = ?", productID).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (r *MappingStore) GetByConnectionAndUpstreamID(connectionID, upstreamProductID uint) (*mappingdomain.Mapping, error) {
	var m mappingdomain.Mapping
	if err := r.db.Where("deleted_at IS NULL AND connection_id = ? AND upstream_product_id = ?", connectionID, upstreamProductID).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (r *MappingStore) Create(mapping *mappingdomain.Mapping) error {
	return r.db.Create(mapping).Error
}

func (r *MappingStore) Update(mapping *mappingdomain.Mapping) error {
	return r.db.Save(mapping).Error
}

func (r *MappingStore) Delete(id uint) error {
	return r.db.Model(&mappingdomain.Mapping{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Update("deleted_at", time.Now()).Error
}

// DeleteByLocalProduct 删除指定本地商品的所有映射及其 SKU 映射
func (r *MappingStore) DeleteByLocalProduct(productID uint) error {
	// 先删除关联的 SKU 映射
	if err := r.db.Where("product_mapping_id IN (?)",
		r.db.Model(&mappingdomain.Mapping{}).Select("id").Where("deleted_at IS NULL AND local_product_id = ?", productID),
	).Where("deleted_at IS NULL").Model(&mappingdomain.SKUMapping{}).Update("deleted_at", time.Now()).Error; err != nil {
		return err
	}
	return r.db.Model(&mappingdomain.Mapping{}).
		Where("deleted_at IS NULL AND local_product_id = ?", productID).
		Update("deleted_at", time.Now()).Error
}

func (r *MappingStore) List(filter mappingcontract.ListFilter) ([]mappingdomain.Mapping, int64, error) {
	var mappings []mappingdomain.Mapping
	var total int64

	q := r.db.Model(&mappingdomain.Mapping{}).Where("product_mappings.deleted_at IS NULL")
	if filter.ConnectionID > 0 {
		q = q.Where("connection_id = ?", filter.ConnectionID)
	}
	if filter.UpstreamStatus != "" {
		q = q.Where("upstream_status = ?", filter.UpstreamStatus)
	}
	if filter.ProductStatus == "active" {
		q = q.Where("product_mappings.is_active = ?", true)
	} else if filter.ProductStatus == "inactive" {
		q = q.Where("product_mappings.is_active = ?", false)
	}
	if filter.Search != "" {
		like := "%" + filter.Search + "%"
		condition, argCount := gormutil.BuildLocalizedLikeCondition(r.db, nil, []string{"title_json"})
		q = q.Where(
			"product_mappings.local_product_id IN (SELECT id FROM products WHERE deleted_at IS NULL AND ("+condition+"))",
			gormutil.RepeatLikeArgs(like, argCount)...,
		)
	}

	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	q = q.
		Preload("Connection", "deleted_at IS NULL").
		Preload("Product", "deleted_at IS NULL").
		Preload("Product.SKUs", "deleted_at IS NULL").
		Order("created_at DESC")
	if filter.Page > 0 && filter.PageSize > 0 {
		q = q.Offset((filter.Page - 1) * filter.PageSize).Limit(filter.PageSize)
	}

	if err := q.Find(&mappings).Error; err != nil {
		return nil, 0, err
	}

	return mappings, total, nil
}

func (r *MappingStore) ListActiveByConnection(connectionID uint) ([]mappingdomain.Mapping, error) {
	var mappings []mappingdomain.Mapping
	if err := r.db.Where("deleted_at IS NULL AND connection_id = ? AND is_active = ?", connectionID, true).Find(&mappings).Error; err != nil {
		return nil, err
	}
	return mappings, nil
}

func (r *MappingStore) ListAllActive() ([]mappingdomain.Mapping, error) {
	var mappings []mappingdomain.Mapping
	if err := r.db.Where("deleted_at IS NULL AND is_active = ?", true).Preload("Connection", "deleted_at IS NULL").Find(&mappings).Error; err != nil {
		return nil, err
	}
	return mappings, nil
}

func (r *MappingStore) ListByLocalProductIDs(productIDs []uint) ([]mappingdomain.Mapping, error) {
	if len(productIDs) == 0 {
		return nil, nil
	}
	var mappings []mappingdomain.Mapping
	if err := r.db.Where("deleted_at IS NULL AND local_product_id IN ?", productIDs).Find(&mappings).Error; err != nil {
		return nil, err
	}
	return mappings, nil
}

func (r *MappingStore) ListUpstreamIDsByConnection(connectionID uint) ([]uint, error) {
	var ids []uint
	if err := r.db.Model(&mappingdomain.Mapping{}).
		Where("deleted_at IS NULL AND connection_id = ?", connectionID).
		Pluck("upstream_product_id", &ids).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

type ReadOnlyBindingStore struct{ db *gorm.DB }

func NewReadOnlyBindingStore(db *gorm.DB) *ReadOnlyBindingStore { return &ReadOnlyBindingStore{db: db} }
func (s *ReadOnlyBindingStore) ListReadOnlyBindings(connectionID uint) ([]mappingdomain.ReadOnlyBinding, error) {
	rows := []mappingdomain.ReadOnlyBinding{}
	err := s.db.Where("connection_id = ?", connectionID).Order("id").Find(&rows).Error
	return rows, err
}
func (s *ReadOnlyBindingStore) GetReadOnlyBinding(id uint) (*mappingdomain.ReadOnlyBinding, error) {
	var row mappingdomain.ReadOnlyBinding
	if err := s.db.First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}
func (s *ReadOnlyBindingStore) StoreReadOnlyQuote(row *mappingdomain.ReadOnlyBinding) error {
	if row == nil || row.QuotedAt.IsZero() {
		return mappingcontract.ErrReadOnlyBindingInvalid
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		var old mappingdomain.ReadOnlyBinding
		err := tx.Where("connection_id = ? AND (upstream_product_id = ? OR local_sku_id = ?)", row.ConnectionID, row.UpstreamProductID, row.LocalSKUID).First(&old).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return tx.Create(row).Error
		}
		if err != nil {
			return err
		}
		if old.LocalProductID != row.LocalProductID || old.LocalSKUID != row.LocalSKUID || old.UpstreamProductID != row.UpstreamProductID || old.UpstreamSKUCode != row.UpstreamSKUCode {
			return mappingcontract.ErrReadOnlyBindingConflict
		}
		if old.LocalProductID == productdomain.GmailVIPProductID && (!productdomain.GmailVIP2FAActivatedAt(old.CreatedAt) || row.QuotedAt.Before(old.CreatedAt)) {
			return mappingcontract.ErrReadOnlyBindingInvalid
		}
		row.ID = old.ID
		row.CreatedAt = old.CreatedAt
		// The condition is evaluated by the database so a stale concurrent
		// response cannot replace a quote from a later-started request.
		if err := tx.Model(&mappingdomain.ReadOnlyBinding{}).Where("id = ? AND quoted_at < ?", old.ID, row.QuotedAt).Updates(map[string]interface{}{"upstream_price": row.UpstreamPrice, "currency": row.Currency, "upstream_stock": row.UpstreamStock, "quoted_at": row.QuotedAt}).Error; err != nil {
			return err
		}
		return tx.First(row, old.ID).Error
	})
}

var _ mappingcontract.GmailStockRepository = (*ReadOnlyBindingStore)(nil)

func (s *ReadOnlyBindingStore) GetGmailStockBinding(productID uint) (*mappingdomain.ReadOnlyBinding, error) {
	policy, ok := productdomain.GmailStockPolicyForProduct(productID)
	if !ok {
		return nil, mappingcontract.ErrReadOnlyBindingInvalid
	}
	var rows []mappingdomain.ReadOnlyBinding
	if err := s.db.Where("local_product_id = ? OR local_sku_id = ?", policy.ProductID, policy.SKUID).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	if len(rows) != 1 || !gmailBinding(rows[0]) {
		return nil, mappingcontract.ErrReadOnlyBindingInvalid
	}
	return &rows[0], nil
}

func gmailBinding(b mappingdomain.ReadOnlyBinding) bool {
	if b.LocalProductID == productdomain.GmailVIPProductID && !productdomain.GmailVIP2FAActivatedAt(b.CreatedAt) {
		return false
	}
	policy, ok := productdomain.GmailStockPolicyForProduct(b.LocalProductID)
	return ok && b.LocalSKUID == policy.SKUID && b.UpstreamProductID == policy.UpstreamID && b.UpstreamSKUCode == policy.SupplierProductID && b.Currency == "USD" && b.ConnectionID == 4
}

func (s *ReadOnlyBindingStore) PublishGmailStock(expected mappingdomain.ReadOnlyBinding, stock int, price string, startedAt time.Time, connectionUpdatedAt time.Time) (int, error) {
	if !gmailBinding(expected) || stock < 0 || startedAt.IsZero() {
		return 0, mappingcontract.ErrReadOnlyBindingInvalid
	}
	policy, _ := productdomain.GmailStockPolicyForProduct(expected.LocalProductID)
	remaining := 0
	err := s.db.Transaction(func(tx *gorm.DB) error {
		// Acquire SQLite's writer reservation before reading counters. Postgres uses
		// row locks below. Supplier HTTP has already finished outside this transaction.
		if tx.Dialector.Name() == "sqlite" {
			if err := tx.Model(&productdomain.ProductSKU{}).Where("id = ?", policy.SKUID).UpdateColumn("updated_at", gorm.Expr("updated_at")).Error; err != nil {
				return err
			}
		}
		var current mappingdomain.ReadOnlyBinding
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, expected.ID).Error; err != nil {
			return err
		}
		if !gmailBinding(current) || current.LocalProductID != expected.LocalProductID || current.LocalSKUID != expected.LocalSKUID || current.ConnectionID != expected.ConnectionID || current.ID != expected.ID {
			return mappingcontract.ErrReadOnlyBindingConflict
		}
		if policy.ProductID == productdomain.GmailVIPProductID && (!current.CreatedAt.Equal(expected.CreatedAt) || startedAt.Before(current.CreatedAt)) {
			return mappingcontract.ErrReadOnlyBindingConflict
		}
		var bindings int64
		if err := tx.Model(&mappingdomain.ReadOnlyBinding{}).Where("local_product_id = ? OR local_sku_id = ?", policy.ProductID, policy.SKUID).Count(&bindings).Error; err != nil {
			return err
		}
		if bindings != 1 {
			return mappingcontract.ErrReadOnlyBindingConflict
		}
		var sku productdomain.ProductSKU
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&sku, policy.SKUID).Error; err != nil {
			return err
		}
		var product productdomain.Product
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&product, policy.ProductID).Error; err != nil {
			return err
		}
		if sku.DeletedAt != nil || sku.ProductID != product.ID || product.DeletedAt != nil || product.Slug != policy.Slug || product.FulfillmentType != constants.FulfillmentTypeManual {
			return mappingcontract.ErrReadOnlyBindingInvalid
		}
		var skus int64
		if err := tx.Model(&productdomain.ProductSKU{}).Where("product_id = ? AND deleted_at IS NULL", product.ID).Count(&skus).Error; err != nil {
			return err
		}
		if skus != 1 {
			return mappingcontract.ErrReadOnlyBindingConflict
		}
		var mappings int64
		if err := tx.Model(&mappingdomain.Mapping{}).Where("local_product_id = ? AND deleted_at IS NULL", product.ID).Count(&mappings).Error; err != nil {
			return err
		}
		if mappings != 0 {
			return mappingcontract.ErrReadOnlyBindingConflict
		}
		var conn siteconnectiondomain.Connection
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&conn, current.ConnectionID).Error; err != nil {
			return err
		}
		connectionValid := conn.DeletedAt == nil && conn.Status == constants.ConnectionStatusActive && conn.Protocol == constants.ConnectionProtocolFangfang && conn.BaseURL == "https://canboso.com"
		// An older HTTP response must never replace either a newer quote or the
		// reservations made after that newer quote was published. A changed
		// connection must not let this stale response authorize a reservation.
		if current.QuotedAt.After(time.Now().UTC()) {
			return mappingcontract.ErrReadOnlyBindingInvalid
		}
		if !current.QuotedAt.Before(startedAt) {
			if product.IsActive && sku.IsActive && connectionValid && conn.UpdatedAt.Equal(connectionUpdatedAt) && time.Since(current.QuotedAt) <= productdomain.GmailStockMaxAge {
				remaining = sku.ManualStockTotal
			}
			return nil
		}
		if !connectionValid || time.Since(startedAt) > productdomain.GmailStockMaxAge || startedAt.After(time.Now().UTC()) || (stock > 0 && !conn.UpdatedAt.Equal(connectionUpdatedAt)) {
			stock = 0
		}
		// Paid but undelivered orders are still owed supply. Recent deliveries are
		// conservatively subtracted too: the catalog read may predate their purchase.
		var owed int64
		recentDelivery := "o.updated_at >= ?"
		if tx.Dialector.Name() == "sqlite" {
			// Historical rows include +08:00 and UTC strings; lexical comparison
			// would count old deliveries as new for up to eight hours.
			recentDelivery = "julianday(o.updated_at) >= julianday(?)"
		}
		if err := tx.Table("order_items AS i").Select("COALESCE(SUM(i.quantity), 0)").Joins("JOIN orders AS o ON o.id = i.order_id").Where("i.product_id = ? AND i.sku_id = ? AND i.deleted_at IS NULL AND o.deleted_at IS NULL AND (o.status IN ? OR (o.status = ? AND "+recentDelivery+"))", product.ID, sku.ID, []string{"paid", "fulfilling", "partially_delivered", "partially_refunded"}, "delivered", startedAt).Scan(&owed).Error; err != nil {
			return err
		}
		remaining = stock - sku.ManualStockLocked - int(owed)
		// An administrative stop must keep local sellable stock at zero, even
		// while retaining the real supplier quote for later reactivation.
		if remaining < 0 || !product.IsActive || !sku.IsActive {
			remaining = 0
		}
		now := time.Now().UTC()
		if err := tx.Model(&mappingdomain.ReadOnlyBinding{}).Where("id = ?", current.ID).Updates(map[string]interface{}{"upstream_stock": stock, "upstream_price": price, "quoted_at": startedAt, "updated_at": now}).Error; err != nil {
			return err
		}
		if err := tx.Model(&productdomain.ProductSKU{}).Where("id = ?", sku.ID).Updates(map[string]interface{}{"manual_stock_total": remaining, "updated_at": now}).Error; err != nil {
			return err
		}
		return tx.Model(&productdomain.Product{}).Where("id = ?", product.ID).Updates(map[string]interface{}{"manual_stock_total": remaining, "updated_at": now}).Error
	})
	return remaining, err
}
