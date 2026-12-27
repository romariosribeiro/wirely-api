package storage

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestNativeScheduleVaultAndInbox(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	open := func() *Store {
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	s := open()
	instance, err := s.CreateInstance(ctx, "scheduled")
	if err != nil {
		t.Fatal(err)
	}
	id := instance.ID
	if err := s.SaveNativeSchedule(ctx, id, "reference", "target", "private-payload", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var sealed string
	if err := s.db.QueryRow("SELECT sealed FROM native_schedules").Scan(&sealed); err != nil || sealed == "" || strings.Contains(sealed, "private-payload") {
		t.Fatal("pending data not protected")
	}
	target := WebhookTarget{Enabled: true, Events: []string{"messages"}}
	for _, name := range []string{"message.scheduled", "message.scheduled.post", "message.scheduled.reveal", "message.scheduled.cancelled"} {
		if !target.Allows(name) {
			t.Fatal(name)
		}
		data := map[string]any{"chat": "12345@s.whatsapp.net", "scheduleId": "reference", "id": "msg01"}
		for _, suffix := range []string{"first", "duplicate"} {
			added, err := s.SaveActivityEvent(ctx, name+suffix, id, name, time.Now().Format(time.RFC3339), data)
			if err != nil || added != (suffix == "first") {
				t.Fatalf("deduplication %s: %v", name, err)
			}
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = open()
	if _, n, err := s.ListChats(ctx, id, "", 1, 20); err != nil || n != 0 {
		t.Fatalf("unexpected conversation after migration: %d %v", n, err)
	}
	if v, done, err := s.NativeSchedule(ctx, id, "reference"); err != nil || done || v != "private-payload" {
		t.Fatal("pending data lost on restart")
	}
	if err := s.CancelNativeSchedule(ctx, id, "target"); err != nil {
		t.Fatal(err)
	}
	if v, done, err := s.NativeSchedule(ctx, id, "reference"); err != nil || !done || v != "" {
		t.Fatal("cancelled payload retained")
	}
	if err := s.PruneNativeSchedules(ctx, time.Now().Add(31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if v, done, err := s.NativeSchedule(ctx, id, "reference"); err != nil || done || v != "" {
		t.Fatal("expired records retained")
	}
}
