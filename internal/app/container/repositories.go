package container

import (
	"fmt"

	affiliategormstore "uuuaigc.com/api/internal/modules/affiliate/infrastructure/gormstore"
	apicredentialgormstore "uuuaigc.com/api/internal/modules/apicredential/infrastructure/gormstore"
	auditloggormstore "uuuaigc.com/api/internal/modules/auditlog/infrastructure/gormstore"
	cardsecretgormstore "uuuaigc.com/api/internal/modules/cardsecret/infrastructure/gormstore"
	cartgormstore "uuuaigc.com/api/internal/modules/cart/infrastructure/gormstore"
	categorygormstore "uuuaigc.com/api/internal/modules/catalog/category/infrastructure/gormstore"
	mappinggormstore "uuuaigc.com/api/internal/modules/catalog/mapping/infrastructure/gormstore"
	productgormstore "uuuaigc.com/api/internal/modules/catalog/product/store/gormstore"
	channelclientstore "uuuaigc.com/api/internal/modules/channelclient/infrastructure/gormstore"
	coupongormstore "uuuaigc.com/api/internal/modules/coupon/infrastructure/gormstore"
	dashboardgormstore "uuuaigc.com/api/internal/modules/dashboard/infrastructure/gormstore"
	downstreamcallbackgormstore "uuuaigc.com/api/internal/modules/downstreamcallback/infrastructure/gormstore"
	fulfillmentgormstore "uuuaigc.com/api/internal/modules/fulfillment/infrastructure/gormstore"
	giftcardgormstore "uuuaigc.com/api/internal/modules/giftcard/infrastructure/gormstore"
	adminstore "uuuaigc.com/api/internal/modules/identity/admin/infrastructure/gormstore"
	emailverificationstore "uuuaigc.com/api/internal/modules/identity/emailverification/infrastructure/gormstore"
	externalidentitystore "uuuaigc.com/api/internal/modules/identity/externalidentity/infrastructure/gormstore"
	userstore "uuuaigc.com/api/internal/modules/identity/user/infrastructure/gormstore"
	memberlevelgormstore "uuuaigc.com/api/internal/modules/memberlevel/infrastructure/gormstore"
	notificationgormstore "uuuaigc.com/api/internal/modules/notification/infrastructure/gormstore"
	ordergormstore "uuuaigc.com/api/internal/modules/order/infrastructure/gormstore"
	paymentgormstore "uuuaigc.com/api/internal/modules/payment/infrastructure/gormstore"
	procurementgormstore "uuuaigc.com/api/internal/modules/procurement/infrastructure/gormstore"
	promotiongormstore "uuuaigc.com/api/internal/modules/promotion/infrastructure/gormstore"
	reconciliationgormstore "uuuaigc.com/api/internal/modules/reconciliation/infrastructure/gormstore"
	resellergormstore "uuuaigc.com/api/internal/modules/reseller/infrastructure/gormstore"
	settingsstore "uuuaigc.com/api/internal/modules/settings/infrastructure/gormstore"
	siteconnectiongormstore "uuuaigc.com/api/internal/modules/siteconnection/infrastructure/gormstore"
	broadcaststore "uuuaigc.com/api/internal/modules/telegram/broadcast/infrastructure/gormstore"
	walletgormstore "uuuaigc.com/api/internal/modules/wallet/infrastructure/gormstore"
	"uuuaigc.com/api/internal/platform/database/gormdb"
)

func (c *Container) initRepositories() error {
	db := gormdb.DB
	c.AdminStore = adminstore.New(db)
	c.UserStore = userstore.New(db)
	c.ExternalIdentityStore = externalidentitystore.New(db)
	c.EmailVerificationStore = emailverificationstore.New(db)
	orderStore := ordergormstore.New(db, c.Config.App.SecretKey)
	if _, err := orderStore.BackfillGuestCredentialHashes(); err != nil {
		return fmt.Errorf("backfill guest order credentials: %w", err)
	}
	c.OrderStore = orderStore
	c.PaymentStore = paymentgormstore.New(db, c.Config.App.SecretKey)
	c.PaymentChannelStore = paymentgormstore.NewChannelStore(db)
	c.CardSecretRepo = cardsecretgormstore.New(db)
	c.CardSecretBatchRepo = cardsecretgormstore.NewBatch(db)
	c.GiftCardRepo = giftcardgormstore.New(db)
	c.FulfillmentStore = fulfillmentgormstore.New(db)
	c.ProductRepo = productgormstore.NewProductStore(db)
	c.ProductSKURepo = productgormstore.NewSKUStore(db)
	c.CartRepo = cartgormstore.New(db)
	c.CouponRepo = coupongormstore.New(db)
	c.CouponUsageRepo = coupongormstore.NewUsageStore(db)
	c.PromotionRepo = promotiongormstore.New(db)
	c.WalletRepo = walletgormstore.New(db)
	c.CategoryRepo = categorygormstore.NewCategoryStore(db)
	c.SettingRepo = settingsstore.New(db)
	c.UserLoginLogRepo = auditloggormstore.NewUserLoginStore(db)
	c.OperationAuditStore = auditloggormstore.NewOperationStore(db)
	c.AuthzAuditLogRepo = auditloggormstore.NewAuthzStore(db)
	c.NotificationLogRepo = notificationgormstore.NewLogStore(db)
	c.AdminLoginLogRepo = auditloggormstore.NewAdminLoginStore(db)
	c.DashboardRepo = dashboardgormstore.New(db)
	c.AffiliateRepo = affiliategormstore.New(db)
	c.ResellerStore = resellergormstore.New(db)
	c.ApiCredentialRepo = apicredentialgormstore.New(db)
	c.SiteConnectionRepo = siteconnectiongormstore.New(db)
	c.ProductMappingRepo = mappinggormstore.NewMappingStore(db)
	c.SKUMappingRepo = mappinggormstore.NewSKUMappingStore(db)
	c.ProcurementOrderRepo = procurementgormstore.New(db)
	c.DownstreamOrderRefRepo = downstreamcallbackgormstore.New(db)
	c.ReconciliationJobRepo = reconciliationgormstore.NewJobStore(db)
	c.ReconciliationItemRepo = reconciliationgormstore.NewItemStore(db)
	c.ChannelClientStore = channelclientstore.New(db)
	c.TelegramBroadcastRepo = broadcaststore.New(db)
	c.MemberLevelRepo = memberlevelgormstore.NewLevelStore(db)
	c.MemberLevelPriceRepo = memberlevelgormstore.NewPriceStore(db)
	c.MemberLevelUserRepo = memberlevelgormstore.NewUserStore(db)
	return nil
}
