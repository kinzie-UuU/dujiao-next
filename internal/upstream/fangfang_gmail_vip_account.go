package upstream

import (
	"encoding/json"
	"errors"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

const FangfangGmailVIPProductID = "fixture-gmail-vip-example"

var gmailVIPPhone = regexp.MustCompile(`^\+?[0-9]{7,15}$`)
var errGmailVIPAccount = errors.New("invalid Fang Fang Gmail VIP account")

type gmailVIPAccount struct {
	User        string `json:"user"`
	Password    string `json:"password"`
	VerifyEmail string `json:"verifyEmail"`
	OtherInfo   string `json:"otherInfo"`
	ExpiryText  string `json:"expiryText"`
}

// FormatFangfangGmailVIPAccount preserves the historical four-part delivery
// contract. A verification URL is private delivery data, never a URL to fetch.
// Unknown structured field mappings fail closed instead of guessing which
// field contains the phone or the link.
func FormatFangfangGmailVIPAccount(raw json.RawMessage) (string, string, error) {
	var a gmailVIPAccount

	if json.Unmarshal(raw, &a) != nil || a.Password != "" || a.VerifyEmail != "" || a.OtherInfo != "" || a.ExpiryText != "" {
		return "", "", errGmailVIPAccount
	}
	if strings.Contains(a.User, "----") || strings.ContainsFunc(a.User, fangfangControl) {
		return "", "", errGmailVIPAccount
	}
	parts := strings.Split(a.User, "|")
	if len(parts) != 4 {
		return "", "", errGmailVIPAccount
	}
	email, password := strings.TrimSpace(parts[0]), parts[1]
	phone, link := strings.TrimSpace(parts[2]), strings.TrimSpace(parts[3])
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || !strings.HasSuffix(strings.ToLower(email), "@gmail.com") || strings.TrimSpace(password) == "" || !gmailVIPPhone.MatchString(phone) {
		return "", "", errGmailVIPAccount
	}
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.Opaque != "" || strings.ContainsFunc(link, unicode.IsSpace) {
		return "", "", errGmailVIPAccount
	}
	return email + "----" + password + "----" + phone + "----" + link, strings.ToLower(email), nil
}

// FormatFangfangGmailVIP2FAAccount accepts only the three advertised fields.
// Keep the original password bytes and never treat a recovery email or phone
// as the second factor. A separate parser handles historical phone receipts.
func FormatFangfangGmailVIP2FAAccount(raw json.RawMessage) (string, string, error) {
	var a gmailVIPAccount
	if json.Unmarshal(raw, &a) != nil || a.ExpiryText != "" {
		return "", "", errGmailVIPAccount
	}
	for _, v := range []string{a.User, a.Password, a.VerifyEmail, a.OtherInfo} {
		if strings.Contains(v, "----") || strings.ContainsFunc(v, fangfangControl) {
			return "", "", errGmailVIPAccount
		}
	}
	email, password, factor := a.User, a.Password, a.OtherInfo
	if strings.Contains(email, "|") {
		parts := strings.Split(email, "|")
		if len(parts) != 3 || password != "" || a.VerifyEmail != "" || factor != "" {
			return "", "", errGmailVIPAccount
		}
		email, password, factor = parts[0], parts[1], parts[2]
	} else if a.VerifyEmail != "" {
		other := strings.TrimSpace(factor)
		if other != "" && !fangfangNote.MatchString(other) && fangfangFactor(other) != fangfangFactor(a.VerifyEmail) {
			return "", "", errGmailVIPAccount
		}
		factor = a.VerifyEmail
	}
	email = strings.TrimSpace(email)
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || !strings.HasSuffix(strings.ToLower(email), "@gmail.com") || strings.TrimSpace(password) == "" {
		return "", "", errGmailVIPAccount
	}
	factor = fangfangFactor(factor)
	if !validFangfangTOTP(factor) {
		return "", "", errGmailVIPAccount
	}
	return email + "----" + password + "----" + factor, strings.ToLower(email), nil
}
