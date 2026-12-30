package consumer

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"uuuaigc.com/api/internal/app/container"
	"uuuaigc.com/api/internal/crypto"
	channelapp "uuuaigc.com/api/internal/modules/channelclient/application"
	channelcontract "uuuaigc.com/api/internal/modules/channelclient/contract"
	channeldomain "uuuaigc.com/api/internal/modules/channelclient/domain"
	"uuuaigc.com/api/internal/queue"
	"uuuaigc.com/api/internal/upstream"
)

type botEndpointFixture struct {
	channelcontract.Store
	client *channeldomain.Client
}

func (f botEndpointFixture) FindActiveByChannelType(string) (*channeldomain.Client, error) {
	return f.client, nil
}

func TestBotNotifyKeepsLegacyHeadersForUnconfirmedChannels(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		key, stamp, sig, ok := upstream.ReadChannelHeaders(req.Header)
		ts, err := upstream.ParseTimestamp(stamp)
		body, bodyErr := io.ReadAll(req.Body)
		if !ok || key != "synthetic" || req.Header.Get("Dujiao-Next-Channel-Key") != key || err != nil || bodyErr != nil ||
			!upstream.Verify("bot-secret", req.Method, req.URL.Path, sig, ts, body) {
			t.Error("unexpected notification signature or header family")
		}
		w.WriteHeader(401)
	}))
	defer server.Close()
	t.Setenv("UUUAIGC_CHANNEL_HEADER_ORIGINS", server.URL)
	secret, err := crypto.Encrypt(crypto.DeriveKey("app-test"), "bot-secret")
	if err != nil {
		t.Fatal("could not prepare channel fixture")
	}
	store := botEndpointFixture{client: &channeldomain.Client{ID: 1, ChannelKey: "synthetic", ChannelSecret: secret, CallbackURL: server.URL}}
	worker := New(&container.Container{ChannelClientService: channelapp.NewService(store, "app-test")})
	task, err := queue.NewBotNotifyTask(queue.BotNotifyPayload{OrderID: 1, TelegramUserID: "fixture"})
	if err != nil {
		t.Fatal("could not prepare notification")
	}
	if err := worker.handleBotNotify(t.Context(), task); err != nil || calls.Load() != 1 {
		t.Fatal("notification must be attempted once")
	}
}
