package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/romariosribeiro/wirely-api/internal/engine"
)

type recordingConnector struct {
	instanceID string
	jid        string
	err        error
	state      engine.State
	qrCode     []byte
	pairPhone  string
	pairCode   string
}

func (connector *recordingConnector) Connect(instanceID string) error {
	connector.instanceID = instanceID
	return connector.err
}

func (connector *recordingConnector) JID(string) string { return connector.jid }

func (connector *recordingConnector) State(string) (engine.State, error) {
	if connector.state.Status == "" {
		return engine.State{Status: "connected"}, nil
	}
	return connector.state, nil
}

func (connector *recordingConnector) QRCode(string) ([]byte, error) {
	return connector.qrCode, nil
}

func (connector *recordingConnector) PairPhone(_ context.Context, instanceID, phone string) (string, error) {
	connector.instanceID = instanceID
	connector.pairPhone = phone
	return connector.pairCode, connector.err
}

func TestPublicInstanceReturnsOnlyBearerOwner(t *testing.T) {
	store := testStore(t)
	instance, err := store.CreateInstance(context.Background(), "Public instance")
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateInstance(context.Background(), "Other instance")
	if err != nil {
		t.Fatal(err)
	}
	app := New(Dependencies{Store: store})
	request := httptest.NewRequest(http.MethodGet, "/api/instance", nil)
	request.Header.Set("Authorization", "Bearer "+instance.APIToken)
	response := httptest.NewRecorder()
	app.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), instance.ID) || strings.Contains(response.Body.String(), other.ID) {
		t.Fatalf("unexpected instance response: %d %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), instance.APIToken) {
		t.Fatal("instance response exposed the Bearer token")
	}
}

func TestPublicInstanceOperationsRequireBearer(t *testing.T) {
	store := testStore(t)
	instance, err := store.CreateInstance(context.Background(), "Instance operations")
	if err != nil {
		t.Fatal(err)
	}
	app := New(Dependencies{Store: store})
	tests := []struct {
		method string
		path   string
		body   string
		status int
	}{
		{http.MethodPost, "/api/instance/connect", "", 0},
		{http.MethodPost, "/api/instance/disconnect", "", 0},
		{http.MethodDelete, "/api/instance/logout", "", 0},
		{http.MethodGet, "/api/instance/pair", "", 0},
		{http.MethodPost, "/api/instance/pair", `{"phone":"5511999999999"}`, 0},
		{http.MethodPut, "/api/instance/proxy", `{"url":"socks5://proxy.example:1080"}`, http.StatusOK},
		{http.MethodDelete, "/api/instance/proxy", "", http.StatusNoContent},
		{http.MethodGet, "/api/instance/qr", "", 0},
		{http.MethodGet, "/api/instance/status", "", 0},
		{http.MethodPost, "/api/contacts/check", `{"phones":["5511999999999"]}`, 0},
	}
	for _, test := range tests {
		request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		response := httptest.NewRecorder()
		app.Handler().ServeHTTP(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without token: got %d", test.method, test.path, response.Code)
		}

		authorized := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		authorized.Header.Set("Authorization", "Bearer "+instance.APIToken)
		authorizedResponse := httptest.NewRecorder()
		app.Handler().ServeHTTP(authorizedResponse, authorized)
		expected := test.status
		if expected == 0 {
			expected = http.StatusServiceUnavailable
		}
		if authorizedResponse.Code != expected {
			t.Errorf("%s %s was not registered: got %d %s", test.method, test.path, authorizedResponse.Code, authorizedResponse.Body.String())
		}
	}
}

func TestPublicConnectConfiguresWebhookSubscriptions(t *testing.T) {
	store := testStore(t)
	instance, err := store.CreateInstance(context.Background(), "Connect subscriptions")
	if err != nil {
		t.Fatal(err)
	}
	connector := &recordingConnector{jid: "5511999999999@s.whatsapp.net"}
	app := New(Dependencies{Store: store, Connector: connector})
	eventString := "MESSAGE,SEND_MESSAGE,READ_RECEIPT,PRESENCE,HISTORY_SYNC,CHAT_PRESENCE,CALL,CONNECTION,LABEL,CONTACT,GROUP,NEWSLETTER,QRCODE"
	body := `{"webhookUrl":"https://example.com/wirely","subscribe":["` + strings.ReplaceAll(eventString, ",", `","`) + `"]}`
	request := httptest.NewRequest(http.MethodPost, "/api/instance/connect", strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+instance.APIToken)
	response := httptest.NewRecorder()
	app.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK || connector.instanceID != instance.ID || !strings.Contains(response.Body.String(), `"eventString":"`+eventString+`"`) || !strings.Contains(response.Body.String(), connector.jid) {
		t.Fatalf("unexpected connect response: %d %s", response.Code, response.Body.String())
	}
	config, err := store.GetWebhookConfig(context.Background(), instance.ID)
	if err != nil || !config.Enabled || config.URL != "https://example.com/wirely" || len(config.Events) != 9 {
		t.Fatalf("webhook was not configured: %#v err=%v", config, err)
	}
	if strings.Contains(response.Body.String(), "whsec_") {
		t.Fatal("connect response exposed the webhook signing secret")
	}
}

func TestPublicConnectReturnsQRCodeBase64(t *testing.T) {
	store := testStore(t)
	instance, _ := store.CreateInstance(context.Background(), "Connect QR")
	connector := &recordingConnector{
		state:  engine.State{Status: "qr", QRAvailable: true, QRExpiresAt: "2026-09-17T20:00:00Z"},
		qrCode: []byte("png-data"),
	}
	app := New(Dependencies{Store: store, Connector: connector})
	request := httptest.NewRequest(http.MethodPost, "/api/instance/connect", nil)
	request.Header.Set("Authorization", "Bearer "+instance.APIToken)
	response := httptest.NewRecorder()
	app.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"qrAvailable":true`) || !strings.Contains(response.Body.String(), `"data":"cG5nLWRhdGE="`) {
		t.Fatalf("unexpected QR connect response: %d %s", response.Code, response.Body.String())
	}
}

func TestPublicConnectReturnsPhonePairingCode(t *testing.T) {
	store := testStore(t)
	instance, _ := store.CreateInstance(context.Background(), "Connect phone")
	connector := &recordingConnector{pairCode: "ABCD-EFGH"}
	app := New(Dependencies{Store: store, Connector: connector})
	request := httptest.NewRequest(http.MethodPost, "/api/instance/connect", strings.NewReader(`{"phone":"5548988150709"}`))
	request.Header.Set("Authorization", "Bearer "+instance.APIToken)
	response := httptest.NewRecorder()
	app.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK || connector.pairPhone != "5548988150709" || !strings.Contains(response.Body.String(), `"pairingCode":"ABCD-EFGH"`) || !strings.Contains(response.Body.String(), `"expiresIn":160`) {
		t.Fatalf("unexpected phone pairing response: %d %s", response.Code, response.Body.String())
	}
}

func TestPublicConnectRejectsUnknownSubscription(t *testing.T) {
	store := testStore(t)
	instance, _ := store.CreateInstance(context.Background(), "Invalid subscription")
	connector := &recordingConnector{}
	app := New(Dependencies{Store: store, Connector: connector})
	request := httptest.NewRequest(http.MethodPost, "/api/instance/connect", strings.NewReader(`{"webhookUrl":"https://example.com/hook","subscribe":["UNKNOWN"]}`))
	request.Header.Set("Authorization", "Bearer "+instance.APIToken)
	response := httptest.NewRecorder()
	app.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity || connector.instanceID != "" {
		t.Fatalf("unknown subscription was accepted: %d %s", response.Code, response.Body.String())
	}
}
