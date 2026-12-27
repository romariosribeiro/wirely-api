package engine

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func scheduledFixture(t *testing.T, outgoing bool) (*Manager, *session, *events.Message, []byte, chan Event) {
	t.Helper()
	m, s := fallbackSession(t, "socks5://127.0.0.1:1080")
	saveTestDevice(t, s)
	ch := make(chan Event, 12)
	m.SetEventHandler(func(e Event) { ch <- e })
	key := bytes.Repeat([]byte{7}, 32)
	iv := bytes.Repeat([]byte{3}, 12)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := proto.Marshal(&waE2E.Message{Conversation: proto.String("scheduled content")})
	if err != nil {
		t.Fatal(err)
	}
	chat := types.NewJID("5511999999999", types.DefaultUserServer)
	info := types.MessageInfo{ID: "msg-01", Timestamp: time.Now().Add(-time.Hour), MessageSource: types.MessageSource{Chat: chat, Sender: chat, IsFromMe: outgoing}}
	if outgoing {
		info.Sender = s.client.Store.GetJID()
		info.MsgMetaInfo.ScheduledMessage = &types.ScheduledMessageMeta{RevealKeyID: "private-key-id", RevealKey: key, ScheduledTimestamp: time.Now().Add(-time.Minute)}
	}
	envelope := &waE2E.ConditionalRevealMessage{EncIV: iv, EncPayload: aead.Seal(nil, iv, plain, nil), RevealKeyID: proto.String("private-key-id"), ConditionalRevealMessageType: waE2E.ConditionalRevealMessage_SCHEDULED_MESSAGE.Enum()}
	return m, s, &events.Message{Info: info, Message: &waE2E.Message{ConditionalRevealMessage: envelope}}, key, ch
}

func readScheduleEvent(t *testing.T, ch chan Event) Event {
	t.Helper()
	select {
	case e := <-ch:
		body, err := json.Marshal(e)
		if err != nil || strings.Contains(string(body), "private-key-id") || strings.Contains(string(body), "BwcHBwcH") || strings.Contains(string(body), "encPayload") {
			t.Fatal("key material reached event")
		}
		if strings.HasPrefix(e.Event, "message.scheduled") && (e.Data["text"] != nil || e.Data["media"] != nil) {
			t.Fatal("content in scheduling signal")
		}
		return e
	case <-time.After(2 * time.Second):
		t.Fatal("missing event")
	}
	return Event{}
}

func TestNativeSchedulePostRequiresSuccess(t *testing.T) {
	m, s, envelope, _, ch := scheduledFixture(t, true)
	m.handleEvent(s, envelope)
	first := readScheduleEvent(t, ch)
	if first.Event != "message.scheduled" || first.Data["scheduledAt"] == nil {
		t.Fatal("missing schedule metadata")
	}
	post := &events.ScheduledMessagePost{ChatJID: envelope.Info.Chat, RevealKeyID: "private-key-id", Status: "FAILED"}
	m.handleEvent(s, post)
	if e := readScheduleEvent(t, ch); e.Event != "message.scheduled.post" || e.Data["status"] != "FAILED" {
		t.Fatal("failed post reported as sent")
	}
	post.Status = "SUCCESS"
	m.handleEvent(s, post)
	m.handleEvent(s, post)
	m.handleEvent(s, envelope)
	seen := map[string]Event{}
	for range 2 {
		e := readScheduleEvent(t, ch)
		seen[e.Event] = e
		if e.Data["scheduleId"] != first.Data["scheduleId"] {
			t.Fatal("schedule correlation missing")
		}
	}
	if sent := seen["message.sent"]; sent.Data["text"] != "scheduled content" || sent.Data["isScheduled"] != true || seen["message.scheduled.post"].Data["status"] != "SUCCESS" {
		t.Fatal("missing released text")
	}
	select {
	case e := <-ch:
		t.Fatalf("duplicate %s", e.Event)
	case <-time.After(25 * time.Millisecond):
	}
}

func TestNativeScheduleIncomingBothOrders(t *testing.T) {
	for _, early := range []bool{true, false} {
		m, s, envelope, key, ch := scheduledFixture(t, false)
		reveal := &events.ScheduledMessageReveal{ChatJID: envelope.Info.Chat, SenderJID: envelope.Info.Sender, RevealKeyID: "private-key-id", RevealKey: key}
		var a, b any = envelope, reveal
		if early {
			a, b = b, a
		}
		m.handleEvent(s, a)
		if !strings.HasPrefix(readScheduleEvent(t, ch).Event, "message.scheduled") {
			t.Fatal("early message")
		}
		m.handleEvent(s, b)
		seen := map[string]Event{}
		for range 2 {
			e := readScheduleEvent(t, ch)
			seen[e.Event] = e
		}
		e := seen["message.received"]
		if e.Data["text"] != "scheduled content" || e.Data["phone"] != "5511999999999" || e.Data["id"] != "msg-01" {
			t.Fatal("missing incoming message")
		}
	}
}

func TestNativeScheduleCancellationAndGroupFilter(t *testing.T) {
	m, s, envelope, key, ch := scheduledFixture(t, true)
	m.handleEvent(s, envelope)
	readScheduleEvent(t, ch)
	cancel := &events.Message{Info: envelope.Info, Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_MESSAGE_UNSCHEDULE.Enum(), Key: &waCommon.MessageKey{ID: proto.String(envelope.Info.ID)}}}}
	m.handleEvent(s, cancel)
	if e := readScheduleEvent(t, ch); e.Event != "message.scheduled.cancelled" || e.Data["targetId"] != "msg-01" {
		t.Fatal("missing cancellation")
	}
	m.handleEvent(s, &events.ScheduledMessagePost{ChatJID: envelope.Info.Chat, RevealKeyID: "private-key-id", Status: "SUCCESS"})
	s.settings.IgnoreGroups = true
	group := types.NewJID("12345", types.GroupServer)
	m.handleEvent(s, &events.ScheduledMessageReveal{ChatJID: group, RevealKeyID: "group-key", RevealKey: key})
	m.handleEvent(s, &events.ScheduledMessagePost{ChatJID: group, RevealKeyID: "group-post", Status: "SUCCESS"})
	select {
	case e := <-ch:
		t.Fatalf("unexpected %s", e.Event)
	case <-time.After(25 * time.Millisecond):
	}
}
