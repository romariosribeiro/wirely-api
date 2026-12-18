package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/romariosribeiro/wirely-api/internal/engine"
)

type pairingConnector struct {
	recordingConnector
	owner   string
	current engine.PairingState
}

func (p *pairingConnector) CurrentPairing(id string) (engine.PairingState, bool) {
	return p.current, id == p.owner
}

type pairingStream struct{ beforeDelivery func() }

func (stream pairingStream) Subscribe(id string) (<-chan engine.Event, func()) {
	if stream.beforeDelivery != nil {
		stream.beforeDelivery()
	}
	ch := make(chan engine.Event, 1)
	ch <- engine.Event{ID: "event", Event: engine.PairingUpdated, InstanceID: id}
	close(ch)
	return ch, func() {}
}

func TestPairingCredentialsAreScopedAndOptIn(t *testing.T) {
	store := testStore(t)
	owner, err := store.CreateInstance(context.Background(), "pair-owner")
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateInstance(context.Background(), "pair-other")
	if err != nil {
		t.Fatal(err)
	}
	connector := &pairingConnector{owner: owner.ID, current: engine.PairingState{Status: "ready", Code: "TEST-CODE", ExpiresIn: 31}}
	stream := &pairingStream{}
	app := New(Dependencies{Store: store, Connector: connector, Events: stream})
	get := func(path, token string, expected int) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		if w.Code != expected || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("unexpected response for %s: %d %v", path, w.Code, w.Header())
		}
		return w.Body.String()
	}
	const current = "/api/instance/pair"
	const events = "/api/events?events=pairing.updated"
	for _, path := range []string{current, events} {
		body := get(path, owner.APIToken, 200)
		if !strings.Contains(body, `"code":"TEST-CODE"`) || !strings.Contains(body, `"expiresIn":31`) {
			t.Fatal("missing current code")
		}
	}
	for _, body := range []string{get(current, other.APIToken, 404), get(events, other.APIToken, 200), get("/api/events", owner.APIToken, 200)} {
		if strings.Contains(body, "TEST-CODE") || strings.Contains(body, engine.PairingUpdated) {
			t.Fatal("credential leaked")
		}
	}
	connector.current = engine.PairingState{Status: "manual_required", ExpiresIn: 20}
	for _, path := range []string{current, events} {
		body := get(path, owner.APIToken, 200)
		if !strings.Contains(body, "manual_required") || strings.Contains(body, `"code"`) {
			t.Fatal("unexpected manual refresh response")
		}
	}
	stream.beforeDelivery = func() {
		if _, err := store.RotateInstanceToken(context.Background(), owner.ID); err != nil {
			t.Fatal(err)
		}
	}
	if body := get(events, owner.APIToken, 200); strings.Contains(body, "manual_required") {
		t.Fatal("revoked token retained access")
	}
}
