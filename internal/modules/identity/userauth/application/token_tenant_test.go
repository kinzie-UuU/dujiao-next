package application

import (
	"testing"
	"uuuaigc.com/api/internal/config"
	usercontract "uuuaigc.com/api/internal/modules/identity/user/contract"
	userdomain "uuuaigc.com/api/internal/modules/identity/user/domain"
)

func TestChallengeTokenRetainsTenant(t *testing.T) {
	cfg := &config.Config{}
	cfg.UserJWT.SecretKey = "test-challenge-tenant-secret"
	svc := &Service{cfg: cfg, userRepo: tenantChallengeUsers{}}
	token, _, _, err := svc.IssueUserChallengeToken(9, false)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := svc.BindUserChallengeTenant(token, 7)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := svc.ParseUserChallengeToken(bound)
	if err != nil {
		t.Fatal(err)
	}
	if claims.ResellerID != 7 || claims.UserID != 9 {
		t.Fatalf("wrong binding: %+v", claims)
	}
}

// Token binding still validates the live account version.
type tenantChallengeUsers struct{ usercontract.Store }

func (tenantChallengeUsers) GetByID(id uint) (*userdomain.User, error) {
	return &userdomain.User{ID: id, Status: "active"}, nil
}
