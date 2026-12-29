package settingshttp

import (
	"encoding/json"
	settingsmessaging "github.com/dujiao-next/internal/modules/settings/schema/messaging"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/dujiao-next/internal/constants"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

type adminSettingsStub struct {
	value       jsonmap.JSON
	updateCalls int
}

func (s *adminSettingsStub) GetByKey(string) (jsonmap.JSON, error) {
	return s.value, nil
}

func (s *adminSettingsStub) UpdateWithEffects(string, map[string]interface{}) (settingsapp.UpdateResult, error) {
	s.updateCalls++
	return settingsapp.UpdateResult{}, nil
}

func (s *adminSettingsStub) InvalidateCallbackRoutesCache() {}

func TestAdminHandlerRejectsGoogleAuthOnGenericUpdate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &adminSettingsStub{}
	handler := NewAdminHandler(stub)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(
		http.MethodPut,
		"/api/v1/admin/settings",
		strings.NewReader(`{"key":"`+constants.SettingKeyGoogleAuthConfig+`","value":{"enabled":true,"client_id":""}}`),
	)
	context.Request.Header.Set("Content-Type", "application/json")

	handler.Update(context)

	if stub.updateCalls != 0 {
		t.Fatalf("generic update persisted protected Google auth config")
	}
	var body struct {
		StatusCode int    `json:"status_code"`
		Msg        string `json:"msg"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response %q: %v", recorder.Body.String(), err)
	}
	if recorder.Code != http.StatusOK || body.StatusCode != 400 {
		t.Fatalf("http=%d status_code=%d body=%s", recorder.Code, body.StatusCode, recorder.Body.String())
	}
	if !strings.Contains(body.Msg, "/admin/settings/google-auth") {
		t.Fatalf("unexpected rejection message: %q", body.Msg)
	}
}

// 有专用接口的配置一律不能走通用接口，否则会跳过校验与运行时生效。
func TestAdminHandlerRejectsDedicatedKeysOnGenericUpdate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for key, endpoint := range dedicatedSettingEndpoints {
		stub := &adminSettingsStub{}
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodPut, "/api/v1/admin/settings", strings.NewReader(`{"key":"`+key+`","value":{}}`))
		ctx.Request.Header.Set("Content-Type", "application/json")
		NewAdminHandler(stub).Update(ctx)
		if stub.updateCalls != 0 || !strings.Contains(recorder.Body.String(), endpoint) {
			t.Fatalf("%s: generic update must be rejected with hint %s, body=%s", key, endpoint, recorder.Body.String())
		}
	}
}

func TestSMTPAuditSnapshotExcludesCredentialsAndContent(t *testing.T) {
	fields := smtpAuditFields(settingsmessaging.SMTPSetting{Enabled: true, Password: "secret-password", Username: "secret-user", Host: "private-host", From: "private-address", FromName: "private-name", Port: 587})
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"secret-password", "secret-user", "private-host", "private-address", "private-name", "password", "username", "host", "from"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("sensitive field leaked: %s", forbidden)
		}
	}
	if fields["port"] != 587 || fields["enabled"] != true {
		t.Fatal("missing allowlisted setting fields")
	}
}

func TestAdminCallbackRoutesHideObsoleteFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &adminSettingsStub{value: jsonmap.JSON{"retired_webhook": "/api/obsolete", constants.SettingFieldStripeWebhook: "/api/custom/stripe"}}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings?key="+constants.SettingKeyCallbackRoutesConfig, nil)
	NewAdminHandler(stub).Get(ctx)
	body := recorder.Body.String()
	if !strings.Contains(body, "/api/custom/stripe") || strings.Contains(body, "retired_webhook") || strings.Contains(body, "/api/obsolete") || stub.updateCalls != 0 {
		t.Fatalf("unsupported callback routes must be hidden without changing storage: %s", body)
	}
}
