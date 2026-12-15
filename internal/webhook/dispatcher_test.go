package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/romariosribeiro/wirely-api/internal/engine"
	"github.com/romariosribeiro/wirely-api/internal/storage"
)

func webhookTestStore(t *testing.T, endpoint string) (*storage.Store, storage.Instance, string) {
	t.Helper()
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	instance, err := store.CreateInstance(context.Background(), "Webhook queue")
	if err != nil {
		t.Fatal(err)
	}
	config, err := store.SaveWebhook(context.Background(), instance.ID, endpoint, true, []string{"messages"}, false)
	if err != nil {
		t.Fatal(err)
	}
	return store, instance, config.Secret
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition was not reached")
}

func TestDispatcherPersistsSignsRetriesAndDeduplicates(t *testing.T) {
	var mu sync.Mutex
	attempts := 0
	var body []byte
	var headers http.Header
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, _ := io.ReadAll(r.Body)
		mu.Lock()
		attempts++
		current := attempts
		body = append([]byte(nil), payload...)
		headers = r.Header.Clone()
		mu.Unlock()
		if current == 1 {
			http.Error(w, "retry", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer endpoint.Close()

	store, instance, secret := webhookTestStore(t, endpoint.URL)
	dispatcher := NewDispatcher(store)
	dispatcher.client = endpoint.Client()
	dispatcher.retryDelay = func(int) time.Duration { return 0 }
	if err := dispatcher.Start(); err != nil {
		t.Fatal(err)
	}
	defer dispatcher.Close()
	event := engine.Event{ID: "evt_test", Event: "message.received", InstanceID: instance.ID,
		Timestamp: "2026-09-16T20:00:00Z", Data: map[string]any{"text": "hello", "from": "123456789012345@lid", "phone": "5511999999999"}}
	dispatcher.Dispatch(event)
	waitFor(t, func() bool {
		job, err := store.GetWebhookJob(context.Background(), instance.ID, event.ID)
		return err == nil && job.Status == "delivered"
	})

	mu.Lock()
	if attempts != 2 {
		t.Fatalf("expected two delivery attempts, got %d", attempts)
	}
	if headers.Get("X-Wirely-Event") != event.Event || headers.Get("X-Wirely-Delivery") != event.ID || headers.Get("X-Wirely-Attempt") != "2" {
		t.Fatalf("unexpected webhook headers: %#v", headers)
	}
	if headers.Get("X-Wirely-Signature") != signature(secret, body) {
		t.Fatal("webhook signature does not match")
	}
	mu.Unlock()
	var delivered engine.Event
	if err := json.Unmarshal(body, &delivered); err != nil || delivered.InstanceID != instance.ID {
		t.Fatalf("unexpected payload: %#v %v", delivered, err)
	}
	if delivered.Data["phone"] != "5511999999999" || delivered.Data["from"] != "123456789012345@lid" {
		t.Fatalf("webhook retry lost sender identity: %#v", delivered.Data)
	}

	dispatcher.Dispatch(event)
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if attempts != 2 {
		t.Fatalf("duplicate event was delivered again: %d", attempts)
	}
}

func TestMessageWebhookPreservesBotForwardedFlag(t *testing.T) {
	payloads := make(chan engine.Event, 2)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var event engine.Event
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		payloads <- event
		w.WriteHeader(http.StatusNoContent)
	}))
	defer endpoint.Close()
	store, instance, _ := webhookTestStore(t, endpoint.URL)
	dispatcher := NewDispatcher(store)
	defer dispatcher.cancel()
	dispatcher.client = endpoint.Client()
	for _, forwarded := range []bool{true, false} {
		event := engine.Event{
			ID: "evt_" + strconv.FormatBool(forwarded), Event: "message.received", InstanceID: instance.ID,
			Data: map[string]any{"text": "Quero uma cotação", "isBotForwarded": forwarded},
		}
		dispatcher.Dispatch(event)
		dispatcher.processDue()
		select {
		case received := <-payloads:
			if received.Data["isBotForwarded"] != forwarded {
				t.Fatalf("expected isBotForwarded=%t, got %#v", forwarded, received.Data)
			}
		default:
			t.Fatal("missing message webhook")
		}
	}
}

func TestDispatcherRecoversProcessingJobAndManualRetry(t *testing.T) {
	var requests atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer endpoint.Close()
	store, instance, _ := webhookTestStore(t, endpoint.URL)
	event := engine.Event{ID: "evt_recover", Event: "message.received", InstanceID: instance.ID, Timestamp: time.Now().UTC().Format(time.RFC3339)}
	body, _ := json.Marshal(event)
	if _, err := store.EnqueueWebhookJob(context.Background(), storage.WebhookJob{
		EventID: event.ID, InstanceID: instance.ID, Event: event.Event, PayloadJSON: string(body), MaxAttempts: 5,
	}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimWebhookJob(context.Background(), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	dispatcher := NewDispatcher(store)
	dispatcher.client = endpoint.Client()
	if err := dispatcher.Start(); err != nil {
		t.Fatal(err)
	}
	defer dispatcher.Close()
	waitFor(t, func() bool {
		job, err := store.GetWebhookJob(context.Background(), instance.ID, event.ID)
		return err == nil && job.Status == "delivered"
	})
	if err := dispatcher.Retry(event); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		job, err := store.GetWebhookJob(context.Background(), instance.ID, event.ID)
		return err == nil && job.Status == "delivered" && requests.Load() == 2
	})
	deliveries, total, err := store.ListWebhookDeliveries(context.Background(), instance.ID, "delivered", 1, 10)
	if err != nil || total != 2 || !deliveries[0].Manual {
		t.Fatalf("manual delivery missing: %#v %d %v", deliveries, total, err)
	}
}

func TestDispatcherFiltersGroupMessagesAndQueuedReceipts(t *testing.T) {
	var requests atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer endpoint.Close()
	store, instance, _ := webhookTestStore(t, endpoint.URL)
	ctx := context.Background()
	dispatcher := NewDispatcher(store)
	defer dispatcher.cancel()
	dispatcher.client = endpoint.Client()
	group := engine.Event{
		ID: "evt_group", InstanceID: instance.ID, Event: "message.receipt",
		Data: map[string]any{"chat": "1203631@g.us"},
	}
	if inserted, err := dispatcher.enqueue(group, false, false); err != nil || !inserted {
		t.Fatalf("enqueue with filter off: inserted=%t err=%v", inserted, err)
	}
	if err := store.UpdateInstanceSettings(ctx, instance.ID, storage.InstanceSettings{IgnoreGroups: true}); err != nil {
		t.Fatal(err)
	}
	groupMessage := engine.Event{
		ID: "evt_group_message", InstanceID: instance.ID, Event: "message.sent",
		Data: map[string]any{"chat": "1203631@g.us"},
	}
	if _, err := dispatcher.enqueue(groupMessage, false, false); !errors.Is(err, ErrWebhookUnavailable) {
		t.Fatalf("accepted group message with filter active: %v", err)
	}
	if err := dispatcher.Retry(group); !errors.Is(err, ErrWebhookUnavailable) {
		t.Fatalf("accepted group receipt with filter active: %v", err)
	}
	direct := engine.Event{
		ID: "evt_direct", InstanceID: instance.ID, Event: "message.receipt",
		Data: map[string]any{"chat": "5511999999999@s.whatsapp.net"},
	}
	if inserted, err := dispatcher.enqueue(direct, false, false); err != nil || !inserted {
		t.Fatalf("enqueue individual receipt: inserted=%t err=%v", inserted, err)
	}
	dispatcher.processDue()
	for eventID, want := range map[string]string{group.ID: "dead", direct.ID: "delivered"} {
		job, err := store.GetWebhookJob(ctx, instance.ID, eventID)
		if err != nil || job.Status != want {
			t.Fatalf("job %s: status=%s want=%s err=%v", eventID, job.Status, want, err)
		}
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("expected HTTP request only for individual receipt, got %d", got)
	}
}

func TestRetryAfterAndDisabledWebhook(t *testing.T) {
	now := time.Date(2026, 9, 17, 12, 0, 0, 0, time.UTC)
	if delay := parseRetryAfter("120", now); delay != 2*time.Minute {
		t.Fatalf("seconds Retry-After: %s", delay)
	}
	if delay := parseRetryAfter(now.Add(5*time.Minute).Format(http.TimeFormat), now); delay != 5*time.Minute {
		t.Fatalf("date Retry-After: %s", delay)
	}
	if delay := parseRetryAfter(strconv.Itoa(48*60*60), now); delay != 24*time.Hour {
		t.Fatalf("Retry-After cap: %s", delay)
	}
	if retryBackoff(1) != time.Minute || retryBackoff(2) != 5*time.Minute || retryBackoff(3) != 15*time.Minute || retryBackoff(4) != time.Hour {
		t.Fatal("unexpected retry schedule")
	}

	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	instance, err := store.CreateInstance(context.Background(), "Disabled webhook")
	if err != nil {
		t.Fatal(err)
	}
	dispatcher := NewDispatcher(store)
	event := engine.Event{ID: "evt_disabled", Event: "message.received", InstanceID: instance.ID}
	if err := dispatcher.Retry(event); !errors.Is(err, ErrWebhookUnavailable) {
		t.Fatalf("disabled webhook accepted: %v", err)
	}
}
