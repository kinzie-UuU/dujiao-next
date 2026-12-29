package container

import (
	"context"

	categoryapp "uuuaigc.com/api/internal/modules/catalog/category/application"

	"uuuaigc.com/api/internal/logger"
	cardsecretapp "uuuaigc.com/api/internal/modules/cardsecret/application"
	cartapp "uuuaigc.com/api/internal/modules/cart/application"
	contentapp "uuuaigc.com/api/internal/modules/content/application"
	"uuuaigc.com/api/internal/modules/content/infrastructure/gormstore"
	couponapp "uuuaigc.com/api/internal/modules/coupon/application"
	fulfillmentapp "uuuaigc.com/api/internal/modules/fulfillment/application"
	fulfillmentqueue "uuuaigc.com/api/internal/modules/fulfillment/infrastructure/queueadapter"
	giftcardapp "uuuaigc.com/api/internal/modules/giftcard/application"
	giftcardsettingscurrency "uuuaigc.com/api/internal/modules/giftcard/infrastructure/settingscurrency"
	memberlevelapp "uuuaigc.com/api/internal/modules/memberlevel/application"
	orderapp "uuuaigc.com/api/internal/modules/order/application"
	orderrefund "uuuaigc.com/api/internal/modules/order/application/refund"
	orderqueue "uuuaigc.com/api/internal/modules/order/infrastructure/queueadapter"
	orderriskapp "uuuaigc.com/api/internal/modules/orderrisk/application"
	orderrisklimiter "uuuaigc.com/api/internal/modules/orderrisk/infrastructure/redislimiter"
	promotionapp "uuuaigc.com/api/internal/modules/promotion/application"
	sitemapapp "uuuaigc.com/api/internal/modules/sitemap/application"
	sitemapcontract "uuuaigc.com/api/internal/modules/sitemap/contract"
	sitemapcache "uuuaigc.com/api/internal/modules/sitemap/infrastructure/cacheadapter"
	sitemapcatalog "uuuaigc.com/api/internal/modules/sitemap/infrastructure/catalogreader"
	walletapp "uuuaigc.com/api/internal/modules/wallet/application"
	"uuuaigc.com/api/internal/platform/database/gormdb"
	giftcardredeemgormuow "uuuaigc.com/api/internal/workflows/giftcardredeem/infrastructure/gormuow"
)

// initApplicationServices 装配内容、购物车、订单、履约和营销用例。
func (c *Container) initApplicationServices() {
	postStore := gormstore.NewPostStore(gormdb.DB)
	postCategoryStore := gormstore.NewPostCategoryStore(gormdb.DB)
	c.ContentPostService = contentapp.NewPostService(
		postStore,
		postStore,
		postCategoryStore,
		contentapp.SystemClock{},
	)
	c.ContentPostCategoryService = contentapp.NewPostCategoryService(postCategoryStore)
	c.CategoryService = categoryapp.NewService(c.CategoryRepo)
	sitemapService, err := sitemapapp.NewService(
		sitemapcatalog.New(c.ProductRepo, c.CategoryRepo),
		sitemapcontract.PublishedPostReaderFunc(func(ctx context.Context, limit int) ([]sitemapcontract.PublishedPost, error) {
			posts, _, listErr := c.ContentPostService.ListPublic(ctx, contentapp.PublicPostQuery{
				Page:     1,
				PageSize: limit,
			})
			if listErr != nil {
				return nil, listErr
			}
			result := make([]sitemapcontract.PublishedPost, 0, len(posts))
			for _, post := range posts {
				result = append(result, sitemapcontract.PublishedPost{
					Slug:        post.Slug,
					CreatedAt:   post.CreatedAt,
					PublishedAt: post.PublishedAt,
				})
			}
			return result, nil
		}),
		sitemapcache.New(),
	)
	if err != nil {
		logger.Errorw("provider_init_sitemap_failed", "error", err)
		panic(err)
	}
	c.SitemapService = sitemapService
	c.CartService = cartapp.NewService(c.CartRepo, c.ProductRepo, c.ProductSKURepo, c.PromotionRepo, c.SettingService)
	c.WalletService = walletapp.NewService(walletapp.Options{
		Repository: c.WalletRepo, Transactions: c.WalletRepo,
	})
	c.OrderRefundService = orderrefund.New(
		c.OrderStore,
		c.UserStore,
		c.AffiliateService,
		c.SettingService,
		c.WalletService,
	)
	c.MemberLevelService = memberlevelapp.NewService(c.MemberLevelRepo, c.MemberLevelPriceRepo, c.MemberLevelUserRepo)
	c.OrderRiskControlService = orderriskapp.NewService(orderriskapp.Options{
		Settings:    c.SettingService,
		Orders:      c.OrderStore,
		RateLimiter: orderrisklimiter.New(),
	})
	orderQueue := orderqueue.New(c.QueueClient)
	c.OrderService = orderapp.NewOrderService(orderapp.OrderServiceOptions{
		OrderStore:              c.OrderStore,
		UserStore:               c.UserStore,
		ProductStore:            c.ProductRepo,
		ProductSKUStore:         c.ProductSKURepo,
		CouponStore:             c.CouponRepo,
		CouponUsageStore:        c.CouponUsageRepo,
		PromotionRepo:           c.PromotionRepo,
		Queue:                   orderQueue,
		SettingService:          c.SettingService,
		DefaultEmailConfig:      c.Config.Email,
		WalletService:           c.WalletService,
		AffiliateService:        c.AffiliateService,
		MemberLevelService:      c.MemberLevelService,
		ResellerPricingResolver: c.ResellerPricingResolver,
		ResellerAccounting:      c.ResellerAccountingLedger,
		RiskControlService:      c.OrderRiskControlService,
		ExpireMinutes:           c.Config.Order.PaymentExpireMinutes,
	})
	c.FulfillmentService = fulfillmentapp.New(fulfillmentapp.Options{
		OrderStore:            c.OrderStore,
		FulfillmentStore:      c.FulfillmentStore,
		OrderQueue:            orderQueue,
		BotNotifier:           fulfillmentqueue.NewBotNotifier(c.QueueClient),
		SettingService:        c.SettingService,
		DefaultEmailConfig:    c.Config.Email,
		ExternalIdentityStore: c.ExternalIdentityStore,
	})
	c.CardSecretService = cardsecretapp.NewService(cardsecretapp.ServiceOptions{
		Secrets:      c.CardSecretRepo,
		Batches:      c.CardSecretBatchRepo,
		Transactions: c.CardSecretRepo,
		Products:     c.ProductRepo,
		ProductSKUs:  c.ProductSKURepo,
	})
	c.GiftCardService = giftcardapp.NewService(giftcardapp.Options{
		Repo:     c.GiftCardRepo,
		Users:    c.UserStore,
		Currency: giftcardsettingscurrency.New(c.SettingService),
		Redeemer: giftcardredeemgormuow.New(c.GiftCardRepo, c.WalletService),
	})
	c.CouponAdminService = couponapp.NewAdminService(c.CouponRepo)
	c.PromotionAdminService = promotionapp.NewAdminService(c.PromotionRepo)
	c.ContentBannerService = contentapp.NewBannerService(
		gormstore.NewBannerStore(gormdb.DB),
		contentapp.SystemClock{},
	)
}
