package engine

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/romariosribeiro/wirely-api/internal/storage"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestIgnoreGroupsFiltersMessagesAndReceipts(t *testing.T) {
	group := types.NewJID("1203631", types.GroupServer)
	contact := types.NewJID("5511888888888", types.DefaultUserServer)
	for _, test := range []struct {
		name         string
		ignoreGroups bool
		chat         types.JID
		want         int
	}{
		{"ignored group without group flag", true, group, 0},
		{"individual conversation", true, contact, 2},
		{"group with filter off", false, group, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				manager := &Manager{}
				current := &session{
					id: "instance", client: &whatsmeow.Client{Store: &store.Device{}},
					settings: storage.InstanceSettings{IgnoreGroups: test.ignoreGroups},
				}
				dispatched := make(chan Event, 2)
				manager.SetEventHandler(func(event Event) { dispatched <- event })
				source := types.MessageSource{Chat: test.chat, Sender: contact}
				manager.handleEvent(current, &events.Receipt{MessageSource: source, MessageIDs: []string{"message-1"}})
				manager.handleEvent(current, &events.Message{
					Info:    types.MessageInfo{MessageSource: source, ID: "message-1"},
					Message: &waE2E.Message{Conversation: proto.String("Hello")},
				})
				synctest.Wait()
				if got := len(dispatched); got != test.want {
					t.Fatalf("dispatched %d events, want %d", got, test.want)
				}
			})
		})
	}
}

func TestIncomingMessageEvent(t *testing.T) {
	timestamp := time.Date(2026, time.September, 16, 20, 30, 0, 0, time.UTC)
	event := incomingMessageEvent("instance-1", &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:    types.NewJID("5511999999999", types.DefaultUserServer),
				Sender:  types.NewJID("5511888888888", types.DefaultUserServer),
				IsGroup: false, IsFromMe: false,
			},
			ID: "message-1", PushName: "Customer", Timestamp: timestamp, Type: "text",
		},
		Message: &waE2E.Message{Conversation: proto.String("Hello Wirely")},
	})

	if event.Event != "message.received" || event.InstanceID != "instance-1" {
		t.Fatalf("unexpected event envelope: %#v", event)
	}
	if event.Data["isBotForwarded"] != false {
		t.Fatalf("ordinary messages must include isBotForwarded=false: %#v", event.Data)
	}
	if event.Timestamp != timestamp.Format(time.RFC3339) {
		t.Fatalf("unexpected timestamp: %s", event.Timestamp)
	}
	if event.Data["id"] != "message-1" || event.Data["text"] != "Hello Wirely" {
		t.Fatalf("unexpected message data: %#v", event.Data)
	}
	if event.Data["from"] != "5511888888888@s.whatsapp.net" || event.Data["chat"] != "5511999999999@s.whatsapp.net" {
		t.Fatalf("unexpected JIDs: %#v", event.Data)
	}
	if event.Data["phone"] != "5511888888888" {
		t.Fatalf("missing sender phone: %#v", event.Data)
	}
}

func TestMessageTextUsesMediaCaption(t *testing.T) {
	message := &waE2E.Message{
		ImageMessage: &waE2E.ImageMessage{Caption: proto.String("Photo caption")},
	}
	if text := messageText(message); text != "Photo caption" {
		t.Fatalf("unexpected media caption: %q", text)
	}
}

func TestIncomingBotForwardedMessage(t *testing.T) {
	message := (&events.Message{
		Info: types.MessageInfo{ID: "forwarded-1"},
		RawMessage: &waE2E.Message{BotForwardedMessage: &waE2E.FutureProofMessage{
			Message: &waE2E.Message{Conversation: proto.String("Quero uma cotação")},
		}},
	}).UnwrapRaw()
	event := (&Manager{}).prepareIncomingMessage(&session{id: "instance-1"}, message)
	if event.Data["isBotForwarded"] != true || event.Event != "message.received" || event.Data["text"] != "Quero uma cotação" {
		t.Fatalf("unexpected bot-forwarded message: %#v", event)
	}
}

func TestEditedMessageTextUnwrapsGroupMention(t *testing.T) {
	message := &events.Message{Message: &waE2E.Message{
		ProtocolMessage: &waE2E.ProtocolMessage{
			Type: waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
			EditedMessage: &waE2E.Message{GroupMentionedMessage: &waE2E.FutureProofMessage{
				Message: &waE2E.Message{Conversation: proto.String("Updated message")},
			}},
		},
	}}
	event := incomingMessageEvent("instance-1", message)
	if event.Event != "message.updated" || event.Data["text"] != "Updated message" {
		t.Fatalf("unexpected edited message: %#v", event)
	}
}

func TestReceiptDeliveryRequiresRecipient(t *testing.T) {
	own := types.NewJID("5511999999999", types.DefaultUserServer)
	ownLID := types.NewJID("100", types.HiddenUserServer)
	recipient := types.NewJID("5511888888888", types.DefaultUserServer)
	recipientLID := types.NewJID("200", types.HiddenUserServer)
	group := types.NewJID("1203631", types.GroupServer)
	device := &store.Device{ID: &own, LID: ownLID}
	for _, test := range []struct {
		name      string
		source    types.MessageSource
		typ       types.ReceiptType
		fromMe    bool
		confirmed bool
	}{
		{"sender receipt", types.MessageSource{Chat: recipient, Sender: recipient}, types.ReceiptTypeSender, true, false},
		{"own grouped receipt", types.MessageSource{Chat: group, Sender: ownLID, IsGroup: true}, types.ReceiptTypeDelivered, true, false},
		{"own linked device", types.MessageSource{Chat: recipient, Sender: own, IsFromMe: true}, types.ReceiptTypePlayed, true, false},
		{"recipient delivery", types.MessageSource{Chat: recipientLID, Sender: recipientLID, SenderAlt: recipient}, types.ReceiptTypeDelivered, false, true},
		{"group participant read", types.MessageSource{Chat: group, Sender: recipient, IsGroup: true}, types.ReceiptTypeRead, false, true},
		{"group without participant", types.MessageSource{Chat: group, IsGroup: true}, types.ReceiptTypeDelivered, false, false},
		{"retry", types.MessageSource{Chat: recipient, Sender: recipient}, types.ReceiptTypeRetry, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			event := receiptEvent("instance-1", &events.Receipt{MessageSource: test.source, Type: test.typ}, device)
			if event.Data["fromMe"] != test.fromMe || event.Data["deliveryConfirmed"] != test.confirmed {
				t.Fatalf("unexpected receipt fields: %#v", event.Data)
			}
			if test.name == "recipient delivery" && event.Data["chatAlt"] != recipient.String() {
				t.Fatalf("missing alternate recipient: %#v", event.Data)
			}
		})
	}
}
