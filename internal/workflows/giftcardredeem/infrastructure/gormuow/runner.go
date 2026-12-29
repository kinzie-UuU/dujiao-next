package gormuow

import (
	giftcardcontract "uuuaigc.com/api/internal/modules/giftcard/contract"
	giftcarddomain "uuuaigc.com/api/internal/modules/giftcard/domain"
	"uuuaigc.com/api/internal/modules/giftcard/infrastructure/gormstore"
	walletapp "uuuaigc.com/api/internal/modules/wallet/application"
	walletcontract "uuuaigc.com/api/internal/modules/wallet/contract"
	walletdomain "uuuaigc.com/api/internal/modules/wallet/domain"
	walletgormstore "uuuaigc.com/api/internal/modules/wallet/infrastructure/gormstore"

	"gorm.io/gorm"
)

// Runner 将礼品卡仓储锁与钱包入账绑定到同一个 GORM 事务。
type Runner struct {
	cards  *gormstore.Store
	wallet *walletapp.Service
}

func New(cards *gormstore.Store, wallet *walletapp.Service) *Runner {
	return &Runner{cards: cards, wallet: wallet}
}

func (r *Runner) WithinRedeemTransaction(fn func(tx giftcardcontract.RedeemTransaction) error) error {
	if r == nil || r.cards == nil || r.wallet == nil {
		return giftcardcontract.ErrFetchFailed
	}
	return r.cards.Transaction(func(tx *gorm.DB) error {
		return fn(&transaction{
			db:     tx,
			cards:  r.cards.WithTx(tx),
			wallet: r.wallet,
		})
	})
}

type transaction struct {
	db     *gorm.DB
	cards  *gormstore.Store
	wallet *walletapp.Service
}

func (tx *transaction) GetByCodeForUpdate(code string) (*giftcarddomain.GiftCard, error) {
	return tx.cards.GetByCodeForUpdate(code)
}

func (tx *transaction) UpdateCard(card *giftcarddomain.GiftCard) error {
	return tx.cards.Update(card)
}

func (tx *transaction) CreditWallet(input giftcardcontract.WalletCreditInput) (*walletdomain.Account, *walletdomain.Transaction, error) {
	return tx.wallet.CreditInTransaction(walletgormstore.UseTransaction(tx.db), walletcontract.CreditInput{
		UserID:    input.UserID,
		Amount:    input.Amount,
		Currency:  input.Currency,
		Type:      input.TxnType,
		Reference: input.Reference,
		Remark:    input.Remark,
		OrderID:   input.OrderID,
	})
}

var _ giftcardcontract.RedeemTransactionRunner = (*Runner)(nil)
var _ giftcardcontract.RedeemTransaction = (*transaction)(nil)
