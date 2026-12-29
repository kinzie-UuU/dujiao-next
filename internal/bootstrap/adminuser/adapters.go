package adminuserwiring

import (
	"context"
	"errors"
	"fmt"

	coupondomain "uuuaigc.com/api/internal/modules/coupon/domain"

	productcontract "uuuaigc.com/api/internal/modules/catalog/product/contract"
	productdomain "uuuaigc.com/api/internal/modules/catalog/product/domain"

	usercontract "uuuaigc.com/api/internal/modules/identity/user/contract"

	userdomain "uuuaigc.com/api/internal/modules/identity/user/domain"

	"uuuaigc.com/api/internal/cache"
	couponcontract "uuuaigc.com/api/internal/modules/coupon/contract"
	externalidentitycontract "uuuaigc.com/api/internal/modules/identity/externalidentity/contract"
	externalidentitydomain "uuuaigc.com/api/internal/modules/identity/externalidentity/domain"
	adminusertransport "uuuaigc.com/api/internal/modules/identity/user/transport/http/admin"
	userauthapp "uuuaigc.com/api/internal/modules/identity/userauth/application"
	walletapp "uuuaigc.com/api/internal/modules/wallet/application"
	walletdomain "uuuaigc.com/api/internal/modules/wallet/domain"
	"uuuaigc.com/api/internal/shared/money"
)

type adminUserDirectoryAdapter struct {
	users usercontract.Store
}

func (a adminUserDirectoryAdapter) List(filter adminusertransport.UserListFilter) ([]userdomain.User, int64, error) {
	return a.users.List(usercontract.ListFilter{
		Page:          filter.Page,
		PageSize:      filter.PageSize,
		UserID:        filter.UserID,
		Keyword:       filter.Keyword,
		Status:        filter.Status,
		CreatedFrom:   filter.CreatedFrom,
		CreatedTo:     filter.CreatedTo,
		LastLoginFrom: filter.LastLoginFrom,
		LastLoginTo:   filter.LastLoginTo,
		SortBy:        filter.SortBy,
		SortOrder:     filter.SortOrder,
	})
}

func (a adminUserDirectoryAdapter) GetByID(id uint) (*userdomain.User, error) {
	return a.users.GetByID(id)
}

func (a adminUserDirectoryAdapter) GetByEmail(email string) (*userdomain.User, error) {
	return a.users.GetByEmail(email)
}

func (a adminUserDirectoryAdapter) Update(user *userdomain.User, expectedVersion ...uint64) error {
	return a.users.Update(user, expectedVersion...)
}

func (a adminUserDirectoryAdapter) BatchUpdateStatus(ids []uint, status string) error {
	return a.users.BatchUpdateStatus(ids, status)
}

type adminUserEmailAdapter struct{}

func (adminUserEmailAdapter) NormalizeEmail(email string) (string, error) {
	normalized, err := userauthapp.NormalizeEmail(email)
	if err != nil {
		return "", mapAdminUserTransportError(err)
	}
	return normalized, nil
}

type adminUserWalletAdapter struct {
	wallets *walletapp.Service
}

func (a adminUserWalletAdapter) GetBalancesByUserIDs(userIDs []uint) (map[uint]money.Amount, error) {
	return a.wallets.GetBalancesByUserIDs(userIDs)
}

func (a adminUserWalletAdapter) GetAccount(userID uint) (*walletdomain.Account, error) {
	return a.wallets.GetAccount(userID)
}

type adminUserOAuthAdapter struct {
	identities externalidentitycontract.Store
}

func (a adminUserOAuthAdapter) ListByUserID(userID uint) ([]externalidentitydomain.Identity, error) {
	return a.identities.ListByUserID(userID)
}

type adminUserOAuthUnbindAdapter struct {
	auth *userauthapp.Service
}

func (a adminUserOAuthUnbindAdapter) UnbindTelegram(userID uint) error {
	return mapAdminUserTransportError(a.auth.UnbindTelegram(userID))
}

func (a adminUserOAuthUnbindAdapter) UnbindGoogle(userID uint) error {
	return mapAdminUserTransportError(a.auth.UnbindGoogle(userID))
}

type adminUserCouponUsageAdapter struct {
	usages couponcontract.UsageRepository
}

func (a adminUserCouponUsageAdapter) ListByUser(filter couponcontract.UsageListFilter) ([]coupondomain.CouponUsage, int64, error) {
	return a.usages.ListByUser(filter)
}

type adminUserCouponAdapter struct {
	coupons couponcontract.Repository
}

func (a adminUserCouponAdapter) ListByIDs(ids []uint) ([]coupondomain.Coupon, error) {
	return a.coupons.ListByIDs(ids)
}

type adminUserProductAdapter struct {
	products productcontract.Repository
}

func (a adminUserProductAdapter) ListByIDs(ids []uint) ([]productdomain.Product, error) {
	return a.products.ListByIDs(ids)
}

type adminUserAuthStateAdapter struct{}

func (adminUserAuthStateAdapter) SetUserAuthState(ctx context.Context, user *userdomain.User) error {
	return cache.SetUserAuthState(ctx, cache.BuildUserAuthState(user))
}

func (adminUserAuthStateAdapter) DelUserAuthState(ctx context.Context, userID uint) error {
	return cache.DelUserAuthState(ctx, userID)
}

func mapAdminUserTransportError(err error) error {
	if err == nil {
		return nil
	}
	for _, mapping := range []struct {
		source error
		target error
	}{
		{userauthapp.ErrNotFound, adminusertransport.ErrNotFound},
		{userauthapp.ErrUserDisabled, adminusertransport.ErrUserDisabled},
		{userauthapp.ErrUserOAuthNotBound, adminusertransport.ErrUserOAuthNotBound},
		{userauthapp.ErrTelegramUnbindRequiresEmail, adminusertransport.ErrTelegramUnbindRequiresEmail},
		{userauthapp.ErrGoogleUnbindLocked, adminusertransport.ErrGoogleUnbindLocked},
		{userauthapp.ErrInvalidEmail, adminusertransport.ErrInvalidEmail},
	} {
		if errors.Is(err, mapping.source) {
			return fmt.Errorf("%w: %v", mapping.target, err)
		}
	}
	return err
}
