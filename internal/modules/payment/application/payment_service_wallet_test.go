package application

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"go.uber.org/zap"
	"strconv"
	"sync"
	"testing"
	"time"

	alipayadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/alipay"
	bepusdtadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/bepusdt"
	dujiaopayadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/dujiaopay"
	epayadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/epay"
	epusdtadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/epusdt"
	okpayadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/okpay"
	paypaladapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/paypal"
	stripeadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/stripe"
	tokenpayadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/tokenpay"
	wechatpayadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/wechatpay"

	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"

	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"

	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"

	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	walletapp "github.com/dujiao-next/internal/modules/wallet/application"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	walletgormstore "github.com/dujiao-next/internal/modules/wallet/infrastructure/gormstore"

	"github.com/dujiao-next/internal/constants"
	affiliateapp "github.com/dujiao-next/internal/modules/affiliate/application"
	affiliatecontract "github.com/dujiao-next/internal/modules/affiliate/contract"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"
	affiliatestore "github.com/dujiao-next/internal/modules/affiliate/infrastructure/gormstore"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	"github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/provider"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func setupPaymentServiceWalletTest(t *testing.T) (*PaymentService, *gorm.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:payment_service_wallet_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&userdomain.User{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&walletdomain.Account{},
		&walletdomain.Transaction{},
		&walletdomain.RechargeOrder{},
		&paymentdomain.PaymentChannel{},
		&paymentdomain.Payment{},
	); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	gormdb.DB = db

	orderRepo := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	productRepo := productgormstore.NewProductStore(db)
	productSKURepo := productgormstore.NewSKUStore(db)
	paymentRepo := paymentgormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	channelRepo := paymentgormstore.NewChannelStore(db)
	walletRepo := walletgormstore.New(db)
	walletSvc := walletapp.NewService(walletapp.Options{
		Repository:   walletRepo,
		Transactions: walletRepo,
	})

	// 构建与 Container.BuildRunner 相同的 PaymentProviderRegistry，
	// 确保 applyProviderPayment 通过 Registry 路由时各 adapter 可以被找到。
	reg := provider.NewRegistry()
	reg.Register(constants.PaymentProviderOfficial, constants.PaymentChannelTypeStripe, stripeadapter.NewStripeAdapter())
	reg.Register(constants.PaymentProviderOfficial, constants.PaymentChannelTypePaypal, paypaladapter.NewPaypalAdapter())
	reg.Register(constants.PaymentProviderOfficial, constants.PaymentChannelTypeWechat, wechatpayadapter.NewWechatpayAdapter())
	reg.Register(constants.PaymentProviderOfficial, constants.PaymentChannelTypeAlipay, alipayadapter.NewAlipayAdapter())
	reg.Register(constants.PaymentProviderEpay, "", epayadapter.NewEpayAdapter())
	reg.Register(constants.PaymentProviderEpusdt, "", epusdtadapter.NewEpusdtAdapter())
	reg.Register(constants.PaymentProviderBepusdt, "", bepusdtadapter.NewBepusdtAdapter())
	reg.Register(constants.PaymentProviderDujiaoPay, "", dujiaopayadapter.NewDujiaoPayAdapter())
	reg.Register(constants.PaymentProviderTokenpay, "", tokenpayadapter.NewTokenpayAdapter())
	reg.Register(constants.PaymentProviderOkpay, "", okpayadapter.NewOkpayAdapter())

	paymentSvc := NewPaymentService(PaymentServiceOptions{
		OrderStore:              orderRepo,
		ProductRepo:             productRepo,
		ProductSKURepo:          productSKURepo,
		PaymentStore:            paymentRepo,
		ChannelStore:            channelRepo,
		WalletRepo:              walletRepo,
		WalletService:           walletSvc,
		ExpireMinutes:           15,
		PaymentProviderRegistry: reg,
	})

	return paymentSvc, db
}

func TestCreatePaymentWalletFullAmountCreatesPaymentRecord(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	now := time.Now()

	user := &userdomain.User{
		Email:        "wallet_pay_user@example.com",
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}

	order := &orderdomain.Order{
		OrderNo:                 "DJTESTWALLETPAY001",
		UserID:                  user.ID,
		Status:                  constants.OrderStatusPendingPayment,
		Currency:                "CNY",
		OriginalAmount:          money.FromDecimal(decimal.NewFromInt(50)),
		DiscountAmount:          money.FromDecimal(decimal.Zero),
		PromotionDiscountAmount: money.FromDecimal(decimal.Zero),
		TotalAmount:             money.FromDecimal(decimal.NewFromInt(50)),
		WalletPaidAmount:        money.FromDecimal(decimal.Zero),
		OnlinePaidAmount:        money.FromDecimal(decimal.NewFromInt(50)),
		RefundedAmount:          money.FromDecimal(decimal.Zero),
		CreatedAt:               now,
		UpdatedAt:               now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}

	account := &walletdomain.Account{
		UserID:    user.ID,
		Balance:   money.FromDecimal(decimal.NewFromInt(100)),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(account).Error; err != nil {
		t.Fatalf("create wallet account failed: %v", err)
	}

	result, err := svc.CreatePayment(CreatePaymentInput{
		OrderID:    order.ID,
		ChannelID:  0,
		UseBalance: true,
	})
	if err != nil {
		t.Fatalf("create payment failed: %v", err)
	}
	if !result.OrderPaid {
		t.Fatalf("expected order_paid=true")
	}
	if result.Payment != nil {
		t.Fatalf("expected response payment to be nil for wallet full payment")
	}
	if !result.WalletPaidAmount.Decimal.Equal(decimal.NewFromInt(50)) {
		t.Fatalf("wallet_paid_amount want 50 got %s", result.WalletPaidAmount.String())
	}
	if !result.OnlinePayAmount.Decimal.Equal(decimal.Zero) {
		t.Fatalf("online_pay_amount want 0 got %s", result.OnlinePayAmount.String())
	}

	var payment paymentdomain.Payment
	if err := db.Where("order_id = ?", order.ID).First(&payment).Error; err != nil {
		t.Fatalf("wallet payment record not found: %v", err)
	}
	if payment.ProviderType != constants.PaymentProviderWallet {
		t.Fatalf("provider_type want %s got %s", constants.PaymentProviderWallet, payment.ProviderType)
	}
	if payment.ChannelType != constants.PaymentChannelTypeBalance {
		t.Fatalf("channel_type want %s got %s", constants.PaymentChannelTypeBalance, payment.ChannelType)
	}
	if payment.InteractionMode != constants.PaymentInteractionBalance {
		t.Fatalf("interaction_mode want %s got %s", constants.PaymentInteractionBalance, payment.InteractionMode)
	}
	if payment.ChannelID != 0 {
		t.Fatalf("channel_id want 0 got %d", payment.ChannelID)
	}
	if payment.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusSuccess, payment.Status)
	}
	if !payment.Amount.Decimal.Equal(decimal.NewFromInt(50)) {
		t.Fatalf("payment amount want 50 got %s", payment.Amount.String())
	}
	if payment.PaidAt == nil {
		t.Fatalf("wallet payment should set paid_at")
	}

	var refreshedOrder orderdomain.Order
	if err := db.First(&refreshedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if refreshedOrder.Status != constants.OrderStatusPaid {
		t.Fatalf("order status want %s got %s", constants.OrderStatusPaid, refreshedOrder.Status)
	}
	if refreshedOrder.PaidAt == nil {
		t.Fatalf("order should set paid_at")
	}

	var refreshedAccount walletdomain.Account
	if err := db.Where("user_id = ?", user.ID).First(&refreshedAccount).Error; err != nil {
		t.Fatalf("reload wallet account failed: %v", err)
	}
	if !refreshedAccount.Balance.Decimal.Equal(decimal.NewFromInt(50)) {
		t.Fatalf("wallet balance want 50 got %s", refreshedAccount.Balance.String())
	}
}

func TestExpireWalletRechargePaymentPendingToExpired(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)

	updated, err := svc.ExpireWalletRechargePayment(payment.ID)
	if err != nil {
		t.Fatalf("expire wallet recharge payment failed: %v", err)
	}
	if updated == nil {
		t.Fatalf("expected updated payment")
	}
	if updated.Status != constants.PaymentStatusExpired {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusExpired, updated.Status)
	}
	if updated.ExpiredAt == nil {
		t.Fatalf("expected payment expired_at set")
	}

	var refreshedPayment paymentdomain.Payment
	if err := db.First(&refreshedPayment, payment.ID).Error; err != nil {
		t.Fatalf("reload payment failed: %v", err)
	}
	if refreshedPayment.Status != constants.PaymentStatusExpired {
		t.Fatalf("reloaded payment status want %s got %s", constants.PaymentStatusExpired, refreshedPayment.Status)
	}
	if refreshedPayment.ExpiredAt == nil {
		t.Fatalf("reloaded payment expected expired_at set")
	}

	var refreshedRecharge walletdomain.RechargeOrder
	if err := db.First(&refreshedRecharge, recharge.ID).Error; err != nil {
		t.Fatalf("reload recharge failed: %v", err)
	}
	if refreshedRecharge.Status != constants.WalletRechargeStatusExpired {
		t.Fatalf("recharge status want %s got %s", constants.WalletRechargeStatusExpired, refreshedRecharge.Status)
	}
}

func TestExpireWalletRechargePaymentDoesNotOverrideSuccess(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusSuccess, constants.WalletRechargeStatusSuccess)

	updated, err := svc.ExpireWalletRechargePayment(payment.ID)
	if err != nil {
		t.Fatalf("expire wallet recharge payment failed: %v", err)
	}
	if updated == nil {
		t.Fatalf("expected updated payment")
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusSuccess, updated.Status)
	}

	var refreshedPayment paymentdomain.Payment
	if err := db.First(&refreshedPayment, payment.ID).Error; err != nil {
		t.Fatalf("reload payment failed: %v", err)
	}
	if refreshedPayment.Status != constants.PaymentStatusSuccess {
		t.Fatalf("reloaded payment status want %s got %s", constants.PaymentStatusSuccess, refreshedPayment.Status)
	}
	if refreshedPayment.PaidAt == nil {
		t.Fatalf("success payment should keep paid_at")
	}

	var refreshedRecharge walletdomain.RechargeOrder
	if err := db.First(&refreshedRecharge, recharge.ID).Error; err != nil {
		t.Fatalf("reload recharge failed: %v", err)
	}
	if refreshedRecharge.Status != constants.WalletRechargeStatusSuccess {
		t.Fatalf("recharge status want %s got %s", constants.WalletRechargeStatusSuccess, refreshedRecharge.Status)
	}
}

func TestExpireWalletRechargePaymentSkipsOrderPayment(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	now := time.Now()
	payment := &paymentdomain.Payment{
		OrderID:         99,
		ChannelID:       1,
		ProviderType:    constants.PaymentProviderOfficial,
		ChannelType:     constants.PaymentChannelTypeWechat,
		InteractionMode: constants.PaymentInteractionQR,
		Amount:          money.FromDecimal(decimal.NewFromInt(100)),
		FeeRate:         money.FromDecimal(decimal.Zero),
		FeeAmount:       money.FromDecimal(decimal.Zero),
		Currency:        "CNY",
		Status:          constants.PaymentStatusPending,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	updated, err := svc.ExpireWalletRechargePayment(payment.ID)
	if err != nil {
		t.Fatalf("expire wallet recharge payment failed: %v", err)
	}
	if updated == nil {
		t.Fatalf("expected payment result")
	}
	if updated.Status != constants.PaymentStatusPending {
		t.Fatalf("order payment should remain pending, got %s", updated.Status)
	}
}

func TestWalletRechargeCallbackSuccessAfterExpireCreditsOnce(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)

	if _, err := svc.ExpireWalletRechargePayment(payment.ID); err != nil {
		t.Fatalf("expire wallet recharge payment failed: %v", err)
	}

	updated, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, "CALLBACK-SUCCESS-1"))
	if err != nil {
		t.Fatalf("handle wallet recharge callback failed: %v", err)
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusSuccess, updated.Status)
	}

	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)
}

func TestWalletRechargeCallbackSuccessThenExpireKeepsSuccess(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)

	if _, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, "CALLBACK-SUCCESS-2")); err != nil {
		t.Fatalf("handle wallet recharge callback failed: %v", err)
	}

	updated, err := svc.ExpireWalletRechargePayment(payment.ID)
	if err != nil {
		t.Fatalf("expire wallet recharge payment failed: %v", err)
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusSuccess, updated.Status)
	}

	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)
}

func TestWalletRechargeCallbackDuplicateSuccessDoesNotDuplicateCredit(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)

	if _, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, "CALLBACK-SUCCESS-FIRST")); err != nil {
		t.Fatalf("handle first wallet recharge callback failed: %v", err)
	}
	if _, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, "CALLBACK-SUCCESS-SECOND")); err != nil {
		t.Fatalf("handle second wallet recharge callback failed: %v", err)
	}

	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)

	reference := fmt.Sprintf("recharge:%d:success", recharge.ID)
	var txnCount int64
	if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", reference).Count(&txnCount).Error; err != nil {
		t.Fatalf("count wallet transaction failed: %v", err)
	}
	if txnCount != 1 {
		t.Fatalf("wallet recharge success transaction count want 1 got %d", txnCount)
	}
}

func TestWalletRechargeCallbackConcurrentSuccessCreditsOnce(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get raw db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	const callbacks = 2
	var wait sync.WaitGroup
	errorsCh := make(chan error, callbacks)
	for index := 0; index < callbacks; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			input := buildWalletRechargeCallbackInput(
				payment,
				recharge,
				constants.PaymentStatusSuccess,
				fmt.Sprintf("CALLBACK-CONCURRENT-%d", index),
			)
			if _, callbackErr := svc.HandleCallback(input); callbackErr != nil {
				errorsCh <- callbackErr
			}
		}(index)
	}
	wait.Wait()
	close(errorsCh)
	for callbackErr := range errorsCh {
		t.Errorf("concurrent callback failed: %v", callbackErr)
	}

	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)
	reference := fmt.Sprintf("recharge:%d:success", recharge.ID)
	var transactionCount int64
	if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", reference).Count(&transactionCount).Error; err != nil {
		t.Fatalf("count wallet transaction: %v", err)
	}
	if transactionCount != 1 {
		t.Fatalf("concurrent success callbacks created %d credits, want 1", transactionCount)
	}
}

func TestWalletRechargeCallbackPendingAfterExpireDoesNotReopen(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)

	if _, err := svc.ExpireWalletRechargePayment(payment.ID); err != nil {
		t.Fatalf("expire wallet recharge payment failed: %v", err)
	}
	updated, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusPending, "CALLBACK-PENDING-LATE"))
	if err != nil {
		t.Fatalf("handle wallet recharge callback failed: %v", err)
	}
	if updated.Status != constants.PaymentStatusExpired {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusExpired, updated.Status)
	}

	var refreshedRecharge walletdomain.RechargeOrder
	if err := db.First(&refreshedRecharge, recharge.ID).Error; err != nil {
		t.Fatalf("reload recharge failed: %v", err)
	}
	if refreshedRecharge.Status != constants.WalletRechargeStatusExpired {
		t.Fatalf("recharge status want %s got %s", constants.WalletRechargeStatusExpired, refreshedRecharge.Status)
	}
}

func TestWalletRechargeCallbackTerminalStateMatrixDoesNotReopen(t *testing.T) {
	cases := []struct {
		name              string
		paymentStatus     string
		rechargeStatus    string
		callbackStatus    string
		wantPaymentStatus string
		wantRechargeState string
	}{
		{
			name:              "expired_to_pending",
			paymentStatus:     constants.PaymentStatusExpired,
			rechargeStatus:    constants.WalletRechargeStatusExpired,
			callbackStatus:    constants.PaymentStatusPending,
			wantPaymentStatus: constants.PaymentStatusExpired,
			wantRechargeState: constants.WalletRechargeStatusExpired,
		},
		{
			name:              "failed_to_pending",
			paymentStatus:     constants.PaymentStatusFailed,
			rechargeStatus:    constants.WalletRechargeStatusFailed,
			callbackStatus:    constants.PaymentStatusPending,
			wantPaymentStatus: constants.PaymentStatusFailed,
			wantRechargeState: constants.WalletRechargeStatusFailed,
		},
		{
			name:              "failed_to_expired",
			paymentStatus:     constants.PaymentStatusFailed,
			rechargeStatus:    constants.WalletRechargeStatusFailed,
			callbackStatus:    constants.PaymentStatusExpired,
			wantPaymentStatus: constants.PaymentStatusFailed,
			wantRechargeState: constants.WalletRechargeStatusFailed,
		},
		{
			name:              "expired_to_failed",
			paymentStatus:     constants.PaymentStatusExpired,
			rechargeStatus:    constants.WalletRechargeStatusExpired,
			callbackStatus:    constants.PaymentStatusFailed,
			wantPaymentStatus: constants.PaymentStatusExpired,
			wantRechargeState: constants.WalletRechargeStatusExpired,
		},
		{
			name:              "success_to_pending",
			paymentStatus:     constants.PaymentStatusSuccess,
			rechargeStatus:    constants.WalletRechargeStatusSuccess,
			callbackStatus:    constants.PaymentStatusPending,
			wantPaymentStatus: constants.PaymentStatusSuccess,
			wantRechargeState: constants.WalletRechargeStatusSuccess,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, db := setupPaymentServiceWalletTest(t)
			payment, recharge := createWalletRechargeFixture(t, db, tc.paymentStatus, tc.rechargeStatus)

			providerRef := fmt.Sprintf("CALLBACK-%s-%d", tc.name, time.Now().UnixNano())
			updated, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, tc.callbackStatus, providerRef))
			if err != nil {
				t.Fatalf("handle wallet recharge callback failed: %v", err)
			}
			if updated.Status != tc.wantPaymentStatus {
				t.Fatalf("payment status want %s got %s", tc.wantPaymentStatus, updated.Status)
			}

			var refreshedPayment paymentdomain.Payment
			if err := db.First(&refreshedPayment, payment.ID).Error; err != nil {
				t.Fatalf("reload payment failed: %v", err)
			}
			if refreshedPayment.Status != tc.wantPaymentStatus {
				t.Fatalf("reloaded payment status want %s got %s", tc.wantPaymentStatus, refreshedPayment.Status)
			}

			var refreshedRecharge walletdomain.RechargeOrder
			if err := db.First(&refreshedRecharge, recharge.ID).Error; err != nil {
				t.Fatalf("reload recharge failed: %v", err)
			}
			if refreshedRecharge.Status != tc.wantRechargeState {
				t.Fatalf("recharge status want %s got %s", tc.wantRechargeState, refreshedRecharge.Status)
			}
		})
	}
}

func TestWalletRechargeCallbackSuccessAfterFailedCreditsOnce(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusFailed, constants.WalletRechargeStatusFailed)

	updated, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, "CALLBACK-SUCCESS-AFTER-FAILED"))
	if err != nil {
		t.Fatalf("handle wallet recharge callback failed: %v", err)
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusSuccess, updated.Status)
	}

	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)

	reference := fmt.Sprintf("recharge:%d:success", recharge.ID)
	var txnCount int64
	if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", reference).Count(&txnCount).Error; err != nil {
		t.Fatalf("count wallet transaction failed: %v", err)
	}
	if txnCount != 1 {
		t.Fatalf("wallet recharge success transaction count want 1 got %d", txnCount)
	}
}

type failWalletRechargeReloadRepository struct {
	walletcontract.Repository
	getCalls int
}

func (r *failWalletRechargeReloadRepository) GetRechargeOrderByPaymentID(paymentID uint) (*walletdomain.RechargeOrder, error) {
	r.getCalls++
	if r.getCalls > 1 {
		return nil, fmt.Errorf("forced recharge reload failure")
	}
	return r.Repository.GetRechargeOrderByPaymentID(paymentID)
}

type recordingMemberLevelProgressor struct {
	rechargeUserID uint
	rechargeAmount decimal.Decimal
}

func (r *recordingMemberLevelProgressor) OnOrderPaid(uint, decimal.Decimal) error {
	return nil
}

func (r *recordingMemberLevelProgressor) OnRechargeCompleted(userID uint, amount decimal.Decimal) error {
	r.rechargeUserID = userID
	r.rechargeAmount = amount
	return nil
}

func TestWalletRechargeCallbackReloadFailureKeepsNotificationContext(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)
	svc.walletRepo = &failWalletRechargeReloadRepository{Repository: svc.walletRepo}
	progressor := &recordingMemberLevelProgressor{}
	svc.SetMemberLevelService(progressor)

	if _, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, "CALLBACK-RELOAD-FAILURE")); err != nil {
		t.Fatalf("HandleCallback failed: %v", err)
	}
	if progressor.rechargeUserID != recharge.UserID {
		t.Fatalf("fallback recharge user id = %d, want %d", progressor.rechargeUserID, recharge.UserID)
	}
	if !progressor.rechargeAmount.Equal(recharge.Amount.Decimal) {
		t.Fatalf("fallback recharge amount = %s, want %s", progressor.rechargeAmount, recharge.Amount.String())
	}
}

func TestHandleDujiaoPayWebhookAppliesVerifiedWalletRecharge(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel, payment, recharge := createDujiaoPayWalletWebhookFixture(t, db)

	body := []byte(fmt.Sprintf(
		`{"event_id":"evt-wallet-paid","event_type":"order.paid","event_version":"v1","created_at":"2026-07-27T00:00:00Z","data":{"order_id":%q,"merchant_order_id":%q,"fiat_currency":"CNY","fiat_amount":"88.00","tx_id":"0xwallet","paid_at":"2026-07-27T00:00:01Z"}}`,
		payment.ProviderRef,
		recharge.RechargeNo,
	))
	headers := signDujiaoPayWebhook(body, "test-dujiaopay-webhook-secret")

	updated, status, err := svc.HandleDujiaoPayWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   headers,
		Body:      body,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("HandleDujiaoPayWebhook failed: %v", err)
	}
	if status != constants.PaymentStatusSuccess || updated == nil || updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("webhook result status=%q payment=%+v", status, updated)
	}
	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)
}

func TestHistoricalWebhookWithoutChannelIDVerifiesOnlyActiveChannels(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel, payment, recharge := createDujiaoPayWalletWebhookFixture(t, db)
	channels, total, err := svc.ListChannels(paymentcontract.ChannelListFilter{ProviderType: channel.ProviderType, ActiveOnly: true})
	if err != nil || total != 0 || len(channels) != 0 {
		t.Fatalf("legacy channel reached payable list: %d, %v", total, err)
	}
	body := []byte(fmt.Sprintf(
		`{"event_id":"evt-legacy-paid","event_type":"order.paid","event_version":"v1","created_at":"2026-07-27T00:00:00Z","data":{"order_id":%q,"merchant_order_id":%q,"fiat_currency":"CNY","fiat_amount":"88.00","tx_id":"0xwallet","paid_at":"2026-07-27T00:00:01Z"}}`,
		payment.ProviderRef, recharge.RechargeNo,
	))
	input := WebhookCallbackInput{Headers: signDujiaoPayWebhook(body, "test-dujiaopay-webhook-secret"), Body: body, Context: t.Context()}
	setActive := func(active bool) {
		t.Helper()
		if err := db.Model(channel).Update("is_active", active).Error; err != nil {
			t.Fatal(err)
		}
	}
	setActive(false)
	if _, _, err := svc.HandleDujiaoPayWebhook(input); !errors.Is(err, ErrPaymentChannelNotFound) {
		t.Fatalf("disabled channel was considered: %v", err)
	}
	setActive(true)
	invalid := input
	invalid.Headers = signDujiaoPayWebhook(body, "wrong-secret")
	if _, _, err := svc.HandleDujiaoPayWebhook(invalid); err == nil {
		t.Fatal("invalid signature accepted")
	}
	updated, status, err := svc.HandleDujiaoPayWebhook(input)
	if err != nil || status != constants.PaymentStatusSuccess || updated == nil || updated.ID != payment.ID {
		t.Fatalf("verified historical callback: status %q, err %v", status, err)
	}
	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)
}

func TestHandleDujiaoPayWebhookMarksOrderPaid(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel := createDujiaoPayChannelFixture(t, db)
	now := time.Now()
	order := &orderdomain.Order{
		OrderNo:          fmt.Sprintf("DJ-DUJIAOPAY-%d", now.UnixNano()),
		UserID:           1,
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "CNY",
		OriginalAmount:   money.FromDecimal(decimal.NewFromInt(88)),
		TotalAmount:      money.FromDecimal(decimal.NewFromInt(88)),
		OnlinePaidAmount: money.FromDecimal(decimal.NewFromInt(88)),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}
	payment := &paymentdomain.Payment{
		OrderID:         order.ID,
		ChannelID:       channel.ID,
		ProviderType:    constants.PaymentProviderDujiaoPay,
		ChannelType:     channel.ChannelType,
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.NewFromInt(88)),
		Currency:        "CNY",
		Status:          constants.PaymentStatusPending,
		GatewayOrderNo:  fmt.Sprintf("PAY-DUJIAOPAY-%d", now.UnixNano()),
		ProviderRef:     fmt.Sprintf("do_order_%d", now.UnixNano()),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	body := []byte(fmt.Sprintf(
		`{"event_id":"evt-order-paid","event_type":"order.paid","event_version":"v1","created_at":"2026-07-27T00:00:00Z","data":{"order_id":%q,"merchant_order_id":%q,"fiat_currency":"CNY","fiat_amount":"88.00","tx_id":"0xorder"}}`,
		payment.ProviderRef,
		payment.GatewayOrderNo,
	))
	updated, status, err := svc.HandleDujiaoPayWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   signDujiaoPayWebhook(body, "test-dujiaopay-webhook-secret"),
		Body:      body,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("HandleDujiaoPayWebhook failed: %v", err)
	}
	if status != constants.PaymentStatusSuccess || updated == nil || updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("webhook result status=%q payment=%+v", status, updated)
	}
	var storedOrder orderdomain.Order
	if err := db.First(&storedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if storedOrder.Status != constants.OrderStatusPaid || storedOrder.PaidAt == nil {
		t.Fatalf("DujiaoPay webhook did not mark order paid: %+v", storedOrder)
	}
}

func TestHandleDujiaoPayWebhookRejectsMismatchedMerchantOrderID(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel, payment, recharge := createDujiaoPayWalletWebhookFixture(t, db)

	body := []byte(fmt.Sprintf(
		`{"event_id":"evt-wallet-mismatch","event_type":"order.paid","event_version":"v1","created_at":"2026-07-27T00:00:00Z","data":{"order_id":%q,"merchant_order_id":"WRONG-MERCHANT-ORDER","fiat_currency":"CNY","fiat_amount":"88.00","tx_id":"0xmismatch"}}`,
		payment.ProviderRef,
	))
	headers := signDujiaoPayWebhook(body, "test-dujiaopay-webhook-secret")

	if _, _, err := svc.HandleDujiaoPayWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   headers,
		Body:      body,
		Context:   context.Background(),
	}); err != ErrPaymentInvalid {
		t.Fatalf("mismatched merchant order error = %v, want ErrPaymentInvalid", err)
	}

	var storedRecharge walletdomain.RechargeOrder
	if err := db.First(&storedRecharge, recharge.ID).Error; err != nil {
		t.Fatalf("reload recharge failed: %v", err)
	}
	if storedRecharge.Status != constants.WalletRechargeStatusPending {
		t.Fatalf("mismatched webhook changed recharge status to %s", storedRecharge.Status)
	}
}

func TestHandleDujiaoPayWebhookAdoptsSignedCurrencyForLegacyPendingPayment(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel, payment, recharge := createDujiaoPayWalletWebhookFixture(t, db)
	channel.ConfigJSON["fiat_currency"] = "USD"
	if err := db.Model(channel).Update("config_json", channel.ConfigJSON).Error; err != nil {
		t.Fatalf("update channel fiat currency: %v", err)
	}

	body := []byte(fmt.Sprintf(
		`{"event_id":"evt-wallet-legacy-currency","event_type":"order.paid","event_version":"v1","created_at":"2026-07-27T00:00:00Z","data":{"order_id":%q,"merchant_order_id":%q,"fiat_currency":"USD","fiat_amount":"88.00","tx_id":"0xlegacycurrency"}}`,
		payment.ProviderRef,
		recharge.RechargeNo,
	))
	updated, status, err := svc.HandleDujiaoPayWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   signDujiaoPayWebhook(body, "test-dujiaopay-webhook-secret"),
		Body:      body,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("legacy DujiaoPay webhook failed: %v", err)
	}
	if status != constants.PaymentStatusSuccess || updated == nil || updated.Currency != "USD" {
		t.Fatalf("legacy webhook status=%q payment=%+v", status, updated)
	}

	var stored paymentdomain.Payment
	if err := db.First(&stored, payment.ID).Error; err != nil {
		t.Fatalf("reload payment: %v", err)
	}
	if stored.Currency != "USD" {
		t.Fatalf("stored currency = %q, want signed legacy currency USD", stored.Currency)
	}
	if got := stored.ProviderPayload[paymentcontract.GatewayPayloadFiatCurrencySent]; got != "USD" {
		t.Fatalf("stored fiat currency snapshot = %#v, want USD", got)
	}
}

func TestHandleDujiaoPayWebhookKeepsStrictCurrencyCheckForSnapshottedPayment(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel, payment, recharge := createDujiaoPayWalletWebhookFixture(t, db)
	payment.ProviderPayload = jsonmap.JSON{
		paymentcontract.GatewayPayloadFiatCurrencySent: "CNY",
	}
	if err := db.Model(payment).Update("provider_payload", payment.ProviderPayload).Error; err != nil {
		t.Fatalf("store payment fiat currency snapshot: %v", err)
	}

	body := []byte(fmt.Sprintf(
		`{"event_id":"evt-wallet-strict-currency","event_type":"order.paid","event_version":"v1","created_at":"2026-07-27T00:00:00Z","data":{"order_id":%q,"merchant_order_id":%q,"fiat_currency":"USD","fiat_amount":"88.00","tx_id":"0xstrictcurrency"}}`,
		payment.ProviderRef,
		recharge.RechargeNo,
	))
	if _, _, err := svc.HandleDujiaoPayWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   signDujiaoPayWebhook(body, "test-dujiaopay-webhook-secret"),
		Body:      body,
		Context:   context.Background(),
	}); err != ErrPaymentCurrencyMismatch {
		t.Fatalf("snapshotted currency mismatch error = %v, want ErrPaymentCurrencyMismatch", err)
	}

	var stored paymentdomain.Payment
	if err := db.First(&stored, payment.ID).Error; err != nil {
		t.Fatalf("reload payment: %v", err)
	}
	if stored.Status != constants.PaymentStatusPending || stored.Currency != "CNY" {
		t.Fatalf("strict mismatch changed payment: %+v", stored)
	}
}

func createDujiaoPayWalletWebhookFixture(t *testing.T, db *gorm.DB) (*paymentdomain.PaymentChannel, *paymentdomain.Payment, *walletdomain.RechargeOrder) {
	t.Helper()
	channel := createDujiaoPayChannelFixture(t, db)
	now := time.Now()
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)
	providerRef := fmt.Sprintf("do_wallet_%d", now.UnixNano())
	if err := db.Model(payment).Updates(map[string]interface{}{
		"channel_id":       channel.ID,
		"provider_type":    constants.PaymentProviderDujiaoPay,
		"channel_type":     channel.ChannelType,
		"interaction_mode": constants.PaymentInteractionRedirect,
		"gateway_order_no": recharge.RechargeNo,
		"provider_ref":     providerRef,
	}).Error; err != nil {
		t.Fatalf("update DujiaoPay payment fixture failed: %v", err)
	}
	payment.ChannelID = channel.ID
	payment.ProviderType = constants.PaymentProviderDujiaoPay
	payment.ChannelType = channel.ChannelType
	payment.InteractionMode = constants.PaymentInteractionRedirect
	payment.GatewayOrderNo = recharge.RechargeNo
	payment.ProviderRef = providerRef
	return channel, payment, recharge
}

func createDujiaoPayChannelFixture(t *testing.T, db *gorm.DB) *paymentdomain.PaymentChannel {
	t.Helper()
	now := time.Now()
	channel := &paymentdomain.PaymentChannel{
		Name:            "DujiaoPay test",
		ProviderType:    constants.PaymentProviderDujiaoPay,
		ChannelType:     "tron-usdt",
		InteractionMode: constants.PaymentInteractionRedirect,
		ConfigJSON: jsonmap.JSON{
			"api_base_url":   "https://pay.example.test",
			"api_key_id":     "test-key",
			"api_secret":     "test-api-secret",
			"webhook_secret": "test-dujiaopay-webhook-secret",
			"order_mode":     constants.PaymentDujiaoPayOrderModeTransaction,
			"chain":          "tron",
			"token_id":       "tron-usdt",
			"fiat_currency":  "CNY",
		},
		IsActive:  true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create DujiaoPay channel failed: %v", err)
	}
	return channel
}

func signDujiaoPayWebhook(body []byte, secret string) map[string]string {
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestamp + "."))
	_, _ = mac.Write(body)
	return map[string]string{
		"DJP-Webhook-Timestamp": timestamp,
		"DJP-Webhook-Signature": hex.EncodeToString(mac.Sum(nil)),
	}
}

func createWalletRechargeFixture(t *testing.T, db *gorm.DB, paymentStatus string, rechargeStatus string) (*paymentdomain.Payment, *walletdomain.RechargeOrder) {
	t.Helper()
	now := time.Now()
	payment := &paymentdomain.Payment{
		OrderID:         0,
		ChannelID:       1,
		ProviderType:    constants.PaymentProviderOfficial,
		ChannelType:     constants.PaymentChannelTypeWechat,
		InteractionMode: constants.PaymentInteractionQR,
		Amount:          money.FromDecimal(decimal.NewFromInt(88)),
		FeeRate:         money.FromDecimal(decimal.Zero),
		FeeAmount:       money.FromDecimal(decimal.Zero),
		Currency:        "CNY",
		Status:          paymentStatus,
		ProviderRef:     fmt.Sprintf("RECHARGE-PAY-%d", now.UnixNano()),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if paymentStatus == constants.PaymentStatusSuccess {
		payment.PaidAt = &now
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	recharge := &walletdomain.RechargeOrder{
		RechargeNo:      fmt.Sprintf("WRTEST%d", now.UnixNano()),
		UserID:          1,
		PaymentID:       payment.ID,
		ChannelID:       1,
		ProviderType:    constants.PaymentProviderOfficial,
		ChannelType:     constants.PaymentChannelTypeWechat,
		InteractionMode: constants.PaymentInteractionQR,
		Amount:          money.FromDecimal(decimal.NewFromInt(88)),
		PayableAmount:   money.FromDecimal(decimal.NewFromInt(88)),
		FeeRate:         money.FromDecimal(decimal.Zero),
		FeeAmount:       money.FromDecimal(decimal.Zero),
		Currency:        "CNY",
		Status:          rechargeStatus,
		Remark:          "test",
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if rechargeStatus == constants.WalletRechargeStatusSuccess {
		recharge.PaidAt = &now
	}
	if err := db.Create(recharge).Error; err != nil {
		t.Fatalf("create recharge failed: %v", err)
	}
	return payment, recharge
}

func buildWalletRechargeCallbackInput(payment *paymentdomain.Payment, recharge *walletdomain.RechargeOrder, status string, providerRef string) PaymentCallbackInput {
	return PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     recharge.RechargeNo,
		ChannelID:   payment.ChannelID,
		Status:      status,
		ProviderRef: providerRef,
		Amount:      payment.Amount,
		Currency:    payment.Currency,
		PaidAt:      ptrTime(time.Now()),
		Payload: jsonmap.JSON{
			"provider_ref": providerRef,
			"status":       status,
		},
	}
}

func assertWalletRechargeSuccessState(t *testing.T, db *gorm.DB, paymentID uint, rechargeID uint, userID uint, rechargeAmount decimal.Decimal) {
	t.Helper()

	var refreshedPayment paymentdomain.Payment
	if err := db.First(&refreshedPayment, paymentID).Error; err != nil {
		t.Fatalf("reload payment failed: %v", err)
	}
	if refreshedPayment.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusSuccess, refreshedPayment.Status)
	}
	if refreshedPayment.PaidAt == nil {
		t.Fatalf("payment should set paid_at")
	}

	var refreshedRecharge walletdomain.RechargeOrder
	if err := db.First(&refreshedRecharge, rechargeID).Error; err != nil {
		t.Fatalf("reload recharge failed: %v", err)
	}
	if refreshedRecharge.Status != constants.WalletRechargeStatusSuccess {
		t.Fatalf("recharge status want %s got %s", constants.WalletRechargeStatusSuccess, refreshedRecharge.Status)
	}
	if refreshedRecharge.PaidAt == nil {
		t.Fatalf("recharge should set paid_at")
	}

	var account walletdomain.Account
	if err := db.Where("user_id = ?", userID).First(&account).Error; err != nil {
		t.Fatalf("reload wallet account failed: %v", err)
	}
	if !account.Balance.Decimal.Equal(rechargeAmount) {
		t.Fatalf("wallet balance want %s got %s", rechargeAmount.String(), account.Balance.String())
	}
}

func ptrTime(v time.Time) *time.Time {
	return &v
}

func TestConfirmManualPaymentMarksPaymentAndOrderPaid(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	now := time.Now()
	order := &orderdomain.Order{
		OrderNo:        "DJMANUALCONFIRM001",
		Status:         constants.OrderStatusPendingPayment,
		Currency:       "CNY",
		OriginalAmount: money.FromDecimal(decimal.NewFromInt(100)),
		TotalAmount:    money.FromDecimal(decimal.NewFromInt(100)),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}
	payment := &paymentdomain.Payment{
		OrderID:         order.ID,
		ChannelID:       1,
		ProviderType:    manualQRProviderType,
		ChannelType:     constants.PaymentChannelTypeWechat,
		InteractionMode: constants.PaymentInteractionQR,
		Amount:          money.FromDecimal(decimal.NewFromInt(100)),
		Currency:        "CNY",
		Status:          constants.PaymentStatusPending,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	updated, err := svc.ConfirmManualPayment(payment.ID, receiptEvidence(t, db, payment.ID))
	if err != nil {
		t.Fatalf("confirm manual payment failed: %v", err)
	}
	if updated.Status != constants.PaymentStatusSuccess || updated.PaidAt == nil {
		t.Fatalf("payment not marked successful: %#v", updated)
	}

	var refreshedOrder orderdomain.Order
	if err := db.First(&refreshedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if refreshedOrder.Status != constants.OrderStatusPaid || refreshedOrder.PaidAt == nil {
		t.Fatalf("order not marked paid: %#v", refreshedOrder)
	}
}

func TestConfirmManualPaymentRejectsNonManualProvider(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment := &paymentdomain.Payment{
		ProviderType: constants.PaymentProviderOfficial,
		Amount:       money.FromDecimal(decimal.NewFromInt(100)),
		Currency:     "CNY",
		Status:       constants.PaymentStatusPending,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	if _, err := svc.ConfirmManualPayment(payment.ID); !errors.Is(err, ErrPaymentProviderNotSupported) {
		t.Fatalf("expected provider not supported, got %v", err)
	}
}

func createUnderpaidChannel(t *testing.T, db *gorm.DB, svc *PaymentService, name, channelType string) *paymentdomain.PaymentChannel {
	t.Helper()
	now := time.Now()
	channel := &paymentdomain.PaymentChannel{
		Name: name, ProviderType: constants.PaymentProviderOfficial, ChannelType: channelType,
		InteractionMode: constants.PaymentInteractionQR,
		FeeRate:         money.FromDecimal(decimal.Zero), FixedFee: money.FromDecimal(decimal.Zero),
		ConfigJSON: jsonmap.JSON{}, IsActive: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create payment channel failed: %v", err)
	}
	registerTestGateway(t, svc, channel.ProviderType, channel.ChannelType, emptyProviderRefProvider{})
	return channel
}

func createUnderpaidOrder(t *testing.T, db *gorm.DB, orderNo string, userID uint, total int64) *orderdomain.Order {
	t.Helper()
	now := time.Now()
	order := &orderdomain.Order{
		DeliveryVersion: 1, OrderNo: orderNo, UserID: userID, Status: constants.OrderStatusPendingPayment, Currency: "CNY",
		OriginalAmount: money.FromDecimal(decimal.NewFromInt(total)), TotalAmount: money.FromDecimal(decimal.NewFromInt(total)),
		DiscountAmount: money.FromDecimal(decimal.Zero), PromotionDiscountAmount: money.FromDecimal(decimal.Zero),
		WalletPaidAmount: money.FromDecimal(decimal.Zero), OnlinePaidAmount: money.FromDecimal(decimal.NewFromInt(total)),
		RefundedAmount: money.FromDecimal(decimal.Zero), CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}
	return order
}

func walletBalance(t *testing.T, db *gorm.DB, userID uint) string {
	t.Helper()
	var account walletdomain.Account
	if err := db.Where("user_id = ?", userID).First(&account).Error; err != nil {
		t.Fatalf("load wallet account failed: %v", err)
	}
	return account.Balance.StringFixed(2)
}

// 余额 5 + 渠道 A 在线 10 混合支付后切到渠道 B，余额被退回、在线应付额抬到 15。
// 此时旧的 A 链接在网关侧仍可支付，只付 10 不得履约整单。
func TestOldPaymentUnderpaidDoesNotFulfillOrder(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	now := time.Now()

	user := &userdomain.User{
		Email: "underpaid@example.com", PasswordHash: "hash", Status: constants.UserStatusActive,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	if err := db.Create(&walletdomain.Account{
		UserID: user.ID, Balance: money.FromDecimal(decimal.NewFromInt(5)), CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("create wallet account failed: %v", err)
	}

	channelA := createUnderpaidChannel(t, db, svc, "Underpaid Gateway A", constants.PaymentChannelTypeWechat)
	channelB := createUnderpaidChannel(t, db, svc, "Underpaid Gateway B", constants.PaymentChannelTypeAlipay)
	order := createUnderpaidOrder(t, db, "DJUNDERPAID001", user.ID, 15)

	resultA, err := svc.CreatePayment(CreatePaymentInput{
		OrderID: order.ID, ChannelID: channelA.ID, UseBalance: true, Context: context.Background(),
	})
	if err != nil {
		t.Fatalf("create payment on channel A failed: %v", err)
	}
	if got := resultA.Payment.Amount.StringFixed(2); got != "10.00" {
		t.Fatalf("channel A payment amount want 10.00 got %s", got)
	}

	if _, err := svc.CreatePayment(CreatePaymentInput{
		OrderID: order.ID, ChannelID: channelB.ID, UseBalance: false, Context: context.Background(),
	}); err != nil {
		t.Fatalf("switch to channel B failed: %v", err)
	}
	if got := walletBalance(t, db, user.ID); got != "5.00" {
		t.Fatalf("balance want 5.00 after switching to online payment got %s", got)
	}

	var supersededA paymentdomain.Payment
	if err := db.First(&supersededA, resultA.Payment.ID).Error; err != nil {
		t.Fatalf("reload channel A payment failed: %v", err)
	}

	paid, err := svc.HandleCallback(PaymentCallbackInput{
		PaymentID: supersededA.ID, OrderNo: order.OrderNo, ChannelID: channelA.ID,
		Status: constants.PaymentStatusSuccess, Amount: supersededA.Amount, Currency: "CNY", ProviderRef: "underpaid-ref",
	})
	if err != nil {
		t.Fatalf("handle underpaid callback failed: %v", err)
	}
	if paid.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want success got %s", paid.Status)
	}
	if paid.ExceptionCode != constants.PaymentExceptionUnderpaidSucceeded {
		t.Fatalf("exception code want %s got %s", constants.PaymentExceptionUnderpaidSucceeded, paid.ExceptionCode)
	}

	var reloadedOrder orderdomain.Order
	if err := db.First(&reloadedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if reloadedOrder.Status != constants.OrderStatusPendingPayment || reloadedOrder.PaidAt != nil {
		t.Fatalf("underpaid callback must not fulfill the order: %+v", reloadedOrder)
	}

	// 外部少付款保留到账异常，不能转为可支出的余额。
	if got := walletBalance(t, db, user.ID); got != "5.00" {
		t.Fatalf("external underpayment changed wallet: %s", got)
	}
	var credits []walletdomain.Transaction
	if err := db.Where("user_id = ? AND type = ?", user.ID, constants.WalletTxnTypeOrderUnderpaidCredit).Find(&credits).Error; err != nil {
		t.Fatal(err)
	}
	if len(credits) != 0 {
		t.Fatalf("external underpayment credited wallet: %+v", credits)
	}
	if _, err := svc.HandleCallback(PaymentCallbackInput{
		PaymentID: supersededA.ID, OrderNo: order.OrderNo, ChannelID: channelA.ID,
		Status: constants.PaymentStatusSuccess, Amount: supersededA.Amount, Currency: "CNY", ProviderRef: "underpaid-ref",
	}); err != nil {
		t.Fatal(err)
	}
	if got := walletBalance(t, db, user.ID); got != "5.00" {
		t.Fatalf("replay changed wallet: %s", got)
	}

}

// 游客订单没有钱包账户：同样不得履约，只留异常码等待人工处理。
func TestUnderpaidGuestOrderIsNotFulfilled(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel := createUnderpaidChannel(t, db, svc, "Guest Underpaid Gateway", constants.PaymentChannelTypeWechat)
	order := createUnderpaidOrder(t, db, "DJUNDERPAID002", 0, 15)

	now := time.Now()
	stale := &paymentdomain.Payment{
		OrderID: order.ID, ChannelID: channel.ID, ProviderType: channel.ProviderType, ChannelType: channel.ChannelType,
		InteractionMode: channel.InteractionMode, Amount: money.FromDecimal(decimal.NewFromInt(10)),
		FeeAmount: money.FromDecimal(decimal.Zero),
		Currency:  "CNY", Status: constants.PaymentStatusPending, QRCode: "stale-link",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(stale).Error; err != nil {
		t.Fatalf("create stale payment failed: %v", err)
	}

	paid, err := svc.HandleCallback(PaymentCallbackInput{
		PaymentID: stale.ID, OrderNo: order.OrderNo, ChannelID: channel.ID,
		Status: constants.PaymentStatusSuccess, Amount: stale.Amount, Currency: "CNY", ProviderRef: "guest-underpaid-ref",
	})
	if err != nil {
		t.Fatalf("handle guest underpaid callback failed: %v", err)
	}
	if paid.ExceptionCode != constants.PaymentExceptionUnderpaidSucceeded {
		t.Fatalf("exception code want %s got %s", constants.PaymentExceptionUnderpaidSucceeded, paid.ExceptionCode)
	}

	var reloadedOrder orderdomain.Order
	if err := db.First(&reloadedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if reloadedOrder.Status != constants.OrderStatusPendingPayment || reloadedOrder.PaidAt != nil {
		t.Fatalf("guest underpaid callback must not fulfill the order: %+v", reloadedOrder)
	}
}

// 足额支付不受影响：金额守恒校验只拦欠额，不改变正常履约路径。
func TestFullyPaidCallbackStillFulfillsOrder(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel := createUnderpaidChannel(t, db, svc, "Full Amount Gateway", constants.PaymentChannelTypeWechat)
	order := createUnderpaidOrder(t, db, "DJUNDERPAID003", 0, 15)

	created, err := svc.CreatePayment(CreatePaymentInput{
		OrderID: order.ID, ChannelID: channel.ID, Context: context.Background(),
	})
	if err != nil {
		t.Fatalf("create payment failed: %v", err)
	}
	paid, err := svc.HandleCallback(PaymentCallbackInput{
		PaymentID: created.Payment.ID, OrderNo: order.OrderNo, ChannelID: channel.ID,
		Status: constants.PaymentStatusSuccess, Amount: created.Payment.Amount, Currency: "CNY", ProviderRef: "full-ref",
	})
	if err != nil {
		t.Fatalf("handle full amount callback failed: %v", err)
	}
	if paid.ExceptionCode != "" {
		t.Fatalf("full amount payment should not be flagged, got %s", paid.ExceptionCode)
	}

	var reloadedOrder orderdomain.Order
	if err := db.First(&reloadedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if reloadedOrder.Status != constants.OrderStatusPaid || reloadedOrder.PaidAt == nil {
		t.Fatalf("full amount payment should fulfill the order: %+v", reloadedOrder)
	}
}

// 余额分配在"用余额 → 改在线 → 再用余额"之间来回切换时，每一轮都必须真实扣款。
// 轮次幂等键缺失时第二轮会命中上一轮早已退回的流水，订单被标记为已用余额、钱包却没扣钱。
func TestWalletBalanceReappliedAfterReleaseDebitsAgain(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	now := time.Now()

	user := &userdomain.User{
		Email: "reapply@example.com", PasswordHash: "hash", Status: constants.UserStatusActive,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	if err := db.Create(&walletdomain.Account{
		UserID: user.ID, Balance: money.FromDecimal(decimal.NewFromInt(5)), CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("create wallet account failed: %v", err)
	}

	channelA := createUnderpaidChannel(t, db, svc, "Reapply Gateway A", constants.PaymentChannelTypeWechat)
	channelB := createUnderpaidChannel(t, db, svc, "Reapply Gateway B", constants.PaymentChannelTypeAlipay)
	order := createUnderpaidOrder(t, db, "DJUNDERPAID004", user.ID, 15)

	if _, err := svc.CreatePayment(CreatePaymentInput{
		OrderID: order.ID, ChannelID: channelA.ID, UseBalance: true, Context: context.Background(),
	}); err != nil {
		t.Fatalf("first wallet allocation failed: %v", err)
	}
	if got := walletBalance(t, db, user.ID); got != "0.00" {
		t.Fatalf("balance want 0.00 after first allocation got %s", got)
	}

	if _, err := svc.CreatePayment(CreatePaymentInput{
		OrderID: order.ID, ChannelID: channelB.ID, UseBalance: false, Context: context.Background(),
	}); err != nil {
		t.Fatalf("switch to online payment failed: %v", err)
	}
	if got := walletBalance(t, db, user.ID); got != "5.00" {
		t.Fatalf("balance want 5.00 after release got %s", got)
	}

	result, err := svc.CreatePayment(CreatePaymentInput{
		OrderID: order.ID, ChannelID: channelA.ID, UseBalance: true, Context: context.Background(),
	})
	if err != nil {
		t.Fatalf("second wallet allocation failed: %v", err)
	}
	if got := walletBalance(t, db, user.ID); got != "0.00" {
		t.Fatalf("balance want 0.00 after re-applying the balance got %s", got)
	}
	if got := result.WalletPaidAmount.StringFixed(2); got != "5.00" {
		t.Fatalf("wallet_paid_amount want 5.00 got %s", got)
	}
	if got := result.Payment.Amount.StringFixed(2); got != "10.00" {
		t.Fatalf("online payment amount want 10.00 got %s", got)
	}

	var reloadedOrder orderdomain.Order
	if err := db.First(&reloadedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if got := reloadedOrder.WalletPaidAmount.StringFixed(2); got != "5.00" {
		t.Fatalf("order wallet_paid_amount want 5.00 got %s", got)
	}
}

func TestPaymentCoveredOrderAmountConversion(t *testing.T) {
	for _, tc := range []struct{ name, amount, fee, rate, want string }{
		{"same currency", "105", "5", "", "100"},
		{"converted", "11", "0", "0.11", "100"},
		{"converted fee", "11.55", "5", "0.11", "100"},
		{"underpaid converted", "5.5", "0", "0.11", "50"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &paymentdomain.Payment{Amount: money.FromDecimal(decimal.RequireFromString(tc.amount)), FeeAmount: money.FromDecimal(decimal.RequireFromString(tc.fee))}
			if tc.rate != "" {
				p.ProviderPayload = jsonmap.JSON{"exchange_rate": tc.rate}
			}
			if got := paymentCoveredOrderAmount(p, p.Amount.Decimal); got.String() != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
		})
	}
}

func TestClosedOrderCallbackDoesNotResurrectOrder(t *testing.T) {
	for _, status := range []string{constants.OrderStatusCanceled, constants.OrderStatusDelivered} {
		t.Run(status, func(t *testing.T) {
			svc, db := setupPaymentServiceWalletTest(t)
			channel := createUnderpaidChannel(t, db, svc, "Closed", constants.PaymentChannelTypeWechat)
			order := createUnderpaidOrder(t, db, "DJCLOSED"+status, 0, 15)
			payment := &paymentdomain.Payment{OrderID: order.ID, ChannelID: channel.ID, ProviderType: channel.ProviderType, ChannelType: channel.ChannelType, InteractionMode: channel.InteractionMode, Amount: money.FromDecimal(decimal.NewFromInt(15)), Currency: "CNY", Status: constants.PaymentStatusPending}
			if err := db.Create(payment).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(order).Update("status", status).Error; err != nil {
				t.Fatal(err)
			}
			got, err := svc.HandleCallback(PaymentCallbackInput{PaymentID: payment.ID, OrderNo: order.OrderNo, ChannelID: channel.ID, Status: constants.PaymentStatusSuccess, Amount: payment.Amount, Currency: "CNY"})
			if err != nil {
				t.Fatal(err)
			}
			if got.ExceptionCode == "" {
				t.Fatal("missing exception")
			}
			var saved orderdomain.Order
			if err := db.First(&saved, order.ID).Error; err != nil {
				t.Fatal(err)
			}
			if saved.Status != status {
				t.Fatalf("status changed to %s", saved.Status)
			}
		})
	}
}

func TestExpiredPaymentFailureDoesNotReleaseNewWalletAllocation(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	// The old link expired while a newer payment owns the current allocation.
	channel := createUnderpaidChannel(t, db, svc, "Old failed link", constants.PaymentChannelTypeWechat)
	order := createUnderpaidOrder(t, db, "DJOLDFAILED", 42, 15)
	if err := db.Model(order).Update("wallet_paid_amount", 5).Error; err != nil {
		t.Fatal(err)
	}
	old := &paymentdomain.Payment{OrderID: order.ID, ChannelID: channel.ID, ProviderType: channel.ProviderType, ChannelType: channel.ChannelType, Amount: money.FromDecimal(decimal.NewFromInt(10)), Currency: "CNY", Status: constants.PaymentStatusExpired}
	if err := db.Create(old).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.HandleCallback(PaymentCallbackInput{PaymentID: old.ID, OrderNo: order.OrderNo, ChannelID: channel.ID, Status: constants.PaymentStatusFailed}); err != nil {
		t.Fatal(err)
	}
	var saved orderdomain.Order
	if err := db.First(&saved, order.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.WalletPaidAmount.StringFixed(2) != "5.00" {
		t.Fatalf("new wallet allocation released: %s", saved.WalletPaidAmount)
	}
}

func TestConvertedPaymentUsesOriginalSnapshotAfterRounding(t *testing.T) {
	p := &paymentdomain.Payment{Amount: money.FromDecimal(decimal.RequireFromString("0.01")), ProviderPayload: jsonmap.JSON{"original_amount": "0.10", "exchange_rate": "0.11"}}
	if got := paymentCoveredOrderAmount(p, p.Amount.Decimal); !got.Equal(decimal.RequireFromString("0.10")) {
		t.Fatalf("rounded full payment covers %s", got)
	}
	merged := mergeProviderPayload(p.ProviderPayload, jsonmap.JSON{"original_amount": "999", "exchange_rate": "0.000001"})
	if merged["original_amount"] != "0.10" || merged["exchange_rate"] != "0.11" {
		t.Fatalf("snapshot overwritten: %v", merged)
	}
}

type callbackReadRaceStore struct {
	paymentcontract.Store
	afterRead func()
}

func (s *callbackReadRaceStore) GetByID(id uint) (*paymentdomain.Payment, error) {
	p, err := s.Store.GetByID(id)
	if err == nil && s.afterRead != nil {
		s.afterRead()
	}
	return p, err
}
func TestSameStatusCallbackDoesNotOverwriteConcurrentSuccess(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	order := createUnderpaidOrder(t, db, "DJCALLBACKRACE", 0, 15)
	payment := &paymentdomain.Payment{OrderID: order.ID, ChannelID: 1, ProviderType: constants.PaymentProviderOfficial, ChannelType: constants.PaymentChannelTypeWechat, Amount: money.FromDecimal(decimal.NewFromInt(15)), Currency: "CNY", Status: constants.PaymentStatusPending}
	if err := db.Create(payment).Error; err != nil {
		t.Fatal(err)
	}
	svc.paymentRepo = &callbackReadRaceStore{Store: svc.paymentRepo, afterRead: func() {
		if err := db.Model(payment).Updates(map[string]interface{}{"status": constants.PaymentStatusSuccess, "exception_code": constants.PaymentExceptionUnderpaidSucceeded}).Error; err != nil {
			t.Fatal(err)
		}
	}}
	got, err := svc.HandleCallback(PaymentCallbackInput{PaymentID: payment.ID, Status: constants.PaymentStatusPending, Payload: jsonmap.JSON{"late_pending": true}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != constants.PaymentStatusSuccess || got.ExceptionCode != constants.PaymentExceptionUnderpaidSucceeded {
		t.Fatalf("concurrent success overwritten: %+v", got)
	}
	var saved paymentdomain.Payment
	if err := db.First(&saved, payment.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Status != constants.PaymentStatusSuccess || saved.ExceptionCode != constants.PaymentExceptionUnderpaidSucceeded {
		t.Fatalf("stored success overwritten: %+v", saved)
	}
}

func TestConfirmExpiredManualPaymentUsesNormalGuards(t *testing.T) {
	for _, tc := range []struct {
		name, status, exception string
		amount                  int64
	}{
		{"underpaid", constants.OrderStatusPendingPayment, constants.PaymentExceptionUnderpaidSucceeded, 10},
		{"closed", constants.OrderStatusCanceled, constants.PaymentExceptionClosedOrderSucceeded, 15},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, db := setupPaymentServiceWalletTest(t)
			order := createUnderpaidOrder(t, db, "DJMANUALEXPIRED"+tc.name, 0, 15)
			if err := db.Model(order).Update("status", tc.status).Error; err != nil {
				t.Fatal(err)
			}
			old := &paymentdomain.Payment{OrderID: order.ID, ChannelID: 1, ProviderType: manualQRProviderType, ChannelType: constants.PaymentChannelTypeWechat, Amount: money.FromDecimal(decimal.NewFromInt(tc.amount)), Currency: "CNY", Status: constants.PaymentStatusExpired}
			if err := db.Create(old).Error; err != nil {
				t.Fatal(err)
			}
			got, err := svc.ConfirmManualPayment(old.ID, receiptEvidence(t, db, old.ID))
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != constants.PaymentStatusSuccess || got.ExceptionCode != tc.exception {
				t.Fatalf("unexpected payment: %+v", got)
			}
			var saved orderdomain.Order
			if err := db.First(&saved, order.ID).Error; err != nil {
				t.Fatal(err)
			}
			if saved.Status != tc.status || saved.PaidAt != nil {
				t.Fatalf("order incorrectly fulfilled: %+v", saved)
			}
		})
	}
}

func TestRechargeSameStatusCallbackDoesNotOverwriteConcurrentSuccess(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)
	svc.paymentRepo = &callbackReadRaceStore{Store: svc.paymentRepo, afterRead: func() {
		if err := db.Model(payment).Update("status", constants.PaymentStatusSuccess).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(recharge).Update("status", constants.WalletRechargeStatusSuccess).Error; err != nil {
			t.Fatal(err)
		}
	}}
	got, err := svc.HandleCallback(PaymentCallbackInput{PaymentID: payment.ID, Status: constants.PaymentStatusPending, Payload: jsonmap.JSON{"late_pending": true}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != constants.PaymentStatusSuccess {
		t.Fatalf("concurrent recharge success overwritten: %s", got.Status)
	}
	var saved paymentdomain.Payment
	if err := db.First(&saved, payment.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Status != constants.PaymentStatusSuccess {
		t.Fatalf("stored recharge success overwritten: %s", saved.Status)
	}
}

type failingAffiliate struct{}

func (failingAffiliate) HandleOrderPaid(uint) error { return errors.New("db busy") }

type affiliateRetryQueue struct {
	paymentcontract.Queue
	retried []uint
}

func (q *affiliateRetryQueue) Enabled() bool                         { return true }
func (q *affiliateRetryQueue) EnqueueOrderAutoFulfill(uint) error    { return nil }
func (q *affiliateRetryQueue) EnqueueStatusEmail(uint, string) error { return nil }
func (q *affiliateRetryQueue) EnqueueTimeoutCancel(uint, time.Duration) error {
	return nil
}
func (q *affiliateRetryQueue) EnqueueAffiliateOrderPaid(orderID uint) error {
	q.retried = append(q.retried, orderID)
	return nil
}

// 支付已提交后佣金写入失败，必须交给队列重试，而不是只记日志导致佣金永久丢失。
func TestEnqueueOrderPaidAsyncRetriesFailedAffiliateCommission(t *testing.T) {
	queue := &affiliateRetryQueue{}
	svc := &PaymentService{affiliateSvc: failingAffiliate{}, queue: queue}
	order := &orderdomain.Order{ID: 42, Items: []orderdomain.OrderItem{{FulfillmentType: constants.FulfillmentTypeAuto}}}
	svc.enqueueOrderPaidAsync(order, nil, zap.NewNop().Sugar())
	if len(queue.retried) != 1 || queue.retried[0] != 42 {
		t.Fatalf("expected affiliate retry enqueued for order 42, got %v", queue.retried)
	}
}

func TestCreatePaymentAfterRewardDebtRecharge(t *testing.T) {
	for _, tc := range []struct {
		name                                     string
		recharge, total, wallet, online, balance int64
	}{
		{"debt", 0, 99, 0, 99, -5}, {"partial-recharge", 2, 99, 0, 99, -3},
		{"cleared", 5, 99, 0, 99, 0}, {"mixed-payment", 8, 99, 3, 96, 0},
		{"wallet-only", 8, 2, 2, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, db := setupPaymentServiceWalletTest(t)
			m := func(n int64) money.Amount { return money.FromDecimal(decimal.NewFromInt(n)) }
			user := userdomain.User{Email: "debt-payment@example.test", PasswordHash: "hash", Status: constants.UserStatusActive}
			if err := db.Create(&user).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&walletdomain.Account{UserID: user.ID, Balance: m(-5)}).Error; err != nil {
				t.Fatal(err)
			}
			if tc.recharge > 0 {
				if _, _, err := svc.walletSvc.Recharge(walletcontract.RechargeInput{UserID: user.ID, Amount: m(tc.recharge), Currency: "CNY"}); err != nil {
					t.Fatal(err)
				}
			}
			order := createUnderpaidOrder(t, db, "DEBT-PAY", user.ID, tc.total)
			var channelID uint
			if tc.online > 0 {
				channelID = createUnderpaidChannel(t, db, svc, "Local test gateway", constants.PaymentChannelTypeWechat).ID
			}
			result, err := svc.CreatePayment(CreatePaymentInput{OrderID: order.ID, ChannelID: channelID, UseBalance: true, Context: context.Background()})
			if tc.recharge < 5 {
				if !errors.Is(err, walletcontract.ErrOutstandingDebt) {
					t.Fatalf("debt payment must be blocked: %v", err)
				}
				_, err = svc.CreatePayment(CreatePaymentInput{OrderID: order.ID, ChannelID: channelID, UseBalance: false, Context: context.Background()})
				if !errors.Is(err, walletcontract.ErrOutstandingDebt) {
					t.Fatalf("online-only bypass must be blocked: %v", err)
				}
				var count int64
				if err := db.Model(&paymentdomain.Payment{}).Where("order_id = ?", order.ID).Count(&count).Error; err != nil || count != 0 {
					t.Fatalf("blocked payment records=%d err=%v", count, err)
				}
				if got := walletBalance(t, db, user.ID); got != decimal.NewFromInt(tc.balance).StringFixed(2) {
					t.Fatalf("blocked balance=%s", got)
				}
				if err := svc.paymentRepo.WithinTransaction(func(tx paymentcontract.Transaction) error {
					_, _, err := svc.walletSvc.CreditInTransaction(tx.Wallets(), walletcontract.CreditInput{UserID: user.ID, Amount: m(5 - tc.recharge), Currency: "CNY", Reference: "debt-clear-final"})
					return err
				}); err != nil {
					t.Fatal(err)
				}
				resumed, err := svc.CreatePayment(CreatePaymentInput{OrderID: order.ID, ChannelID: channelID, UseBalance: false, Context: context.Background()})
				if err != nil || resumed == nil || resumed.Payment == nil || !resumed.Payment.Amount.Decimal.Equal(decimal.NewFromInt(99)) {
					t.Fatalf("cleared debt did not resume online payment: %+v %v", resumed, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var actual orderdomain.Order
			if err := db.First(&actual, order.ID).Error; err != nil {
				t.Fatal(err)
			}
			if !actual.WalletPaidAmount.Decimal.Equal(decimal.NewFromInt(tc.wallet)) || !actual.OnlinePaidAmount.Decimal.Equal(decimal.NewFromInt(tc.online)) {
				t.Fatalf("allocation wallet=%s online=%s", actual.WalletPaidAmount, actual.OnlinePaidAmount)
			}
			wantPayment := tc.online
			var persistedPayment paymentdomain.Payment
			if err := db.Where("order_id = ?", order.ID).First(&persistedPayment).Error; err != nil {
				t.Fatal(err)
			}
			if tc.online == 0 {
				wantPayment = tc.wallet
				if !result.OrderPaid || persistedPayment.Status != constants.PaymentStatusSuccess || actual.PaidAt == nil {
					t.Fatal("wallet-only order not paid")
				}
			} else if actual.PaidAt != nil {
				t.Fatal("unpaid online portion marked paid")
			}
			if !persistedPayment.Amount.Decimal.Equal(decimal.NewFromInt(wantPayment)) {
				t.Fatalf("payment=%s want=%d", persistedPayment.Amount, wantPayment)
			}
			if got := walletBalance(t, db, user.ID); got != decimal.NewFromInt(tc.balance).StringFixed(2) {
				t.Fatalf("balance=%s", got)
			}
			var debits []walletdomain.Transaction
			if err := db.Where("user_id = ? AND type = ?", user.ID, constants.WalletTxnTypeOrderPay).Find(&debits).Error; err != nil {
				t.Fatal(err)
			}
			if tc.wallet == 0 && len(debits) != 0 {
				t.Fatal("debt generated wallet debit")
			}
			if tc.wallet > 0 && (len(debits) != 1 || !debits[0].Amount.Decimal.Equal(decimal.NewFromInt(tc.wallet))) {
				t.Fatalf("wrong debits %+v", debits)
			}
			t.Logf("recharge=%d order=%d wallet=%d online=%d remaining=%d", tc.recharge, tc.total, tc.wallet, tc.online, tc.balance)
		})
	}
}

func TestOldPaymentLinkWithRewardDebtRetainsExternalFundsForReview(t *testing.T) {
	for _, debt := range []int64{5, 20} {
		t.Run(decimal.NewFromInt(debt).String(), func(t *testing.T) {
			svc, db := setupPaymentServiceWalletTest(t)
			m := func(n int64) money.Amount { return money.FromDecimal(decimal.NewFromInt(n)) }
			user := userdomain.User{Email: "debt-callback@example.test", PasswordHash: "hash", Status: constants.UserStatusActive}
			if err := db.Create(&user).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&walletdomain.Account{UserID: user.ID, Balance: m(0)}).Error; err != nil {
				t.Fatal(err)
			}
			channel := createUnderpaidChannel(t, db, svc, "Debt callback gateway", constants.PaymentChannelTypeWechat)
			order := createUnderpaidOrder(t, db, "DEBT-OLD-LINK", user.ID, 15)
			created, err := svc.CreatePayment(CreatePaymentInput{OrderID: order.ID, ChannelID: channel.ID, Context: context.Background()})
			if err != nil {
				t.Fatal(err)
			}
			// 已获取付款链接后，其他订单退款扣回奖励导致欠额。
			if err := db.Model(&walletdomain.Account{}).Where("user_id = ?", user.ID).Update("balance", m(-debt)).Error; err != nil {
				t.Fatal(err)
			}
			input := PaymentCallbackInput{PaymentID: created.Payment.ID, OrderNo: order.OrderNo, ChannelID: channel.ID, Status: constants.PaymentStatusSuccess, Amount: created.Payment.Amount, Currency: "CNY", ProviderRef: "debt-old-link-paid"}
			for i := 0; i < 2; i++ {
				paid, err := svc.HandleCallback(input)
				if err != nil {
					t.Fatal(err)
				}
				if paid.Status != constants.PaymentStatusSuccess || paid.ExceptionCode != constants.PaymentExceptionDebtBlockedSucceeded {
					t.Fatalf("payment=%+v", paid)
				}
				var actual orderdomain.Order
				if err := db.First(&actual, order.ID).Error; err != nil {
					t.Fatal(err)
				}
				if actual.Status != constants.OrderStatusPendingPayment || actual.PaidAt != nil {
					t.Fatal("debt callback fulfilled order")
				}
				if got := walletBalance(t, db, user.ID); got != decimal.NewFromInt(-debt).StringFixed(2) {
					t.Fatalf("balance=%s", got)
				}
			}
			var credits []walletdomain.Transaction
			if err := db.Where("user_id = ? AND type = ?", user.ID, constants.WalletTxnTypeOrderDebtCredit).Find(&credits).Error; err != nil {
				t.Fatal(err)
			}
			if len(credits) != 0 {
				t.Fatalf("external payment offset wallet debt: %+v", credits)
			}

		})
	}
}

// The zero-day policy uses the existing administrator-confirmed payment event;
// visiting the reward endpoint before confirmation must never unlock a reward.
type immediateGPTRewardSettings struct{}

func (immediateGPTRewardSettings) GetAffiliateSetting() (settingsintegration.AffiliateSetting, error) {
	return settingsintegration.AffiliateSetting{Enabled: true, RewardMode: settingsintegration.AffiliateRewardModeGPTWallet, EligibleProductIDs: []uint{1}, ConfirmDays: 0}, nil
}

func TestManualPaymentImmediatelyUnlocksGPTRewardAndRefundClawsBack(t *testing.T) {
	for _, split := range []bool{false, true} {
		t.Run(fmt.Sprintf("split=%v", split), func(t *testing.T) {
			svc, db := setupPaymentServiceWalletTest(t)
			if err := db.AutoMigrate(&affiliatedomain.Profile{}, &affiliatedomain.Commission{}); err != nil {
				t.Fatal(err)
			}
			amount := func(n int64) money.Amount { return money.FromDecimal(decimal.NewFromInt(n)) }
			profile := affiliatedomain.Profile{UserID: 100, AffiliateCode: "MANUAL01", Status: constants.AffiliateProfileStatusActive}
			if err := db.Create(&profile).Error; err != nil {
				t.Fatal(err)
			}
			product := productdomain.Product{ID: 1, Slug: "gpt-plus-ios-us", TitleJSON: jsonmap.JSON{"en": "GPT"}}
			if err := db.Create(&product).Error; err != nil {
				t.Fatal(err)
			}
			order := orderdomain.Order{OrderNo: "manual-reward", UserID: 0, AffiliateProfileID: &profile.ID, Status: constants.OrderStatusPendingPayment, Currency: "CNY", OriginalAmount: amount(100), TotalAmount: amount(100), Items: []orderdomain.OrderItem{{ProductID: 1, TitleJSON: jsonmap.JSON{"en": "GPT"}, Quantity: 1, TotalPrice: amount(100)}}}
			if split {
				order.Children = []orderdomain.Order{{OrderNo: "manual-reward-child", Status: constants.OrderStatusPendingPayment, Currency: "CNY", OriginalAmount: amount(100), TotalAmount: amount(100), Items: order.Items}}
				order.Items = nil
			}
			if err := db.Create(&order).Error; err != nil {
				t.Fatal(err)
			}
			payment := paymentdomain.Payment{OrderID: order.ID, ChannelID: 1, ProviderType: manualQRProviderType, ChannelType: constants.PaymentChannelTypeWechat, InteractionMode: constants.PaymentInteractionQR, Amount: amount(100), Currency: "CNY", Status: constants.PaymentStatusPending}
			if err := db.Create(&payment).Error; err != nil {
				t.Fatal(err)
			}
			repo := affiliatestore.New(db)
			rewards := affiliateapp.NewService(repo, nil, ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes"), productgormstore.NewProductStore(db), immediateGPTRewardSettings{})
			svc.affiliateSvc = rewards
			if err := rewards.HandleOrderPaid(order.ID); err != nil {
				t.Fatal(err)
			}
			rows, err := repo.ListCommissionsByOrder(order.ID, nil)
			if err != nil || len(rows) != 0 {
				t.Fatalf("unconfirmed payment earned reward: %v %v", rows, err)
			}
			credit, err := rewards.CreditRewardsToWallet(profile.UserID)
			if err != nil || !credit.Decimal.IsZero() {
				t.Fatalf("unconfirmed reward spendable: %v %v", credit, err)
			}
			confirmed, err := svc.ConfirmManualPayment(payment.ID, receiptEvidence(t, db, payment.ID))
			if err != nil || confirmed.Status != constants.PaymentStatusSuccess {
				t.Fatalf("confirmation failed: %v %v", confirmed, err)
			}
			rows, err = repo.ListCommissionsByOrder(order.ID, nil)
			if err != nil || len(rows) != 1 {
				t.Fatalf("confirmation did not create exactly one reward: %v %v", rows, err)
			}
			reward := rows[0]
			if reward.Status != constants.AffiliateCommissionStatusAvailable || reward.ConfirmAt != nil || reward.AvailableAt == nil {
				t.Fatalf("reward still locked: %+v", reward)
			}
			if reward.CommissionAmount.Decimal.LessThan(decimal.NewFromInt(1)) || reward.CommissionAmount.Decimal.GreaterThan(decimal.NewFromInt(5)) {
				t.Fatalf("reward out of bounds: %s", reward.CommissionAmount)
			}
			for i := 0; i < 2; i++ {
				if _, err := svc.ConfirmManualPayment(payment.ID, receiptEvidence(t, db, payment.ID)); err != nil {
					t.Fatal(err)
				}
				if err := rewards.HandleOrderPaid(order.ID); err != nil {
					t.Fatal(err)
				}
			}
			credit, err = rewards.CreditRewardsToWallet(profile.UserID)
			if err != nil || !credit.Decimal.Equal(reward.CommissionAmount.Decimal) {
				t.Fatalf("immediate wallet credit: %v %v", credit, err)
			}
			credit, err = rewards.CreditRewardsToWallet(profile.UserID)
			if err != nil || !credit.Decimal.IsZero() {
				t.Fatalf("duplicate wallet credit: %v %v", credit, err)
			}
			paidOrder, err := repo.GetRewardOrderForUpdate(order.ID)
			if err != nil {
				t.Fatal(err)
			}
			sourceID := order.ID
			if split {
				sourceID = paidOrder.Children[0].ID
			}
			for i := 0; i < 2; i++ {
				if err := repo.WithinTransaction(func(tx affiliatecontract.Store) error {
					return rewards.HandleOrderRefunded(tx, paidOrder, decimal.NewFromInt(100), decimal.Zero, "manual-reward-refund", sourceID)
				}); err != nil {
					t.Fatal(err)
				}
			}
			var account walletdomain.Account
			if err := db.Where("user_id = ?", profile.UserID).First(&account).Error; err != nil {
				t.Fatal(err)
			}
			if !account.Balance.Decimal.IsZero() {
				t.Fatalf("refund failed to claw back exactly once: %s", account.Balance)
			}
			rows, err = repo.ListCommissionsByOrder(order.ID, nil)
			if err != nil || len(rows) != 1 || !rows[0].CommissionAmount.Decimal.IsZero() {
				t.Fatalf("refund/retry changed reward count or amount: %v %v", rows, err)
			}
		})
	}
}

func TestRetiredGatewayExcludedBeforeAnyPaymentWrites(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	retired := paymentdomain.PaymentChannel{Name: "Legacy", ProviderType: " DuJiaoPay ", ChannelType: "tron-usdt", IsActive: true}
	if !errors.Is(svc.ValidateChannel(&retired), ErrPaymentProviderNotSupported) {
		t.Fatal("allowed new channel")
	}
	if err := db.Create(&retired).Error; err != nil {
		t.Fatal(err)
	}
	if !errors.Is(svc.ValidateChannel(&retired), ErrPaymentProviderNotSupported) {
		t.Fatal("allowed reactivation")
	}
	active := paymentdomain.PaymentChannel{Name: "Supported", ProviderType: constants.PaymentProviderOfficial, ChannelType: constants.PaymentChannelTypeStripe, IsActive: true}
	if err := db.Create(&active).Error; err != nil {
		t.Fatal(err)
	}
	channels, count, err := svc.ListChannels(paymentcontract.ChannelListFilter{ActiveOnly: true, Page: 1, PageSize: 10})
	if err != nil || count != 1 || len(channels) != 1 || channels[0].ID != active.ID {
		t.Fatalf("active channels: count %d, err %v", count, err)
	}
	if ch, err := svc.GetChannel(retired.ID); err != nil || ch.ID != retired.ID {
		t.Fatal("legacy lookup unavailable")
	}
	amount := money.FromDecimal(decimal.NewFromInt(10))
	order := orderdomain.Order{OrderNo: "retired-gateway-example", Status: constants.OrderStatusPendingPayment, Currency: "CNY", TotalAmount: amount, OriginalAmount: amount}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreatePayment(CreatePaymentInput{OrderID: order.ID, ChannelID: retired.ID}); !errors.Is(err, ErrPaymentChannelInactive) {
		t.Fatalf("order: %v", err)
	}
	if _, err := svc.CreateWalletRechargePayment(CreateWalletRechargePaymentInput{UserID: 1, ChannelID: retired.ID, Amount: amount}); !errors.Is(err, ErrPaymentChannelInactive) {
		t.Fatalf("recharge: %v", err)
	}
	for _, model := range []interface{}{&paymentdomain.Payment{}, &walletdomain.RechargeOrder{}} {
		var count int64
		if err := db.Model(model).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("unexpected payment writes for %T", model)
		}
	}
}
