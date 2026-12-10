package storage

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestMessageReceiptDeduplication(t *testing.T) {
	dataDir := t.TempDir()
	store, err := Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()
	instance, err := store.CreateInstance(ctx, "Receipts")
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateInstance(ctx, "Other receipts")
	if err != nil {
		t.Fatal(err)
	}
	const (
		phone    = "5511999999999@s.whatsapp.net"
		lid      = "123@lid"
		group    = "1203631@g.us"
		original = "2026-12-09T12:00:00Z"
		later    = "2026-12-09T12:00:10Z"
	)
	verify := func(eventID, instanceID, chat, from, alt, kind, timestamp string, fromMe, confirmed bool, ids, want []string) {
		t.Helper()
		data := map[string]any{
			"ids": ids, "chat": chat, "from": from, "chatAlt": alt,
			"type": kind, "fromMe": fromMe, "deliveryConfirmed": confirmed,
		}
		result, err := store.SaveMessageReceipt(ctx, eventID, instanceID, timestamp, data)
		if err != nil {
			t.Fatalf("%s: %v", eventID, err)
		}
		got, _ := result["ids"].([]string)
		if !slices.Equal(want, got) || !slices.Equal(data["ids"].([]string), ids) {
			t.Fatalf("%s: got %v, want %v", eventID, got, want)
		}
	}
	verify("first", instance.ID, lid, lid, phone, "", original, false, true, []string{"1", "2", "1"}, []string{"1", "2"})
	verify("overlap", instance.ID, phone, phone, lid, "", later, false, true, []string{"2", "3"}, []string{"3"})
	verify("read", instance.ID, phone, phone, "", "read", later, false, true, []string{"1"}, []string{"1"})
	verify("played", instance.ID, phone, phone, "", "played", later, false, true, []string{"1"}, []string{"1"})
	verify("own", instance.ID, phone, phone, "", "", later, true, false, []string{"1"}, []string{"1"})
	verify("participant1", instance.ID, group, phone, "", "", later, false, true, []string{"1"}, []string{"1"})
	verify("participant2", instance.ID, group, lid, "", "", later, false, true, []string{"1"}, []string{"1"})
	verify("other_instance", other.ID, phone, phone, "", "", later, false, true, []string{"1"}, []string{"1"})
	verify("retry1", instance.ID, phone, phone, "", "retry", original, false, false, []string{"1"}, []string{"1"})
	verify("duplicate_retry", instance.ID, phone, phone, "", "retry", original, false, false, []string{"1"}, nil)
	verify("retry2", instance.ID, phone, phone, "", "retry", later, false, false, []string{"1"}, []string{"1"})
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	verify("replay", instance.ID, phone, phone, "", "", later, false, true, []string{"3", "2", "1"}, nil)
	item, err := store.GetActivityEvent(ctx, instance.ID, "overlap")
	if err != nil || fmt.Sprint(item.Data["ids"]) != "[3]" {
		t.Fatalf("stored receipt did not preserve the filtered batch: %+v %v", item, err)
	}
	if err := store.PruneActivity(ctx, -time.Hour); err != nil {
		t.Fatal(err)
	}
	verify("after_pruning", instance.ID, phone, phone, "", "", later, false, true, []string{"1"}, []string{"1"})
}

func TestConcurrentMessageReceiptsPublishOnce(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	instance, err := store.CreateInstance(ctx, "Concurrent receipts")
	if err != nil {
		t.Fatal(err)
	}
	data := map[string]any{"ids": []string{"msg"}, "chat": "123@lid", "from": "123@lid", "type": "read"}
	var submissions sync.WaitGroup
	for index := range 10 {
		submissions.Go(func() {
			if _, err := store.SaveMessageReceipt(ctx, fmt.Sprintf("receipt_%d", index), instance.ID, "", data); err != nil {
				t.Error(err)
			}
		})
	}
	submissions.Wait()
	if _, total, err := store.ListActivityEvents(ctx, instance.ID, "messages", 1, 20); err != nil || total != 1 {
		t.Fatalf("concurrent receipts: total=%d err=%v", total, err)
	}
}

func TestActivityCallLogDeduplicatesReplaysAndKeepsUpdates(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	instance, err := store.CreateInstance(ctx, "Calls")
	if err != nil {
		t.Fatal(err)
	}
	data := map[string]any{"id": "call-1", "media": "audio", "durationSeconds": nil}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, test := range []struct {
		id       string
		seconds  any
		inserted bool
	}{
		{"first", nil, true}, {"replay", nil, false}, {"finished", 12, true},
	} {
		data["durationSeconds"] = test.seconds
		inserted, err := store.SaveActivityEvent(ctx, test.id, instance.ID, "call.log", now, data)
		if err != nil || inserted != test.inserted {
			t.Fatalf("save %s: inserted=%v err=%v", test.id, inserted, err)
		}
	}
	if _, total, err := store.ListActivityEvents(ctx, instance.ID, "calls", 1, 20); err != nil || total != 2 {
		t.Fatalf("unexpected call log history: total=%d err=%v", total, err)
	}
}

func TestActivityHistoryFilteringPagingAndDedupe(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	instance, err := store.CreateInstance(ctx, "Activity")
	if err != nil {
		t.Fatal(err)
	}
	events := []struct{ id, event, timestamp, messageID string }{
		{"evt_1", "message.received", "2026-09-16T10:00:00Z", "msg_1"},
		{"evt_2", "instance.status", "2026-09-16T11:00:00Z", ""},
		{"evt_3", "message.sent", "2026-09-16T12:00:00Z", "msg_2"},
		{"evt_4", "status.received", "2026-09-16T13:00:00Z", "status_1"},
	}
	for _, event := range events {
		inserted, err := store.SaveActivityEvent(ctx, event.id, instance.ID, event.event, event.timestamp, map[string]any{"id": event.messageID, "text": event.id})
		if err != nil || !inserted {
			t.Fatalf("save %s: inserted=%v err=%v", event.id, inserted, err)
		}
	}
	inserted, err := store.SaveActivityEvent(ctx, "evt_duplicate", instance.ID, "message.sent", "2026-09-16T14:00:00Z", map[string]any{"id": "msg_2"})
	if err != nil || inserted {
		t.Fatal("duplicate WhatsApp message ID must be ignored")
	}
	items, total, err := store.ListActivityEvents(ctx, instance.ID, "all", 1, 2)
	if err != nil || total != 4 || len(items) != 2 || items[0].ID != "evt_4" || items[1].ID != "evt_3" {
		t.Fatalf("unexpected page: total=%d items=%#v err=%v", total, items, err)
	}
	messages, total, err := store.ListActivityEvents(ctx, instance.ID, "messages", 1, 25)
	if err != nil || total != 2 || len(messages) != 2 {
		t.Fatalf("unexpected message filter: %d %#v %v", total, messages, err)
	}
	connections, total, err := store.ListActivityEvents(ctx, instance.ID, "connection", 1, 25)
	if err != nil || total != 1 || connections[0].Event != "instance.status" {
		t.Fatal("connection filter failed")
	}
	if _, _, err := store.ListActivityEvents(ctx, instance.ID, "bad", 1, 25); !errors.Is(err, ErrActivityFilter) {
		t.Fatal("invalid filter must fail")
	}
	loaded, err := store.GetActivityEvent(ctx, instance.ID, "evt_1")
	if err != nil || loaded.Data["text"] != "evt_1" {
		t.Fatalf("event data did not round-trip: %#v %v", loaded, err)
	}
}

func TestWebhookDeliveryHistoryAndCascade(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	instance, err := store.CreateInstance(ctx, "Deliveries")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveActivityEvent(ctx, "evt_delivery", instance.ID, "message.sent", time.Now().UTC().Format(time.RFC3339Nano), map[string]any{"id": "message_delivery"}); err != nil {
		t.Fatal(err)
	}
	for _, record := range []DeliveryRecord{
		{EventID: "evt_delivery", InstanceID: instance.ID, Event: "message.sent", URL: "https://example.com/hook", Attempt: 1, Status: "failed", HTTPStatus: 500, Error: "endpoint returned HTTP 500", Duration: 20 * time.Millisecond},
		{EventID: "evt_delivery", InstanceID: instance.ID, Event: "message.sent", URL: "https://example.com/hook", Attempt: 2, Status: "delivered", HTTPStatus: 204, Duration: 15 * time.Millisecond, Manual: true},
	} {
		if err := store.RecordWebhookDelivery(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	failed, total, err := store.ListWebhookDeliveries(ctx, instance.ID, "failed", 1, 25)
	if err != nil || total != 1 || failed[0].HTTPStatus != 500 {
		t.Fatalf("failed filter: %#v %d %v", failed, total, err)
	}
	all, total, err := store.ListWebhookDeliveries(ctx, instance.ID, "all", 1, 1)
	if err != nil || total != 2 || len(all) != 1 || !all[0].Manual {
		t.Fatalf("delivery paging: %#v %d %v", all, total, err)
	}
	loaded, err := store.GetWebhookDelivery(ctx, instance.ID, all[0].ID)
	if err != nil || loaded.Status != "delivered" {
		t.Fatal("get delivery failed", err)
	}
	if _, err := store.GetWebhookDelivery(ctx, instance.ID, 99999); !errors.Is(err, ErrDeliveryNotFound) {
		t.Fatal("missing delivery must be reported")
	}
	if err := store.RecordWebhookDelivery(ctx, DeliveryRecord{Status: "pending"}); err == nil {
		t.Fatal("invalid delivery status accepted")
	}
	if deleted, err := store.DeleteInstance(ctx, instance.ID); err != nil || !deleted {
		t.Fatal(err)
	}
	if items, total, err := store.ListWebhookDeliveries(ctx, instance.ID, "all", 1, 25); err != nil || total != 0 || len(items) != 0 {
		t.Fatal("instance deletion must cascade logs")
	}
}
