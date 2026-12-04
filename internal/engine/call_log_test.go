package engine

import (
	"testing"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestCallLogEventPreservesOptionalMediaAndDuration(t *testing.T) {
	for _, test := range []struct {
		name     string
		video    *bool
		duration *int64
		media    any
		seconds  any
	}{
		{"video", proto.Bool(true), proto.Int64(32), "video", int64(32)},
		{"audio with zero duration", proto.Bool(false), proto.Int64(0), "audio", int64(0)},
		{"unavailable", nil, nil, nil, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			update := &events.AppState{
				Index: []string{appstate.IndexCallLog, "CALL-1"},
				SyncActionValue: &waSyncAction.SyncActionValue{
					Timestamp: proto.Int64(1796396400000),
					CallLogAction: &waSyncAction.CallLogAction{CallLogRecord: &waSyncAction.CallLogRecord{
						IsVideo: test.video, Duration: test.duration, CallResult: waSyncAction.CallLogRecord_CONNECTED.Enum(),
					}},
				},
			}
			manager := &Manager{}
			received := make(chan Event, 1)
			manager.SetEventHandler(func(event Event) { received <- event })
			manager.handleEvent(&session{id: "instance"}, update)
			select {
			case event := <-received:
				if event.Event != "call.log" || event.InstanceID != "instance" || event.Data["id"] != "CALL-1" ||
					event.Data["result"] != "CONNECTED" || event.Data["media"] != test.media || event.Data["durationSeconds"] != test.seconds {
					t.Fatalf("unexpected event: %#v", event)
				}
			case <-time.After(time.Second):
				t.Fatal("call log was not emitted")
			}
		})
	}
}
