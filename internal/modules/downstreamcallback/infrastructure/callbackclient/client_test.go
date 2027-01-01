package callbackclient

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	downstreamcontract "uuuaigc.com/api/internal/modules/downstreamcallback/contract"
	"uuuaigc.com/api/internal/shared/egress"
	"uuuaigc.com/api/internal/upstream"
	"uuuaigc.com/api/testsupport/retired"
)

func TestClientSendsSignedCallback(t *testing.T) {
	t.Run("default", func(t *testing.T) { checkSignedCallback(t, false) })
	t.Run("confirmed", func(t *testing.T) { checkSignedCallback(t, true) })
}

func checkSignedCallback(t *testing.T, confirmed bool) {
	const prefix = "UuUAiGC-"
	const secret = "downstream-secret"
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("read callback body: %v", err)
			return
		}
		if request.Method != http.MethodPost || request.Header.Get(prefix+"Api-Key") != "downstream-key" {
			t.Error("unexpected method or API key")
		}
		if _, _, _, ok := upstream.ReadAPIHeaders(request.Header); !ok {
			t.Error("ambiguous callback headers")
		}
		timestamp, err := strconv.ParseInt(request.Header.Get(prefix+"Timestamp"), 10, 64)
		if err != nil {
			t.Errorf("parse timestamp: %v", err)
			return
		}
		wantSignature := upstream.Sign(secret, http.MethodPost, signaturePath, timestamp, body)
		if request.Header.Get(prefix+"Signature") != wantSignature {
			t.Error("signature mismatch")
		}
		var payload downstreamcontract.CallbackPayload
		if err := json.Unmarshal(body, &payload); err != nil || payload.Event != "order.fulfilled" {
			t.Errorf("payload mismatch: payload=%#v err=%v", payload, err)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(server.Close)
	t.Setenv("UUUAIGC_CALLBACK_HEADER_ORIGINS", "")
	if confirmed {
		t.Setenv("UUUAIGC_CALLBACK_HEADER_ORIGINS", server.URL)
	}

	client := NewWithHTTPClient(server.Client())
	err := client.Send(context.Background(), downstreamcontract.DeliveryRequest{
		URL:       server.URL,
		APIKey:    "downstream-key",
		APISecret: secret,
		Payload: downstreamcontract.CallbackPayload{
			Event:     "order.fulfilled",
			OrderID:   8,
			Timestamp: 1_700_000_000,
		},
	})
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
}

func TestClientRejectsNonSuccessContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusBadGateway)
		_, _ = writer.Write([]byte("upstream unavailable"))
	}))
	t.Cleanup(server.Close)

	err := NewWithHTTPClient(server.Client()).Send(context.Background(), downstreamcontract.DeliveryRequest{
		URL:     server.URL,
		Payload: downstreamcontract.CallbackPayload{Timestamp: 1_700_000_000},
	})
	if err == nil {
		t.Fatal("Send() should reject non-success response")
	}
}

func TestDefaultClientRejectsLoopbackTarget(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		t.Errorf("loopback callback target must not be reached")
		_, _ = writer.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(server.Close)

	err := New().Send(context.Background(), downstreamcontract.DeliveryRequest{
		URL:     server.URL,
		APIKey:  "downstream-key",
		Payload: downstreamcontract.CallbackPayload{Event: "order.fulfilled", Timestamp: 1_700_000_000},
	})
	if err == nil {
		t.Fatalf("Send() to loopback target should fail")
	}
}

func TestIsPublicIP(t *testing.T) {
	for _, tc := range []struct {
		ip   string
		want bool
	}{
		{"127.0.0.1", false}, {"10.1.2.3", false}, {"192.168.1.1", false}, {"172.16.0.9", false},
		{"169.254.169.254", false}, {"100.64.0.1", false}, {"0.0.0.0", false}, {"::1", false}, {"fd00::1", false},
		{"8.8.8.8", true}, {"1.1.1.1", true}, {"2606:4700::1111", true},
	} {
		if got := isPublicIP(net.ParseIP(tc.ip)); got != tc.want {
			t.Errorf("isPublicIP(%s) = %v, want %v", tc.ip, got, tc.want)
		}
	}
}

func TestDefaultTransportDisablesProxyAndRedirects(t *testing.T) {
	client := newSafeHTTPClient()
	if client.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("proxy can bypass destination IP checks")
	}
	if err := client.CheckRedirect(&http.Request{}, nil); err != http.ErrUseLastResponse {
		t.Fatalf("redirects must be rejected: %v", err)
	}
}

func TestCallbackErrorDoesNotExposeResponseBody(t *testing.T) {
	const secret = "customer-delivery-password-should-not-enter-logs"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(secret))
	}))
	defer server.Close()
	err := NewWithHTTPClient(server.Client()).Send(context.Background(), downstreamcontract.DeliveryRequest{URL: server.URL})
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("unsafe callback error: %v", err)
	}
}

func TestCallbackErrorsDoNotExposeURLCredentials(t *testing.T) {
	for _, address := range []string{"http://127.0.0.1:1/callback?token=private-token", "http://invalid%host/callback?token=private-token"} {
		client := NewWithHTTPClient(&http.Client{Timeout: time.Second})
		err := client.Send(context.Background(), downstreamcontract.DeliveryRequest{URL: address})
		if err == nil || strings.Contains(err.Error(), "private-token") || strings.Contains(err.Error(), address) {
			t.Fatalf("callback URL leaked or failure missing: %v", err)
		}
	}
}

func TestBlockedCallbackNeverSent(t *testing.T) {
	// A nil client cannot issue a request. The guard must run before dispatch.
	err := (&Client{}).Send(t.Context(), downstreamcontract.DeliveryRequest{URL: "https://" + retired.PayHost + "/callback"})
	if err != egress.ErrBlocked {
		t.Fatalf("got %v", err)
	}
}
