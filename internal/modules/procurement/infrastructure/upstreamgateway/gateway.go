package upstreamgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/dujiao-next/internal/constants"

	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/upstream"
)

type Provider interface {
	GetByID(id uint) (*siteconnectiondomain.Connection, error)
	GetAdapter(connection *siteconnectiondomain.Connection) (upstream.Adapter, error)
}

type Gateway struct {
	provider Provider
}

var _ procurementcontract.ConnectionProvider = (*Gateway)(nil)

func New(provider Provider) *Gateway {
	if provider == nil {
		panic("procurement upstream gateway: provider is nil")
	}
	return &Gateway{provider: provider}
}

func (g *Gateway) Open(connectionID uint) (procurementcontract.UpstreamConnection, error) {
	connection, err := g.provider.GetByID(connectionID)
	if err != nil || connection == nil {
		return nil, err
	}
	adapter, err := g.provider.GetAdapter(connection)
	if err != nil {
		return nil, err
	}
	return &session{connection: connection, adapter: adapter}, nil
}

type session struct {
	connection *siteconnectiondomain.Connection
	adapter    upstream.Adapter
}

var _ procurementcontract.UpstreamConnection = (*session)(nil)

func (s *session) CallbackURL() string    { return s.connection.CallbackURL }
func (s *session) RetryMax() int          { return s.connection.RetryMax }
func (s *session) RetryIntervals() string { return s.connection.RetryIntervals }

func (s *session) CreateOrder(ctx context.Context, request procurementcontract.CreateOrderRequest) (*procurementcontract.CreateOrderResult, error) {
	// Legacy conservative age guard only; the public protocol does not establish
	// a 24-hour guarantee. It never licenses replay of an uncertain request.
	if s.connection.Protocol == constants.ConnectionProtocolNewzoe && time.Since(request.ProcurementCreatedAt) >= 23*time.Hour {
		return &procurementcontract.CreateOrderResult{ErrorCode: "invalid_request", ErrorMessage: "NewZoe retry window expired; reconcile the upstream account before proceeding"}, nil
	}
	result, err := s.adapter.CreateOrder(ctx, upstream.CreateUpstreamOrderReq{
		SKUID: request.SKUID, Quantity: request.Quantity, ManualFormData: request.ManualFormData,
		DownstreamOrderNo: request.DownstreamOrderNo, TraceID: request.TraceID, CallbackURL: request.CallbackURL,
	})
	if err != nil || result == nil {
		return nil, err
	}
	return &procurementcontract.CreateOrderResult{
		Fulfillment:            fromUpstreamFulfillment(result.Fulfillment),
		RequiresReconciliation: result.RequiresReconciliation,
		OK:                     result.OK, OrderID: result.OrderID, OrderNo: result.OrderNo,
		Status: result.Status, Amount: result.Amount, Currency: result.Currency,
		ErrorCode: result.ErrorCode, ErrorMessage: result.ErrorMessage,
	}, nil
}

func (s *session) GetOrder(ctx context.Context, orderID uint, orderNo string) (*procurementcontract.UpstreamOrder, error) {
	detail, err := upstream.LookupDelivery(ctx, s.adapter, orderID, orderNo)
	if err == upstream.ErrInvalidDelivery {
		return nil, procurementcontract.ErrInvalidDelivery
	}
	if err != nil {
		return nil, err
	}
	if s.connection.Protocol == constants.ConnectionProtocolNewzoe && detail.Status == constants.OrderStatusDelivered && (detail.DeliverySKUID == 0 || detail.DeliveryQuantity <= 0) {
		return nil, procurementcontract.ErrInvalidDelivery
	}
	result := &procurementcontract.UpstreamOrder{
		DeliverySKUID: detail.DeliverySKUID, DeliveryQuantity: detail.DeliveryQuantity,
		OrderID: detail.OrderID, OrderNo: detail.OrderNo, Status: detail.Status,
		Amount: detail.Amount, RefundedAmount: detail.RefundedAmount,
		Currency: detail.Currency, RefundRecords: detail.RefundRecords,
	}
	if detail.Fulfillment != nil {
		result.Fulfillment = fromUpstreamFulfillment(detail.Fulfillment)
	}
	return result, nil
}

func (s *session) CancelOrder(ctx context.Context, orderID uint) error {
	return s.adapter.CancelOrder(ctx, orderID)
}

func fromUpstreamFulfillment(value *upstream.UpstreamFulfillment) *procurementcontract.Fulfillment {
	if value == nil {
		return nil
	}
	return &procurementcontract.Fulfillment{
		Type: value.Type, Status: value.Status, Payload: value.Payload,
		DeliveryData: value.DeliveryData, DeliveredAt: value.DeliveredAt,
	}
}

// Bind reconciliation to the original supplier endpoint and credential identity.
func (s *session) IdentitySHA256() string {
	raw, _ := json.Marshal([]string{s.connection.Protocol, s.connection.BaseURL, s.connection.ApiKey, s.connection.ApiSecret})
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}
