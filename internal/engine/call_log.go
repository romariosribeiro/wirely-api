package engine

import (
	"strings"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/types/events"
)

func callLogEvent(instanceID string, update *events.AppState) (Event, bool) {
	if len(update.Index) == 0 || update.Index[0] != appstate.IndexCallLog {
		return Event{}, false
	}
	record := update.SyncActionValue.GetCallLogAction().GetCallLogRecord()
	if record == nil {
		return Event{}, false
	}
	callID := strings.TrimSpace(record.GetCallID())
	if callID == "" && len(update.Index) > 1 {
		callID = strings.TrimSpace(update.Index[1])
	}
	if callID == "" {
		return Event{}, false
	}

	data := map[string]any{
		"id": callID, "source": "app_state", "media": nil, "durationSeconds": nil,
	}
	if record.IsVideo != nil {
		media := "audio"
		if record.GetIsVideo() {
			media = "video"
		}
		data["media"] = media
	}
	if record.Duration != nil && record.GetDuration() >= 0 {
		data["durationSeconds"] = record.GetDuration()
	}
	if record.CallResult != nil {
		data["result"] = record.GetCallResult().String()
	}
	if record.IsIncoming != nil {
		data["incoming"] = record.GetIsIncoming()
	}
	if creator := record.GetCallCreatorJID(); creator != "" {
		data["creator"] = creator
	}
	if group := record.GetGroupJID(); group != "" {
		data["group"] = group
	}
	if start := record.GetStartTime(); start > 0 && start < 253402300800 {
		data["startedAt"] = time.Unix(start, 0).UTC().Format(time.RFC3339)
	}
	var timestamp time.Time
	if updatedAt := update.SyncActionValue.GetTimestamp(); updatedAt > 0 {
		timestamp = time.UnixMilli(updatedAt)
	}
	return newEvent("call.log", instanceID, timestamp, data), true
}
