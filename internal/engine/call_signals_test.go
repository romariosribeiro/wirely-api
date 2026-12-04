package engine

import (
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

func TestCallAcceptUsesLocalIdentityAndSignaledMedia(t *testing.T) {
	ownPN := types.NewJID("5511000000000", types.DefaultUserServer)
	ownLID := types.NewJID("123456", types.HiddenUserServer)
	current := &session{id: "instance", client: whatsmeow.NewClient(&store.Device{ID: &ownPN, LID: ownLID}, nil)}
	caller := types.NewJID("789012", types.HiddenUserServer)
	for _, tt := range []struct {
		name     string
		creator  types.JID
		alt      types.JID
		node     *waBinary.Node
		incoming any
		media    any
	}{
		{"incoming video", caller, types.EmptyJID, &waBinary.Node{Tag: "accept", Content: []waBinary.Node{{Tag: "audio"}, {Tag: "video"}}}, true, "video"},
		{"incoming audio", caller, types.EmptyJID, &waBinary.Node{Tag: "accept", Content: []waBinary.Node{{Tag: "audio"}}}, true, "audio"},
		{"incoming without media", caller, types.EmptyJID, nil, true, nil},
		{"outgoing alternate identity", caller, ownPN, &waBinary.Node{Tag: "accept", Attrs: waBinary.Attrs{"media": "video"}}, false, "video"},
		{"unknown caller", types.EmptyJID, types.EmptyJID, nil, nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manager := &Manager{}
			received := make(chan Event, 1)
			manager.SetEventHandler(func(event Event) { received <- event })
			manager.handleEvent(current, &events.CallAccept{
				BasicCallMeta: types.BasicCallMeta{CallID: "call-1", CallCreator: tt.creator, CallCreatorAlt: tt.alt},
				Data:          tt.node,
			})
			select {
			case event := <-received:
				if event.Event != "call.accept" || event.Data["id"] != "call-1" || event.Data["incoming"] != tt.incoming || event.Data["media"] != tt.media {
					t.Fatalf("unexpected call event: %#v", event)
				}
			case <-time.After(time.Second):
				t.Fatal("call accept event was not emitted")
			}
		})
	}
}
