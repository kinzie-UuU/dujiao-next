package contract

import (
	"errors"
	"fmt"
)

var (
	ErrMappingNotFound           = errors.New("product mapping not found")
	ErrMappingAlreadyExists      = errors.New("product mapping already exists for this upstream product")
	ErrUpstreamProductNotFound   = errors.New("upstream product not found")
	ErrMappingInactive           = errors.New("product mapping is inactive")
	ErrMediaRecorderRequired     = errors.New("product mapping media recorder is required")
	ErrUpstreamStockInsufficient = errors.New("upstream stock insufficient")
)

var ErrReadOnlyBindingInvalid = errors.New("invalid read-only supplier binding")
var ErrReadOnlyBindingConflict = errors.New("read-only supplier binding conflicts with existing association")

// StockHold is a reviewed stock observation published with zero availability.
// Only deterministic holds can await the next regular poll. Transport, storage,
// invalid data and binding errors must still fail the job.
type StockHold struct {
	ProductID uint
	Reason    string
}

const (
	HoldDeliveryContract = "delivery contract changed"
	HoldProductMissing   = "catalog item unavailable"
	HoldPriceCap         = "price outside policy"
)

func (h *StockHold) CanAwaitNextSync() bool {
	if h == nil || h.ProductID == 0 {
		return false
	}
	switch h.Reason {
	case HoldDeliveryContract, HoldProductMissing, HoldPriceCap:
		return true
	default:
		return false
	}
}

func (h *StockHold) Error() string {
	return fmt.Sprintf("product %d: %s: %s", h.ProductID, h.Reason, ErrUpstreamStockInsufficient)
}

func (*StockHold) Unwrap() error { return ErrUpstreamStockInsufficient }
