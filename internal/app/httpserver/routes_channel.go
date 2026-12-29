package httpserver

import (
	"uuuaigc.com/api/internal/app/container"
	"uuuaigc.com/api/internal/app/httpserver/middleware"
	affiliatetransport "uuuaigc.com/api/internal/modules/affiliate/transport/http"
	channeltransport "uuuaigc.com/api/internal/modules/channelapi/transport/http"
	giftcardtransport "uuuaigc.com/api/internal/modules/giftcard/transport/http"
	memberleveltransport "uuuaigc.com/api/internal/modules/memberlevel/transport/http"
	telegramtransport "uuuaigc.com/api/internal/modules/telegram/channelbot/transport/http"
	wallettransport "uuuaigc.com/api/internal/modules/wallet/transport/http"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func registerChannelRoutes(
	apiV1 *gin.RouterGroup,
	c *container.Container,
	channelHandler *channeltransport.Handler,
	channelMemberLevelHandler *memberleveltransport.ChannelHandler,
	channelGiftCardHandler *giftcardtransport.ChannelHandler,
	channelAffiliateHandler *affiliatetransport.ChannelHandler,
	channelTelegramBotHandler *telegramtransport.ChannelBotHandler,
	channelWalletHandler *wallettransport.ChannelHandler,
	redisClient *redis.Client,
	channelAPIRule middleware.RateLimitRule,
) {
	// 渠道 API（Telegram Bot 等外部服务调用）
	channelAPI := apiV1.Group("/channel")
	channelAPI.Use(middleware.RateLimitMiddleware(redisClient, channelAPIRule.SourceIPCeiling(), middleware.KeyByIP))
	channelAPI.Use(middleware.ChannelAPIAuthMiddleware(c))
	channelAPI.Use(middleware.RateLimitMiddleware(redisClient, channelAPIRule, middleware.KeyByChannelClientAndIP))
	{
		telegramtransport.RegisterChannelBotRoutes(channelAPI, channelTelegramBotHandler)
		channeltransport.RegisterRoutes(channelAPI, channelHandler)
		affiliatetransport.RegisterChannelRoutes(channelAPI, channelAffiliateHandler)

		// Catalog 端点（商品浏览）
		memberleveltransport.RegisterChannelRoutes(channelAPI, channelMemberLevelHandler)

		// Order / Payment 端点（购买流程）

		// Wallet 端点（钱包）
		wallettransport.RegisterChannelRoutes(channelAPI, channelWalletHandler)
		giftcardtransport.RegisterChannelRoutes(channelAPI, channelGiftCardHandler)
	}
}
