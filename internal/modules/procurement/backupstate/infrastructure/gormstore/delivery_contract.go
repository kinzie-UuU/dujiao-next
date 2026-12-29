package gormstore

import (
	"encoding/json"
	"net/mail"
	"net/url"
	"strings"
	"unicode"

	backupstate "github.com/dujiao-next/internal/modules/procurement/backupstate"
	"github.com/dujiao-next/internal/upstream"
	"github.com/shopspring/decimal"
)

// Legacy supplier contracts are valid for saved receipts only. The VIP Gmail
// ID did not change, so its immutable snapshot cap distinguishes the formats.
const gmailVIPPhoneCap = "1.43"

func validPlusReceipt(productID, cap string) bool {
	switch productID {
	case backupstate.UpstreamPlusProductID:
		// A saved receipt remains bound to the cap in its original snapshot.
		// BeginBound still requires the current cap for a new purchase.
		return cap == backupstate.PlusPreflightMaxUSD || cap == "5.29" || cap == "4.90"
	case "fixture-plus-legacy":
		return cap == "3.59"
	case upstream.FangfangPlusVIPProductID:
		return cap == "3.66" || cap == "4.00"
	default:
		return false
	}
}

// parseVerifiedDeliveryPayload checks the immutable purchase body against the
// customer-facing delivery contract and returns the shop payload.
// Unknown or incomplete account fields fail closed.
func parseVerifiedDeliveryPayload(product backupstate.Product, upstreamProductID string, quantity int, preflightMaxUSD string, raw []byte) (string, error) {
	if product == backupstate.Plus && !validPlusReceipt(upstreamProductID, preflightMaxUSD) {
		return "", errDeliveryPolicy
	}
	if product == backupstate.GmailVIP && (upstreamProductID != backupstate.UpstreamGmailVIPProductID || (preflightMaxUSD != backupstate.GmailVIPPreflightMaxUSD && preflightMaxUSD != gmailVIPPhoneCap)) {
		return "", errDeliveryPolicy
	}
	if quantity != 1 || len(raw) == 0 || strings.TrimSpace(preflightMaxUSD) != preflightMaxUSD || preflightMaxUSD == "" {
		return "", errDeliveryPolicy
	}
	limit, err := decimal.NewFromString(preflightMaxUSD)
	if err != nil || !limit.IsPositive() {
		return "", errDeliveryPolicy
	}
	var out struct {
		Success *bool `json:"success"`
		Order   struct {
			Code      string `json:"orderCode"`
			Status    string `json:"status"`
			ProductID string `json:"productId"`
			Type      string `json:"productType"`
			Quantity  int    `json:"quantity"`
			Bonus     *int   `json:"bonusQuantity"`
			Final     int    `json:"finalQuantity"`
		} `json:"order"`
		Payment struct {
			Amount   json.Number `json:"amount"`
			Currency string      `json:"currency"`
		} `json:"payment"`
		Delivery struct {
			Accounts []json.RawMessage `json:"accounts"`
		} `json:"delivery"`
	}
	if json.Unmarshal(raw, &out) != nil || out.Success == nil || !*out.Success || out.Order.Status != "completed" ||
		out.Order.ProductID != upstreamProductID || out.Order.Type != "account" || out.Order.Quantity != quantity ||
		out.Order.Bonus == nil || *out.Order.Bonus < 0 || *out.Order.Bonus > 1000 || out.Order.Final != quantity+*out.Order.Bonus ||
		len(out.Delivery.Accounts) != out.Order.Final || out.Payment.Currency != "USD" {
		return "", errDeliveryPolicy
	}
	if !upstream.ValidFangfangReceiptPayment(out.Order.Code, out.Payment.Amount, limit) {
		return "", errDeliveryPolicy
	}
	lines := make([]string, 0, len(out.Delivery.Accounts))
	seen := map[string]bool{}
	for _, account := range out.Delivery.Accounts {
		var line, key string
		if product == backupstate.Plus && preflightMaxUSD == backupstate.PlusPreflightMaxUSD {
			line, key, err = upstream.FormatFangfangPasskeyAccount(account)
		} else if product == backupstate.GmailVIP && preflightMaxUSD == gmailVIPPhoneCap {
			line, key, err = upstream.FormatFangfangGmailVIPAccount(account)
		} else {
			line, key, err = formatAccountLine(product, account)
		}
		if err != nil || key == "" || seen[key] {
			return "", errDeliveryPolicy
		}
		seen[key] = true
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return "", errDeliveryPolicy
	}
	return strings.Join(lines, "\n"), nil
}

func formatAccountLine(product backupstate.Product, raw json.RawMessage) (string, string, error) {
	if product == backupstate.GmailVIP {
		line, key, err := upstream.FormatFangfangGmailVIP2FAAccount(raw)
		if err != nil {
			return "", "", errDeliveryPolicy
		}
		return line, key, nil
	}
	if product == backupstate.Gmail {
		line, key, err := upstream.FormatFangfangGmailAccount(raw)
		if err != nil {
			return "", "", errDeliveryPolicy
		}
		return line, key, nil
	}
	if product == backupstate.Plus {
		line, key, err := upstream.FormatFangfangPlusAccount(raw)
		if err != nil {
			return "", "", errDeliveryPolicy
		}
		return line, key, nil
	}
	if product != backupstate.Muse {
		return "", "", errDeliveryPolicy
	}
	var a struct {
		User        string `json:"user"`
		Password    string `json:"password"`
		VerifyEmail string `json:"verifyEmail"`
		ExpiryText  string `json:"expiryText"`
		OtherInfo   string `json:"otherInfo"`
	}
	if json.Unmarshal(raw, &a) != nil {
		return "", "", errDeliveryPolicy
	}
	user := strings.TrimSpace(a.User)
	password := strings.TrimSpace(a.Password)
	verify := strings.TrimSpace(a.VerifyEmail)
	if user == "" || password == "" {
		return "", "", errDeliveryPolicy
	}
	for _, field := range []string{a.User, a.Password, a.VerifyEmail, a.OtherInfo, a.ExpiryText} {
		if strings.Contains(field, "----") || strings.ContainsFunc(field, unicode.IsControl) || strings.ContainsAny(field, "\u2028\u2029") {
			return "", "", errDeliveryPolicy
		}
	}
	if address, err := mail.ParseAddress(user); err != nil || address.Address != user {
		return "", "", errDeliveryPolicy
	}
	key := strings.ToLower(user)
	link := password
	if !isHTTPURL(link) {
		if !isHTTPURL(verify) {
			return "", "", errDeliveryPolicy
		}
		link = verify
	} else if isHTTPURL(verify) && verify != link {
		// Two different mailbox URLs cannot be resolved safely.
		return "", "", errDeliveryPolicy
	}
	// Muse customer contract: email | mailbox access link.
	return user + "----" + link, key, nil
}

func isHTTPURL(v string) bool {
	u, err := url.Parse(v)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") &&
		u.Hostname() != "" && u.User == nil && !strings.ContainsFunc(v, unicode.IsSpace)
}
