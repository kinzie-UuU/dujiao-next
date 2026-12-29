// Package backupservice contains the fail-closed backup purchase worker.
// It is not registered as a production task until its ports are wired and
// tested against the real transaction and authorization boundaries.
package backupservice

import (
	"context"
	"errors"

	"github.com/dujiao-next/internal/upstream"
)

var ErrReconcile = errors.New("backup purchase requires reconciliation")

var ErrPreflightRejected = errors.New("backup purchase preflight rejected; no supplier purchase submitted")

// ErrDeferred means the claim is still safe to retry without contacting the
// supplier again: either still Claimed (e.g. gate closed) or Submitted with a
// durable receipt awaiting delivery-only completion.
var ErrDeferred = errors.New("backup purchase deferred")

// ErrDenied is a terminal pre-submit refusal; the consumer must not retry it.
var ErrDenied = errors.New("backup purchase denied")

// Attempt contains a durable request snapshot; it must not contain a buyer key.
type Attempt struct {
	ClaimID     uint
	AttemptHash string
	Request     upstream.FangfangPurchaseRequest
	// Client is constructed from the exact locked connection snapshot by Begin.
	// It is ephemeral and must never be serialized or placed in a queue payload.
	Client Client `json:"-"`
}

type Store interface {
	// Begin atomically fences the order and transitions claimed to submitted.
	// A false result acknowledges a duplicate without contacting the supplier.
	Begin(ctx context.Context, claimID uint) (Attempt, bool, error)
	// ResumeSubmitted returns a delivery-only attempt when the claim is already
	// Submitted and a durable encrypted receipt exists. It never purchases.
	ResumeSubmitted(ctx context.Context, claimID uint) (Attempt, bool, error)
	SaveReceipt(ctx context.Context, attempt Attempt, httpStatus int, raw []byte) error
	MarkUncertain(ctx context.Context, attempt Attempt) error
	MarkPreflightRejected(ctx context.Context, attempt Attempt) error
	// DeliverSaved must read the encrypted receipt and atomically create delivery,
	// complete the claim and advance the order. It must never purchase again.
	DeliverSaved(ctx context.Context, attempt Attempt) error
}

type Client interface {
	PurchaseOnce(context.Context, upstream.FangfangPurchaseRequest) (*upstream.FangfangPurchaseResult, error)
}

type Worker struct {
	Store Store
}

func (w Worker) Run(ctx context.Context, claimID uint) error {
	if w.Store == nil || claimID == 0 {
		return errors.New("invalid backup worker")
	}
	if attempt, resume, err := w.Store.ResumeSubmitted(ctx, claimID); err != nil {
		if errors.Is(err, ErrDenied) {
			return ErrDenied
		}
		// Submitted claims must not fall through to Begin on transient read errors.
		return ErrDeferred
	} else if resume {
		return w.deliver(ctx, attempt)
	}
	attempt, started, err := w.Store.Begin(ctx, claimID)
	if err != nil {
		if errors.Is(err, ErrDeferred) {
			return ErrDeferred
		}
		return ErrDenied
	}
	if !started {
		return nil
	}
	if attempt.Client == nil || attempt.ClaimID != claimID {
		_ = w.Store.MarkUncertain(ctx, attempt)
		return ErrReconcile
	}
	result, purchaseErr := attempt.Client.PurchaseOnce(ctx, attempt.Request)
	var preflightErr *upstream.FangfangPurchaseError
	if result == nil && errors.As(purchaseErr, &preflightErr) && preflightErr.BeforeSubmission() {
		if err := w.Store.MarkPreflightRejected(ctx, attempt); err != nil {
			_ = w.Store.MarkUncertain(ctx, attempt)
			return ErrReconcile
		}
		return ErrPreflightRejected
	}
	if result != nil {
		// Store every response, including malformed and over-threshold results,
		// before interpreting it. Never put its contents in an error or log.
		if err := w.Store.SaveReceipt(ctx, attempt, result.HTTPStatus, result.RawResponse); err != nil {
			_ = w.Store.MarkUncertain(ctx, attempt)
			return ErrReconcile
		}
	}
	if purchaseErr != nil || result == nil {
		_ = w.Store.MarkUncertain(ctx, attempt)
		return ErrReconcile
	}
	return w.deliver(ctx, attempt)
}

// Only transient delivery failures may retry using the saved receipt.
// Replaying an immutable malformed response cannot repair it.
func (w Worker) deliver(ctx context.Context, attempt Attempt) error {
	if err := w.Store.DeliverSaved(ctx, attempt); err != nil {
		if errors.Is(err, ErrReconcile) {
			return ErrReconcile
		}
		return ErrDeferred
	}
	return nil
}
