package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"regexp"
	"strings"

	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/shopspring/decimal"
)

// FangfangPurchaseClient is deliberately separate from the read-only Adapter.
// The caller must durably reserve the idempotency key and persist a submitting
// state BEFORE calling PurchaseOnce. Never automatically retry an uncertain result.
type FangfangPurchaseClient struct{ adapter *fangfangAdapter }
type FangfangPurchaseRequest struct {
	ProductID       string
	Quantity        int
	IdempotencyKey  string
	PreflightMaxUSD string
}

// Accounts contain delivery secrets. Persist securely; never log this result.
type FangfangPurchaseResult struct {
	// RawResponse can contain credentials on any HTTP status. The caller must
	// encrypt and durably persist it before interpreting the outcome or retrying.
	RawResponse   []byte `json:"-"`
	HTTPStatus    int
	OrderCode     string
	ProductID     string
	Quantity      int
	FinalQuantity int
	AmountUSD     string
	Accounts      []json.RawMessage `json:"-"`
}
type FangfangPurchaseError struct {
	Kind      string
	OrderCode string
}

func (e *FangfangPurchaseError) Error() string { return "Fang Fang purchase " + e.Kind }

// BeforeSubmission is true only for failures returned before the POST is sent.
// A non-success HTTP response or transport error after Do is always uncertain.
func (e *FangfangPurchaseError) BeforeSubmission() bool {
	return e != nil && (e.Kind == "invalid_request" || e.Kind == "rejected")
}

var fangfangPurchaseToken = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)
var fangfangOrderCode = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

// ValidFangfangReceiptPayment applies PurchaseOnce's order code and amount
// checks when a saved response is resumed after an interrupted purchase.
func ValidFangfangReceiptPayment(code string, raw json.Number, limit decimal.Decimal) bool {
	amount, err := fangfangAmount(raw, false)
	return fangfangOrderCode.MatchString(code) && err == nil && !amount.GreaterThan(limit)
}

func NewFangfangPurchaseClient(conn *siteconnectiondomain.Connection) (*FangfangPurchaseClient, error) {
	a, err := newFangfangAdapter(conn)
	if err != nil {
		return nil, err
	}
	return &FangfangPurchaseClient{adapter: a}, nil
}

// PurchaseOnce performs read-only USD/stock/price preflight, then at most one
// POST. The upstream contract has no atomic price cap: price changes between GET
// and POST cannot be prevented. An over-cap charge is uncertain, never fulfilled.
// The supplier documents replay with the same key, but no retention guarantee;
// orders history cannot recover credentials or search an idempotency key.
func (c *FangfangPurchaseClient) PurchaseOnce(ctx context.Context, in FangfangPurchaseRequest) (*FangfangPurchaseResult, error) {
	fail := func(kind string) (*FangfangPurchaseResult, error) { return nil, &FangfangPurchaseError{Kind: kind} }
	if c == nil || c.adapter == nil {
		return fail("invalid_request")
	}
	id, ok := c.adapter.products[in.ProductID]
	cap, err := fangfangAmount(json.Number(in.PreflightMaxUSD), false)
	if !ok || in.Quantity < 1 || in.Quantity > 1000 || !fangfangPurchaseToken.MatchString(in.IdempotencyKey) || err != nil {
		return fail("invalid_request")
	}
	if in.ProductID == FangfangPlusPasskeyProductID && (in.Quantity != 1 || !cap.LessThan(decimal.RequireFromString("5.29"))) {
		return fail("rejected")
	}
	p, err := c.adapter.GetProduct(ctx, id)
	if err != nil || p == nil || p.Currency != "USD" || len(p.SKUs) != 1 || p.SKUs[0].StockQuantity < in.Quantity {
		return fail("rejected")
	}
	unit, err := decimal.NewFromString(p.PriceAmount)
	if err != nil || !unit.IsPositive() || unit.Mul(decimal.NewFromInt(int64(in.Quantity))).GreaterThan(cap) {
		return fail("rejected")
	}
	if ctx.Err() != nil {
		return fail("rejected")
	}
	// Body.key is required by the published PurchaseRequest schema. It must never
	// be logged or added to a URL. GET authentication does not establish POST support.
	body, _ := json.Marshal(struct {
		Key       string `json:"key"`
		ProductID string `json:"product_id"`
		Quantity  int    `json:"quantity"`
	}{c.adapter.key, in.ProductID, in.Quantity})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fangfangOrigin+"/api/v2/telegram-buyer/purchase", bytes.NewReader(body))
	if err != nil {
		return fail("invalid_request")
	}
	// Go's Transport may replay POSTs with Idempotency-Key and GetBody on reused
	// connections. Explicitly remove replay support, even for an upstream retry.
	req.GetBody = nil
	req.Header.Set("Idempotency-Key", in.IdempotencyKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.adapter.client.Do(req)
	if err != nil {
		return fail("uncertain")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, fangfangResponseLimit+1))
	result := &FangfangPurchaseResult{RawResponse: raw, HTTPStatus: resp.StatusCode}
	if err != nil || len(raw) > fangfangResponseLimit {
		return result, &FangfangPurchaseError{Kind: "uncertain"}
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
	if json.Unmarshal(raw, &out) != nil || out.Success == nil {
		return result, &FangfangPurchaseError{Kind: "uncertain"}
	}
	// A POST response does not by itself prove no earlier request was charged.
	// Treat every non-success as uncertain; reconciliation decides next steps.
	uncertain := &FangfangPurchaseError{Kind: "uncertain"}
	if fangfangOrderCode.MatchString(out.Order.Code) {
		uncertain.OrderCode = out.Order.Code
	}
	result.OrderCode = uncertain.OrderCode
	result.Accounts = out.Delivery.Accounts
	amount, err := fangfangAmount(out.Payment.Amount, false)
	if resp.StatusCode != 200 || !*out.Success || uncertain.OrderCode == "" || out.Order.Status != "completed" || out.Order.ProductID != in.ProductID || out.Order.Type != "account" || out.Order.Quantity != in.Quantity || out.Order.Bonus == nil || *out.Order.Bonus < 0 || *out.Order.Bonus > 1000 || out.Order.Final != in.Quantity+*out.Order.Bonus || len(out.Delivery.Accounts) != out.Order.Final || out.Payment.Currency != "USD" || err != nil || amount.GreaterThan(cap) {
		return result, uncertain
	}
	seen := map[string]bool{}
	for _, account := range out.Delivery.Accounts {
		if in.ProductID == FangfangPlusPasskeyProductID {
			_, key, err := FormatFangfangPasskeyAccount(account)
			if err != nil || seen[key] {
				return result, uncertain
			}
			seen[key] = true
			continue
		}
		if in.ProductID == FangfangPlusVIPProductID {
			_, key, err := FormatFangfangPlusAccount(account)
			if err != nil || seen[key] {
				return result, uncertain
			}
			seen[key] = true
			continue
		}
		if in.ProductID == FangfangGmailVIPProductID {
			_, key, err := FormatFangfangGmailVIP2FAAccount(account)
			if err != nil || seen[key] {
				return result, uncertain
			}
			seen[key] = true
			continue
		}
		if in.ProductID == FangfangGmailProductID {
			_, key, err := FormatFangfangGmailAccount(account)
			if err != nil || seen[key] {
				return result, uncertain
			}
			seen[key] = true
			continue
		}
		var a struct {
			User     string `json:"user"`
			Password string `json:"password"`
		}
		if json.Unmarshal(account, &a) != nil || strings.TrimSpace(a.User) == "" || strings.TrimSpace(a.Password) == "" || seen[strings.ToLower(strings.TrimSpace(a.User))] {
			return result, uncertain
		}
		seen[strings.ToLower(strings.TrimSpace(a.User))] = true
	}
	result.ProductID, result.Quantity, result.FinalQuantity, result.AmountUSD = in.ProductID, in.Quantity, out.Order.Final, amount.String()
	return result, nil
}

var errPlusAccount = errors.New("invalid Fang Fang Plus account")
var fangfangNote = regexp.MustCompile(`(?i)^(note|instructions?|说明|备注|ghi chú)[:：] *[^[:space:]].*$`)

// FormatFangfangPlusAccount is shared by the one-shot purchase and by
// delivery from its saved receipt. Never expose a note as part of the factor.
func FormatFangfangPlusAccount(raw json.RawMessage) (string, string, error) {
	var a struct {
		User        string `json:"user"`
		Password    string `json:"password"`
		VerifyEmail string `json:"verifyEmail"`
		OtherInfo   string `json:"otherInfo"`
		ExpiryText  string `json:"expiryText"`
	}
	if json.Unmarshal(raw, &a) != nil {
		return "", "", errPlusAccount
	}
	for _, field := range []string{a.User, a.Password, a.VerifyEmail, a.OtherInfo, a.ExpiryText} {
		if strings.ContainsFunc(field, fangfangControl) || strings.Contains(field, "----") {
			return "", "", errPlusAccount
		}
	}
	user := strings.TrimSpace(a.User)
	addr, err := mail.ParseAddress(user)
	if err != nil || addr.Address != user || strings.TrimSpace(a.Password) == "" {
		return "", "", errPlusAccount
	}
	other := strings.TrimSpace(a.OtherInfo)
	verify := strings.TrimSpace(a.VerifyEmail)
	factor := strings.ToUpper(strings.ReplaceAll(other, " ", ""))
	alternate := strings.ToUpper(strings.ReplaceAll(verify, " ", ""))
	if other == "" || fangfangNote.MatchString(other) {
		factor = alternate
	} else if verify != "" && alternate != factor {
		// A recovery mailbox may accompany otherInfo, but two different
		// factors (or an ambiguous second credential) require reconciliation.
		recovery, err := mail.ParseAddress(verify)
		if err != nil || recovery.Address != verify {
			return "", "", errPlusAccount
		}
	}
	if !validFangfangTOTP(factor) {
		return "", "", errPlusAccount
	}
	line := user + "----" + a.Password + "----" + factor
	if expiry := strings.TrimSpace(a.ExpiryText); expiry != "" {
		line += "----" + expiry
	}
	return line, strings.ToLower(user), nil
}

// FormatFangfangPasskeyAccount is used both before acknowledging a purchase
// and when delivering its encrypted receipt. Never synthesize a missing field.
func FormatFangfangPasskeyAccount(raw json.RawMessage) (string, string, error) {
	var a struct {
		User, Password, VerifyEmail, OtherInfo, Passkey, ExpiryText string
	}
	if json.Unmarshal(raw, &a) != nil {
		return "", "", errPlusAccount
	}
	for _, v := range []string{a.User, a.Password, a.VerifyEmail, a.OtherInfo, a.Passkey, a.ExpiryText} {
		if strings.ContainsFunc(v, fangfangControl) || strings.Contains(v, "----") {
			return "", "", errPlusAccount
		}
	}
	email, password := strings.TrimSpace(a.User), a.Password
	factor, passkey := strings.TrimSpace(a.VerifyEmail), a.Passkey
	other := a.OtherInfo
	if strings.Contains(email, "|") {
		if password != "" || factor != "" || other != "" || passkey != "" {
			return "", "", errPlusAccount
		}
		parts := strings.Split(email, "|")
		if len(parts) != 4 {
			return "", "", errPlusAccount
		}
		email, password, factor, passkey = strings.TrimSpace(parts[0]), parts[1], parts[2], strings.TrimSpace(parts[3])
	} else if passkey == "" {
		// The buyer API's two auxiliary fields can carry the factor and the opaque Passkey.
		if factor == "" && strings.Count(other, "|") == 1 {
			factor, passkey, _ = strings.Cut(other, "|")
		} else if other == "" && strings.Count(factor, "|") == 1 {
			factor, passkey, _ = strings.Cut(factor, "|")
		} else {
			passkey = other
		}
	} else if factor == "" {
		factor = other
	} else if other != "" && other != passkey && !fangfangNote.MatchString(strings.TrimSpace(other)) {
		return "", "", errPlusAccount
	}
	addr, err := mail.ParseAddress(email)
	factor = fangfangFactor(factor)
	passkey = strings.TrimSpace(passkey)
	if err != nil || addr.Address != email || strings.TrimSpace(password) == "" || !validFangfangTOTP(factor) ||
		passkey == "" || strings.ContainsAny(passkey, "| ") || passkey == email || passkey == password || fangfangNote.MatchString(passkey) ||
		validFangfangTOTP(fangfangFactor(passkey)) || strings.Contains(passkey, "://") {
		return "", "", errPlusAccount
	}
	if _, err := mail.ParseAddress(passkey); err == nil {
		return "", "", errPlusAccount
	}
	switch strings.ToLower(passkey) {
	case "-", "null", "none", "n/a", "undefined":
		return "", "", errPlusAccount
	}
	return strings.Join([]string{email, password, factor, passkey}, "----"), strings.ToLower(email), nil
}
