package container

import (
	catalogmappingbootstrap "uuuaigc.com/api/internal/bootstrap/catalogmapping"
	telegrambroadcast "uuuaigc.com/api/internal/bootstrap/telegrambroadcast"
	"uuuaigc.com/api/internal/logger"
	apicredentialapp "uuuaigc.com/api/internal/modules/apicredential/application"
	auditlogapp "uuuaigc.com/api/internal/modules/auditlog/application"
	mappinggormstore "uuuaigc.com/api/internal/modules/catalog/mapping/infrastructure/gormstore"
	channelclientapp "uuuaigc.com/api/internal/modules/channelclient/application"
	contentapp "uuuaigc.com/api/internal/modules/content/application"
	localfilestore "uuuaigc.com/api/internal/modules/content/infrastructure/filestore/local"
	contentgormstore "uuuaigc.com/api/internal/modules/content/infrastructure/gormstore"
	dashboardapp "uuuaigc.com/api/internal/modules/dashboard/application"
	downstreamcallbackapp "uuuaigc.com/api/internal/modules/downstreamcallback/application"
	downstreamcallbackcontract "uuuaigc.com/api/internal/modules/downstreamcallback/contract"
	downstreamcallbackclient "uuuaigc.com/api/internal/modules/downstreamcallback/infrastructure/callbackclient"
	downstreamcallbackcredentialreader "uuuaigc.com/api/internal/modules/downstreamcallback/infrastructure/credentialreader"
	downstreamcallbackorderreader "uuuaigc.com/api/internal/modules/downstreamcallback/infrastructure/orderreader"
	downstreamcallbackqueue "uuuaigc.com/api/internal/modules/downstreamcallback/infrastructure/queueadapter"
	notificationapp "uuuaigc.com/api/internal/modules/notification/application"
	notificationasyncqueue "uuuaigc.com/api/internal/modules/notification/infrastructure/asyncqueue"
	paymentapp "uuuaigc.com/api/internal/modules/payment/application"
	paymentqueue "uuuaigc.com/api/internal/modules/payment/infrastructure/queueadapter"
	procurementapp "uuuaigc.com/api/internal/modules/procurement/application"
	procurementmapping "uuuaigc.com/api/internal/modules/procurement/infrastructure/mappingreader"
	procurementnotification "uuuaigc.com/api/internal/modules/procurement/infrastructure/notificationadapter"
	procurementorder "uuuaigc.com/api/internal/modules/procurement/infrastructure/orderreader"
	procurementqueue "uuuaigc.com/api/internal/modules/procurement/infrastructure/queueadapter"
	procurementupstream "uuuaigc.com/api/internal/modules/procurement/infrastructure/upstreamgateway"
	reconciliationapp "uuuaigc.com/api/internal/modules/reconciliation/application"
	reconciliationnotification "uuuaigc.com/api/internal/modules/reconciliation/infrastructure/notificationadapter"
	reconciliationprocurement "uuuaigc.com/api/internal/modules/reconciliation/infrastructure/procurementreader"
	reconciliationqueue "uuuaigc.com/api/internal/modules/reconciliation/infrastructure/queueadapter"
	reconciliationupstream "uuuaigc.com/api/internal/modules/reconciliation/infrastructure/upstreamreader"
	siteconnectionapp "uuuaigc.com/api/internal/modules/siteconnection/application"
	broadcastapp "uuuaigc.com/api/internal/modules/telegram/broadcast/application"
	notifyapp "uuuaigc.com/api/internal/modules/telegram/notify/application"
	notifybotapi "uuuaigc.com/api/internal/modules/telegram/notify/infrastructure/botapi"
	"uuuaigc.com/api/internal/platform/database/gormdb"
)

// initIntegrationServices 装配通知、站点对接、支付、采购、渠道与 Telegram 集成。
func (c *Container) initIntegrationServices() {
	c.UserLoginLogService = auditlogapp.NewUserLoginService(c.UserLoginLogRepo)
	c.AuthzAuditService = auditlogapp.NewAuthzService(c.AuthzAuditLogRepo)
	c.AdminLoginLogService = auditlogapp.NewAdminLoginService(c.AdminLoginLogRepo)
	c.NotificationLogService = notificationapp.NewLogService(c.NotificationLogRepo)
	c.DashboardService = dashboardapp.NewService(c.DashboardRepo, c.SettingService)
	telegramNotifyService := notifyapp.NewService(c.SettingService, c.Config.TelegramAuth, notifybotapi.New())
	c.NotificationService = notificationapp.NewService(
		c.SettingService,
		c.EmailSender,
		notificationasyncqueue.New(c.QueueClient),
		c.DashboardService,
		c.NotificationLogService,
		telegramNotifyService,
	)
	c.ApiCredentialService = apicredentialapp.NewService(c.ApiCredentialRepo)
	c.SiteConnectionService = siteconnectionapp.NewService(c.SiteConnectionRepo, c.Config.App.SecretKey, "uploads")
	mediaCore := contentapp.NewMediaService(
		contentgormstore.NewMediaStore(gormdb.DB),
		localfilestore.New(),
		contentapp.WarningLoggerFunc(logger.Warnw),
	)
	c.ContentMediaService = mediaCore
	productMappingService, err := catalogmappingbootstrap.New(catalogmappingbootstrap.Dependencies{
		Mappings:         c.ProductMappingRepo,
		ReadOnlyBindings: mappinggormstore.NewReadOnlyBindingStore(gormdb.DB),
		SKUMappings:      c.SKUMappingRepo,
		Products:         c.ProductRepo,
		SKUs:             c.ProductSKURepo,
		Categories:       c.CategoryRepo,
		Connections:      c.SiteConnectionService,
		Media:            mediaCore,
	})
	if err != nil {
		logger.Errorw("provider_init_product_mapping_failed", "error", err)
		panic(err)
	}
	c.ProductMappingService = productMappingService
	c.ProductMappingService.SetCategoryCreator(c.CategoryService)
	c.ProductMappingService.SetSettings(c.SettingService)
	c.SiteConnectionService.SetMarkupReapplier(c.ProductMappingService)
	c.OrderService.SetProductMappingService(c.ProductMappingService)
	var downstreamQueue downstreamcallbackcontract.CallbackQueue
	if c.QueueClient != nil {
		downstreamQueue = downstreamcallbackqueue.New(c.QueueClient)
	}
	c.DownstreamCallbackService = downstreamcallbackapp.NewService(downstreamcallbackapp.Options{
		References:  c.DownstreamOrderRefRepo,
		Orders:      downstreamcallbackorderreader.New(c.OrderStore),
		Credentials: downstreamcallbackcredentialreader.New(c.ApiCredentialRepo),
		Queue:       downstreamQueue,
		Deliverer:   downstreamcallbackclient.New(),
	})
	c.PaymentService = paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		OrderStore:              c.OrderStore,
		ProductRepo:             c.ProductRepo,
		ProductSKURepo:          c.ProductSKURepo,
		PaymentStore:            c.PaymentStore,
		ChannelStore:            c.PaymentChannelStore,
		WalletRepo:              c.WalletRepo,
		UserStore:               c.UserStore,
		ExternalIdentityStore:   c.ExternalIdentityStore,
		Queue:                   paymentqueue.New(c.QueueClient),
		WalletService:           c.WalletService,
		SettingService:          c.SettingService,
		DefaultEmailConfig:      c.Config.Email,
		ExpireMinutes:           c.Config.Order.PaymentExpireMinutes,
		AffiliateService:        c.AffiliateService,
		NotificationService:     c.NotificationService,
		PaymentProviderRegistry: c.PaymentProviderRegistry,
		ResellerAccounting:      c.ResellerAccountingLedger,
	})
	c.ProcurementOrderService = procurementapp.NewService(procurementapp.Options{
		Repository:         c.ProcurementOrderRepo,
		Orders:             procurementorder.New(c.OrderStore),
		ProductMappings:    procurementmapping.NewProducts(c.ProductMappingRepo),
		SKUMappings:        procurementmapping.NewSKUs(c.SKUMappingRepo),
		Connections:        procurementupstream.New(c.SiteConnectionService),
		Queue:              procurementqueue.New(c.QueueClient),
		OrderLifecycle:     c.ProcurementOrderRepo.NewLifecycle(c.QueueClient, c.SettingService, c.Config.Email),
		DownstreamCallback: c.DownstreamCallbackService,
		BotNotifier:        c.FulfillmentService,
		Notifications:      procurementnotification.New(c.NotificationService),
	})
	c.ReconciliationService = reconciliationapp.NewService(reconciliationapp.Options{
		Jobs: c.ReconciliationJobRepo, Items: c.ReconciliationItemRepo,
		Procurements:  reconciliationprocurement.New(c.ProcurementOrderRepo),
		Upstream:      reconciliationupstream.New(c.SiteConnectionService),
		Queue:         reconciliationqueue.New(c.QueueClient),
		Notifications: reconciliationnotification.New(c.NotificationService),
	})
	c.ChannelClientService = channelclientapp.NewService(c.ChannelClientStore, c.Config.App.SecretKey)
	c.TelegramBroadcastService = broadcastapp.NewService(
		c.TelegramBroadcastRepo,
		telegrambroadcast.NewUserDirectory(c.ExternalIdentityStore),
		telegrambroadcast.NewBotTokenResolver(c.ChannelClientService),
		telegrambroadcast.NewDispatcher(c.QueueClient),
		telegramNotifyService,
	)
}
