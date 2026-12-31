package migrations

import (
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	affiliatedomain "uuuaigc.com/api/internal/modules/affiliate/domain"
	apicredentialdomain "uuuaigc.com/api/internal/modules/apicredential/domain"
	auditlogdomain "uuuaigc.com/api/internal/modules/auditlog/domain"
	cardsecretdomain "uuuaigc.com/api/internal/modules/cardsecret/domain"
	cartdomain "uuuaigc.com/api/internal/modules/cart/domain"
	categorydomain "uuuaigc.com/api/internal/modules/catalog/category/domain"
	mappingdomain "uuuaigc.com/api/internal/modules/catalog/mapping/domain"
	productdomain "uuuaigc.com/api/internal/modules/catalog/product/domain"
	channelclientdomain "uuuaigc.com/api/internal/modules/channelclient/domain"
	contentdomain "uuuaigc.com/api/internal/modules/content/domain"
	coupondomain "uuuaigc.com/api/internal/modules/coupon/domain"
	downstreamcallbackdomain "uuuaigc.com/api/internal/modules/downstreamcallback/domain"
	fulfillmentdomain "uuuaigc.com/api/internal/modules/fulfillment/domain"
	giftcarddomain "uuuaigc.com/api/internal/modules/giftcard/domain"
	admindomain "uuuaigc.com/api/internal/modules/identity/admin/domain"
	adminchallengestore "uuuaigc.com/api/internal/modules/identity/adminauth/infrastructure/gormstore"
	emailverificationdomain "uuuaigc.com/api/internal/modules/identity/emailverification/domain"
	externalidentitydomain "uuuaigc.com/api/internal/modules/identity/externalidentity/domain"
	userdomain "uuuaigc.com/api/internal/modules/identity/user/domain"
	userchallengestore "uuuaigc.com/api/internal/modules/identity/userauth/infrastructure/gormstore"
	memberleveldomain "uuuaigc.com/api/internal/modules/memberlevel/domain"
	notificationdomain "uuuaigc.com/api/internal/modules/notification/domain"
	orderdomain "uuuaigc.com/api/internal/modules/order/domain"
	paymentdomain "uuuaigc.com/api/internal/modules/payment/domain"
	backupstate "uuuaigc.com/api/internal/modules/procurement/backupstate"
	procurementdomain "uuuaigc.com/api/internal/modules/procurement/domain"
	procurementreceipt "uuuaigc.com/api/internal/modules/procurement/receipts/infrastructure/gormstore"
	promotiondomain "uuuaigc.com/api/internal/modules/promotion/domain"
	reconciliationdomain "uuuaigc.com/api/internal/modules/reconciliation/domain"
	resellerstore "uuuaigc.com/api/internal/modules/reseller/infrastructure/gormstore"
	settingsstore "uuuaigc.com/api/internal/modules/settings/infrastructure/gormstore"
	siteconnectiondomain "uuuaigc.com/api/internal/modules/siteconnection/domain"
	broadcastdomain "uuuaigc.com/api/internal/modules/telegram/broadcast/domain"
	walletdomain "uuuaigc.com/api/internal/modules/wallet/domain"
	"uuuaigc.com/api/internal/platform/database/gormdb"
)

// Changing an existing SQLite default would make GORM rebuild the table,
// losing custom indexes, triggers and the sequence high-water mark. Only the
// migration view skips an existing protocol column. Inserts use Connection.
type existingSiteConnection struct {
	siteconnectiondomain.Connection
	Protocol string `gorm:"-:migration"`
}

func siteConnectionSchema(db *gorm.DB) (any, error) {
	model := &siteconnectiondomain.Connection{}
	m := db.Migrator()
	tables, err := m.GetTables()
	if err != nil {
		return nil, err
	}
	if slices.Contains(tables, model.TableName()) {
		columns, err := m.ColumnTypes(model)
		if err != nil {
			return nil, err
		}
		for _, column := range columns {
			if column.Name() == "protocol" {
				return &existingSiteConnection{}, nil
			}
		}
	}
	return model, nil
}

// AutoMigrate owns the application-wide schema registry and ordered data migrations.
func AutoMigrate() error {
	db := gormdb.DB
	if err := validateProcurementLocalOrderUniqueness(); err != nil {
		return err
	}
	connection, err := siteConnectionSchema(db)
	if err != nil {
		return err
	}
	if err := db.AutoMigrate(
		&admindomain.Admin{},
		&adminchallengestore.ChallengeRecord{},
		&userdomain.User{},
		&userchallengestore.ChallengeRecord{},
		&externalidentitydomain.Identity{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Click{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
		&walletdomain.Account{},
		&walletdomain.Transaction{},
		&walletdomain.RechargeOrder{},
		&auditlogdomain.UserLoginLog{},
		&auditlogdomain.AuthzAuditLog{},
		&auditlogdomain.AdminOperationLog{},
		&notificationdomain.NotificationLog{},
		&auditlogdomain.AdminLoginLog{},
		&emailverificationdomain.Code{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&orderdomain.OrderRefundRecord{},
		&cartdomain.Item{},
		&paymentdomain.PaymentChannel{},
		&paymentdomain.Payment{},
		&cardsecretdomain.Secret{},
		&cardsecretdomain.Batch{},
		&giftcarddomain.GiftCard{},
		&giftcarddomain.GiftCardBatch{},
		&fulfillmentdomain.Fulfillment{},
		&coupondomain.Coupon{},
		&coupondomain.CouponUsage{},
		&promotiondomain.Promotion{},
		&categorydomain.Category{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&contentdomain.Post{},
		&contentdomain.PostProduct{},
		&contentdomain.PostCategory{},
		&contentdomain.Banner{},
		&settingsstore.SettingRecord{},
		&apicredentialdomain.ApiCredential{},
		connection,
		&mappingdomain.Mapping{},
		&mappingdomain.SKUMapping{},
		&mappingdomain.ReadOnlyBinding{},
		&procurementdomain.Order{},
		&backupstate.Claim{},
		&backupstate.Gate{},
		&backupstate.GateAudit{},
		&procurementreceipt.PurchaseReceipt{},
		&downstreamcallbackdomain.OrderRef{},
		&reconciliationdomain.Job{},
		&reconciliationdomain.Item{},
		&channelclientdomain.Client{},
		&broadcastdomain.Broadcast{},
		&memberleveldomain.MemberLevel{},
		&memberleveldomain.MemberLevelPrice{},
		&contentdomain.Media{},
	); err != nil {
		return err
	}
	// Never overwrite a pre-existing gate. New installations start closed.
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&backupstate.Gate{ID: 1, Enabled: false}).Error; err != nil {
		return err
	}

	if err := ensureUserOAuthIdentityUserProviderUniqueIndex(); err != nil {
		return err
	}
	if err := resellerstore.Migrate(db); err != nil {
		return err
	}
	if err := migrateCartSKUUniqueIndex(); err != nil {
		return err
	}
	if err := ensureProductSKUMigration(); err != nil {
		return err
	}
	if err := ensureManualStockRemainingMigration(); err != nil {
		return err
	}
	if err := ensureCategoryParentMigration(); err != nil {
		return err
	}
	if err := ensurePaymentProviderBepusdtRenameMigration(); err != nil {
		return err
	}
	if err := ensurePaymentChannelBepusdtConfigMigration(); err != nil {
		return err
	}
	if err := ensureOrderItemOriginalPriceMigration(); err != nil {
		return err
	}
	if err := ensureCartForeignKeyConstraints(); err != nil {
		return err
	}
	if err := ensureProcurementOrderForeignKeyConstraint(); err != nil {
		return err
	}
	if db.Migrator().HasColumn(&productdomain.Product{}, "price_currency") {
		if err := db.Migrator().DropColumn(&productdomain.Product{}, "price_currency"); err != nil {
			return err
		}
	}
	return nil
}
