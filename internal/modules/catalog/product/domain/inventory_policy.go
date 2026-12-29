package productdomain

import (
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
)

func hasMultipleActiveSKUs(product *Product) bool {
	if product == nil || len(product.SKUs) == 0 {
		return false
	}
	activeCount := 0
	for i := range product.SKUs {
		if !product.SKUs[i].IsActive {
			continue
		}
		activeCount++
		if activeCount > 1 {
			return true
		}
	}
	return false
}

// ManualSKUAvailable 返回 SKU 当前可用于规则判断的手工库存；无限库存映射为最大 int。
func ManualSKUAvailable(sku *ProductSKU) int {
	if sku == nil {
		return 0
	}
	if sku.ManualStockTotal == constants.ManualStockUnlimited {
		return int(^uint(0) >> 1)
	}
	if sku.ManualStockTotal < 0 {
		return 0
	}
	return sku.ManualStockTotal
}

// ShouldEnforceManualSKUStock 判断当前 SKU 是否需要执行手工库存约束。
func ShouldEnforceManualSKUStock(product *Product, sku *ProductSKU) bool {
	if product == nil || sku == nil {
		return false
	}
	if sku.ManualStockTotal == constants.ManualStockUnlimited {
		return false
	}
	if sku.ManualStockTotal >= 0 {
		return true
	}
	if strings.ToUpper(strings.TrimSpace(sku.SKUCode)) != DefaultSKUCode {
		return true
	}
	return hasMultipleActiveSKUs(product)
}

// Reviewed Fang Fang accounts use the dedicated purchase path, not a normal
// upstream mapping. Keep their availability independent from manual stock edits.
const GmailProductID uint = 51
const GmailSKUID uint = 86
const GmailSupplierProductID = "6ae37dc5ed8e0e40e4de28b7"
const GmailPreflightMaxUSD = "1.49"
const GmailStockMaxAge = 10 * time.Minute

// Fixture-only binding. The supplier adapter does not allow this product.
const GmailVIPProductID uint = 9053
const GmailVIPSKUID uint = 9090
const GmailVIPSupplierProductID = "fixture-gmail-vip-example"

const PlusProductID uint = 41
const PlusSKUID uint = 74

// Supplier quotes have at most eight decimals. Keep the inclusive limit below the previous contract cap to distinguish saved receipts.
const PlusPreflightMaxUSD = "5.28999999"
const PlusSupplierStableID uint = 2
const PlusSupplierProductID = "6a4b4d7d1827db4ca39bb8be"

// Gmail VIP kept its supplier ID when phone-link delivery changed to 2FA.
// Only bindings activated from 2025-08-12 00:00 UTC+8 use that contract.
func GmailVIP2FAActivationBoundary() time.Time {
	return time.Date(2025, time.August, 11, 16, 0, 0, 0, time.UTC)
}

func GmailVIP2FAActivatedAt(t time.Time) bool {
	return !t.Before(GmailVIP2FAActivationBoundary())
}

// GmailStockPolicy retains its existing API name and includes the reviewed
// Gmail and Plus supplier account identities.
// Unknown products and SKUs never acquire supplier purchase capabilities.
type GmailStockPolicy struct {
	ProductID         uint
	SKUID             uint
	UpstreamID        uint
	Slug              string
	SupplierProductID string
	MaxUSD            string
}

func GmailStockPolicyForProduct(productID uint) (GmailStockPolicy, bool) {
	switch productID {
	case GmailProductID:
		return GmailStockPolicy{GmailProductID, GmailSKUID, 3, "gmail-aged-2010-2022", GmailSupplierProductID, GmailPreflightMaxUSD}, true
	case GmailVIPProductID:
		return GmailStockPolicy{GmailVIPProductID, GmailVIPSKUID, 4, "gmail-vip-example", GmailVIPSupplierProductID, "1.87"}, true
	case PlusProductID:
		return GmailStockPolicy{PlusProductID, PlusSKUID, PlusSupplierStableID, "gpt-plus-account-preorder", PlusSupplierProductID, PlusPreflightMaxUSD}, true
	default:
		return GmailStockPolicy{}, false
	}
}

func GmailStockPolicyForSKU(skuID uint) (GmailStockPolicy, bool) {
	switch skuID {
	case GmailSKUID:
		return GmailStockPolicyForProduct(GmailProductID)
	case GmailVIPSKUID:
		return GmailStockPolicyForProduct(GmailVIPProductID)
	case PlusSKUID:
		return GmailStockPolicyForProduct(PlusProductID)
	default:
		return GmailStockPolicy{}, false
	}
}
