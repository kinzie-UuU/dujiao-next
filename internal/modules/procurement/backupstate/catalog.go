package backupstate

import (
	"time"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
)

// Catalog pins for backup procurement. Fixture IDs have no supplier allowlist entry.
// Wrong IDs fail closed; do not auto-discover or remap at runtime.
const (
	LocalMuseProductID     = 50
	LocalMuseSKUID         = 85
	LocalGmailProductID    = 51
	LocalGmailSKUID        = 86
	LocalGmailVIPProductID = 9053
	LocalGmailVIPSKUID     = 9090
	// Plus accounts have their own local pin; old Gmail misbindings remain invalid.
	LocalPlusProductID = 41
	LocalPlusSKUID     = 74

	UpstreamGmailVIPProductID      = "fixture-gmail-vip-example"
	UpstreamGmailVIPStableID  uint = 4
	GmailVIPPreflightMaxUSD        = "1.87"
	LocalGmailVIPSlug              = "gmail-vip-example"

	UpstreamGmailProductID      = "6ae37dc5ed8e0e40e4de28b7"
	UpstreamMuseProductID       = "6aeedc6cadf360530f5faf80"
	UpstreamPlusProductID       = productdomain.PlusSupplierProductID
	UpstreamPlusStableID   uint = productdomain.PlusSupplierStableID

	GmailPreflightMaxUSD = productdomain.GmailPreflightMaxUSD
	MusePreflightMaxUSD  = "1.20"
	PlusPreflightMaxUSD  = productdomain.PlusPreflightMaxUSD

	LocalMuseSlug = "muse-31b-first-login"
	LocalPlusSlug = "gpt-plus-account-preorder"
)

// PaymentAfterBinding protects the two reissued products from historical
// callbacks and queued purchases. VIP retained its native ID across formats.
func PaymentAfterBinding(product Product, paidAt *time.Time, createdAt, boundAt time.Time) bool {
	if product == Plus && !createdAt.After(boundAt) {
		return false
	}
	if product == GmailVIP && !productdomain.GmailVIP2FAActivatedAt(boundAt) {
		return false
	}
	return !boundAt.IsZero() && paidAt != nil && paidAt.After(boundAt)
}

// PaidProductForPin keeps payment dispatch and automatic procurement on the
// same exact product/SKU pairs. Claim and binding checks still run separately.
func PaidProductForPin(productID, skuID uint) (Product, bool) {
	switch {
	case productID == LocalMuseProductID && skuID == LocalMuseSKUID:
		return Muse, true
	case productID == LocalGmailProductID && skuID == LocalGmailSKUID:
		return Gmail, true
	case productID == LocalGmailVIPProductID && skuID == LocalGmailVIPSKUID:
		return GmailVIP, true
	case productID == LocalPlusProductID && skuID == LocalPlusSKUID:
		return Plus, true
	default:
		return "", false
	}
}
