package gormstore

import (
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"

	"github.com/dujiao-next/internal/persistence/gormutil"

	"gorm.io/gorm"
)

// SKUStore 是 Catalog Product SKU 端口的 GORM 实现。
type SKUStore struct {
	db *gorm.DB
}

var _ productcontract.SKURepository = (*SKUStore)(nil)

func NewSKUStore(db *gorm.DB) *SKUStore {
	return &SKUStore{db: db}
}

// BindTx 将 Store 绑定到调用方事务，并仅暴露 SKU 端口。
func (r *SKUStore) BindTx(tx *gorm.DB) productcontract.SKURepository {
	if tx == nil {
		return r
	}
	return NewSKUStore(tx)
}

// ListByProduct 根据商品获取 SKU 列表
func (r *SKUStore) ListByProduct(productID uint, onlyActive bool) ([]productdomain.ProductSKU, error) {
	if productID == 0 {
		return nil, errors.New("invalid product id")
	}
	query := r.db.Model(&productdomain.ProductSKU{}).Where("deleted_at IS NULL AND product_id = ?", productID)
	if onlyActive {
		query = query.Where("is_active = ?", true)
	}
	var items []productdomain.ProductSKU
	if err := query.Order("sort_order DESC, id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// GetByID 根据 ID 获取 SKU
func (r *SKUStore) GetByID(id uint) (*productdomain.ProductSKU, error) {
	if id == 0 {
		return nil, errors.New("invalid sku id")
	}
	var item productdomain.ProductSKU
	if err := r.db.Where("deleted_at IS NULL").First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

// GetByProductAndCode 按商品和编码获取 SKU
func (r *SKUStore) GetByProductAndCode(productID uint, skuCode string) (*productdomain.ProductSKU, error) {
	if productID == 0 {
		return nil, errors.New("invalid product id")
	}
	code := strings.TrimSpace(skuCode)
	if code == "" {
		return nil, errors.New("invalid sku code")
	}

	var item productdomain.ProductSKU
	if err := r.db.Where("deleted_at IS NULL AND product_id = ? AND sku_code = ?", productID, code).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

// ListByIDs 批量获取 SKU
func (r *SKUStore) ListByIDs(ids []uint) ([]productdomain.ProductSKU, error) {
	if len(ids) == 0 {
		return []productdomain.ProductSKU{}, nil
	}
	var items []productdomain.ProductSKU
	if err := r.db.Where("deleted_at IS NULL AND id IN ?", ids).Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// Create 创建 SKU
func (r *SKUStore) Create(item *productdomain.ProductSKU) error {
	if item == nil {
		return errors.New("sku is nil")
	}
	return r.db.Create(item).Error
}

// CreateBatch 批量创建 SKU
func (r *SKUStore) CreateBatch(items []productdomain.ProductSKU) error {
	if len(items) == 0 {
		return nil
	}
	return r.db.Create(&items).Error
}

// Update 更新 SKU
func (r *SKUStore) Update(item *productdomain.ProductSKU) error {
	if item == nil {
		return errors.New("sku is nil")
	}
	return r.db.Omit("manual_stock_locked", "manual_stock_sold").Save(item).Error
}

// Delete 硬删除单个 SKU（绕过软删除，避免唯一索引冲突）
func (r *SKUStore) Delete(id uint) error {
	if id == 0 {
		return errors.New("invalid sku id")
	}
	return r.db.Unscoped().Delete(&productdomain.ProductSKU{}, id).Error
}

// PurgeSoftDeletedByProductAndCode 清理指定商品下同 sku_code 的软删除残留记录
func (r *SKUStore) PurgeSoftDeletedByProductAndCode(productID uint, skuCode string) error {
	return r.db.Unscoped().
		Where("product_id = ? AND sku_code = ? AND deleted_at IS NOT NULL", productID, skuCode).
		Delete(&productdomain.ProductSKU{}).Error
}

// DeleteByProduct 删除指定商品下的 SKU
func (r *SKUStore) DeleteByProduct(productID uint) error {
	if productID == 0 {
		return errors.New("invalid product id")
	}
	return r.db.Model(&productdomain.ProductSKU{}).
		Where("product_id = ? AND deleted_at IS NULL", productID).
		Update("deleted_at", time.Now()).Error
}

// ReserveManualStock 预占手动库存
func (r *SKUStore) ReserveManualStock(skuID uint, quantity int) (int64, error) {
	if policy, ok := productdomain.GmailStockPolicyForSKU(skuID); ok {
		if quantity <= 0 {
			return 0, errors.New("invalid manual stock reserve params")
		}
		// This final check runs in the order transaction, closing the gap between
		// the HTTP preflight and reservation (including a concurrent stock sync).
		quoteRange := "b.quoted_at >= ? AND b.quoted_at <= ? AND c.updated_at <= b.quoted_at"
		// Quotes are written with decimal.String(). Require that canonical positive
		// decimal form and the supplier's eight-decimal limit before comparison:
		// SQLite CAST accepts junk suffixes and rounds excessive precision.
		priceFormat := `b.upstream_price ~ '^(0|[1-9][0-9]*)(\.[0-9]{0,7}[1-9])?$'`
		if r.db.Dialector.Name() == "sqlite" {
			quoteRange = "julianday(b.quoted_at) >= julianday(?) AND julianday(b.quoted_at) <= julianday(?) AND julianday(c.updated_at) <= julianday(b.quoted_at)"
			priceFormat = "instr(b.upstream_price,char(0)) = 0 AND b.upstream_price != '' AND b.upstream_price NOT GLOB '*[^0-9.]*' AND substr(b.upstream_price,1,1) != '.' AND substr(b.upstream_price,-1) != '.' AND length(b.upstream_price)-length(replace(b.upstream_price,'.','')) <= 1 AND (substr(b.upstream_price,1,1) != '0' OR length(b.upstream_price) = 1 OR substr(b.upstream_price,2,1) = '.') AND (instr(b.upstream_price,'.') = 0 OR (substr(b.upstream_price,-1) != '0' AND length(b.upstream_price)-instr(b.upstream_price,'.') <= 8))"
		}
		reserve := r.db.Model(&productdomain.ProductSKU{})
		if policy.ProductID == productdomain.GmailVIPProductID {
			activation := "b.created_at >= ? AND b.quoted_at >= b.created_at"
			if r.db.Dialector.Name() == "sqlite" {
				activation = "julianday(b.created_at) >= julianday(?) AND julianday(b.quoted_at) >= julianday(b.created_at)"
			}
			reserve = reserve.Where("EXISTS (SELECT 1 FROM supplier_readonly_bindings b WHERE b.local_sku_id = ? AND "+activation+")", skuID, productdomain.GmailVIP2FAActivationBoundary())
		}
		result := reserve.
			Where("id = ? AND product_id = ? AND deleted_at IS NULL AND is_active = ? AND manual_stock_total >= ?", skuID, policy.ProductID, true, quantity).
			Where("EXISTS (SELECT 1 FROM products p WHERE p.id = ? AND p.slug = ? AND p.fulfillment_type = ? AND p.is_active = ? AND p.deleted_at IS NULL)", policy.ProductID, policy.Slug, constants.FulfillmentTypeManual, true).
			Where("(SELECT COUNT(*) FROM supplier_readonly_bindings b WHERE b.local_product_id = ? OR b.local_sku_id = ?) = 1", policy.ProductID, skuID).
			Where("(SELECT COUNT(*) FROM product_skus s WHERE s.product_id = ? AND s.deleted_at IS NULL) = 1", policy.ProductID).
			Where("NOT EXISTS (SELECT 1 FROM product_mappings m WHERE m.local_product_id = ? AND m.deleted_at IS NULL)", policy.ProductID).
			Where("EXISTS (SELECT 1 FROM supplier_readonly_bindings b JOIN site_connections c ON c.id = b.connection_id WHERE b.local_product_id = ? AND b.local_sku_id = ? AND b.upstream_product_id = ? AND b.upstream_sku_code = ? AND b.currency = 'USD' AND b.connection_id = 4 AND b.upstream_stock > 0 AND "+priceFormat+" AND CAST(b.upstream_price AS DECIMAL) > 0 AND CAST(b.upstream_price AS DECIMAL) <= CAST(? AS DECIMAL) AND "+quoteRange+" AND c.status = 'active' AND c.deleted_at IS NULL AND c.protocol = 'fangfang-readonly' AND c.base_url = 'https://canboso.com')", policy.ProductID, skuID, policy.UpstreamID, policy.SupplierProductID, policy.MaxUSD, time.Now().UTC().Add(-productdomain.GmailStockMaxAge), time.Now().UTC()).
			Updates(map[string]interface{}{"manual_stock_total": gorm.Expr("manual_stock_total - ?", quantity), "manual_stock_locked": gorm.Expr("manual_stock_locked + ?", quantity)})
		return result.RowsAffected, result.Error
	}
	return gormutil.ReserveManualStock(r.db, &productdomain.ProductSKU{}, skuID, quantity)
}

// ReleaseManualStock 释放手动库存占用
func (r *SKUStore) ReleaseManualStock(skuID uint, quantity int) (int64, error) {
	if policy, ok := productdomain.GmailStockPolicyForSKU(skuID); ok {
		if quantity <= 0 {
			return 0, errors.New("invalid manual stock release params")
		}
		// Only a new supplier observation may restore sellable Gmail stock.
		// A canceled order must not reopen sales after a zero/failed observation.
		result := r.db.Model(&productdomain.ProductSKU{}).
			Where("id = ? AND product_id = ? AND deleted_at IS NULL AND manual_stock_locked >= ?", skuID, policy.ProductID, quantity).
			Update("manual_stock_locked", gorm.Expr("manual_stock_locked - ?", quantity))
		return result.RowsAffected, result.Error
	}
	return gormutil.ReleaseManualStock(r.db, &productdomain.ProductSKU{}, skuID, quantity)
}

// ConsumeManualStock 消耗手动库存（支付成功后占用转已售）
func (r *SKUStore) ConsumeManualStock(skuID uint, quantity int) (int64, error) {
	return gormutil.ConsumeManualStock(r.db, &productdomain.ProductSKU{}, skuID, quantity)
}

func (r *SKUStore) UpdateKeepingStock(item *productdomain.ProductSKU) error {
	return r.db.Omit("manual_stock_total", "manual_stock_locked", "manual_stock_sold").Save(item).Error
}
