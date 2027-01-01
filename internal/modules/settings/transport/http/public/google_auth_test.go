package publicconfighttp

import (
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
	reseller "uuuaigc.com/api/internal/modules/reseller/contract"
	"uuuaigc.com/api/internal/shared/jsonmap"
	"uuuaigc.com/api/testsupport/retired"
)

type googleAuthPublicStub map[string]interface{}

func (s googleAuthPublicStub) PublicConfig() map[string]interface{} {
	return map[string]interface{}(s)
}

func TestResolveGoogleAuthPublicConfig(t *testing.T) {
	tests := []struct {
		name     string
		source   GoogleAuthPublic
		fallback GoogleAuthFallback
		want     map[string]interface{}
	}{
		{
			name:     "fallback enabled",
			fallback: GoogleAuthFallback{Enabled: true, ClientID: " fallback-client "},
			want:     map[string]interface{}{"enabled": true, "client_id": "fallback-client"},
		},
		{
			name:     "service overrides fallback",
			source:   googleAuthPublicStub{"enabled": true, "client_id": " runtime-client ", "unexpected": "private"},
			fallback: GoogleAuthFallback{Enabled: false, ClientID: "fallback-client"},
			want:     map[string]interface{}{"enabled": true, "client_id": "runtime-client"},
		},
		{
			name:     "missing client id fails closed",
			source:   googleAuthPublicStub{"enabled": true, "client_id": ""},
			fallback: GoogleAuthFallback{Enabled: true, ClientID: "fallback-client"},
			want:     map[string]interface{}{"enabled": false, "client_id": ""},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := resolveGoogleAuthPublicConfig(test.source, test.fallback); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("public config = %#v, want %#v", got, test.want)
			}
		})
	}
}

type configGuardFixture struct {
	hit    bool
	stored string
	source map[string]any
}

func (*configGuardFixture) CacheKey(*uint) string { return "fixture" }
func (f *configGuardFixture) GetJSON(_ context.Context, _ string, out *map[string]any) (bool, error) {
	if f.hit {
		*out = f.source
	}
	return f.hit, nil
}
func (f *configGuardFixture) SetJSON(_ context.Context, _ string, data any, _ time.Duration) error {
	raw, err := json.Marshal(data)
	f.stored = string(raw)
	return err
}
func (f *configGuardFixture) GetConfig(defaults map[string]any) (map[string]any, error) {
	if f.hit {
		panic("unexpected cache miss")
	}
	defaults["brand"] = f.source["brand"]
	return defaults, nil
}
func (*configGuardFixture) GetWalletRechargeChannelIDs() []uint             { return nil }
func (*configGuardFixture) GetWalletOnlyPayment() bool                      { return false }
func (*configGuardFixture) GetAffiliateSettingMap() (map[string]any, error) { return nil, nil }
func (*configGuardFixture) GetSMTPEnabled() bool                            { return false }
func (*configGuardFixture) GetRegistrationEnabled(bool) (bool, error)       { return true, nil }
func (*configGuardFixture) GetEmailVerificationEnabled(bool) (bool, error)  { return true, nil }
func (*configGuardFixture) GetRegistrationEmailDomainPolicy() (bool, []string, error) {
	return false, nil, nil
}
func (*configGuardFixture) GetByKey(string) (any, error)                       { return nil, nil }
func (*configGuardFixture) GetActiveHomeAnnouncement() (jsonmap.JSON, bool)    { return nil, false }
func (*configGuardFixture) GetOrderPaymentChannels() ([]map[string]any, error) { return nil, nil }
func (*configGuardFixture) ApplyPublicConfigOverlay(_ context.Context, _ reseller.TenantContext, data map[string]any) (map[string]any, error) {
	data["contact"] = jsonmap.JSON{"telegram": "https://t.me/" + retired.Contact}
	return data, nil
}
func TestPublicConfigFiltersAfterTenantOverlayAndOnCacheHits(t *testing.T) {
	const blockedIcon = "//" + retired.PayHost + "/image"
	for _, hit := range []bool{false, true} {
		f := &configGuardFixture{hit: hit, source: map[string]any{"brand": map[string]any{"site_url": "https://example.org", "site_icon": blockedIcon}}}
		handler := NewHandler(f, f, f, nil, nil, TelegramAuthFallback{}, nil, GoogleAuthFallback{}, f)
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest("GET", "/api/v1/public/config", nil)
		handler.GetConfig(c)
		body := recorder.Body.String()
		if recorder.Code != 200 || !strings.Contains(body, "https://example.org") || strings.Contains(body+f.stored, retired.Namespace) ||
			(f.stored == "") != hit || !strings.Contains(body, "server_time") || !strings.Contains(body, "app_version") {
			t.Fatalf("cache hit=%v body=%s stored=%s", hit, body, f.stored)
		}
		if f.source["brand"].(map[string]any)["site_icon"] != blockedIcon || f.source["server_time"] != nil {
			t.Fatal("changed source or cached object")
		}
	}
}
