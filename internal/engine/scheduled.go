package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

// WhatsApp may deliver the envelope and the MEX notification in either
// order. This structure is only serialized inside the encrypted vault.
type nativeSchedule struct {
	Chat         types.JID
	Info         *types.MessageInfo
	Envelope     []byte
	PostKey      []byte
	PostStatus   string
	RevealKey    []byte
	RevealSender types.JID
	At           time.Time
	Released     time.Time
}

func isScheduledSignal(v *events.Message) bool {
	return v.Message.GetConditionalRevealMessage() != nil ||
		v.Message.GetProtocolMessage().GetType() == waE2E.ProtocolMessage_MESSAGE_UNSCHEDULE
}

func scheduleRef(account, identifier string) string {
	digest := sha256.Sum256([]byte(account + "\x00" + identifier))
	return hex.EncodeToString(digest[:])
}

func scheduledMessageRef(account string, chat types.JID, id string) string {
	return "msg:" + scheduleRef(account, chat.ToNonAD().String()+"\x00"+id)
}

func (m *Manager) handleScheduled(s *session, signal any) {
	s.scheduleMu.Lock()
	defer s.scheduleMu.Unlock()
	s.mu.RLock()
	settings, retired := s.settings, s.retired
	s.mu.RUnlock()
	if retired {
		return
	}
	account := s.client.Store.GetJID().ToNonAD()
	if account.IsEmpty() {
		return
	}
	ctx := s.client.BackgroundEventCtx
	var chat types.JID
	var keyID, kind string
	var stamp time.Time
	switch v := signal.(type) {
	case *events.Message:
		chat, stamp = v.Info.Chat, v.Info.Timestamp
		if p := v.Message.GetProtocolMessage(); p != nil && p.GetType() == waE2E.ProtocolMessage_MESSAGE_UNSCHEDULE {
			target := p.GetKey().GetID()
			if target == "" || chat.IsEmpty() {
				return
			}
			if err := m.store.CancelNativeSchedule(ctx, s.id, scheduledMessageRef(account.String(), chat, target)); err != nil {
				slog.Error("failed to cancel native schedule", "instance_id", s.id)
				return
			}
			m.emit(newEvent("message.scheduled.cancelled", s.id, stamp, map[string]any{
				"targetId": target, "chat": chat.ToNonAD().String(), "isGroup": v.Info.IsGroup || chat.Server == types.GroupServer, "fromMe": v.Info.IsFromMe,
			}))
			return
		}
		envelope := v.Message.GetConditionalRevealMessage()
		if envelope == nil || envelope.GetConditionalRevealMessageType() != waE2E.ConditionalRevealMessage_SCHEDULED_MESSAGE || v.Info.ID == "" || chat.IsEmpty() {
			return
		}
		keyID = envelope.GetRevealKeyID()
		if meta := v.Info.MsgMetaInfo.ScheduledMessage; meta != nil {
			if keyID != "" && meta.RevealKeyID != keyID {
				return
			}
			keyID = meta.RevealKeyID
		}
		kind = "message.scheduled"
	case *events.ScheduledMessagePost:
		chat, keyID, stamp, kind = v.ChatJID, v.RevealKeyID, v.Mex.Timestamp, "message.scheduled.post"
		if v.Status == "" {
			return
		}
	case *events.ScheduledMessageReveal:
		chat, keyID, stamp, kind = v.ChatJID, v.RevealKeyID, v.Mex.Timestamp, "message.scheduled.reveal"
		if len(v.RevealKey) != 32 {
			return
		}
	default:
		return
	}
	if keyID == "" || (settings.IgnoreGroups && chat.Server == types.GroupServer) || chat == types.StatusBroadcastJID {
		return
	}
	ref := scheduleRef(account.String(), keyID)
	raw, done, err := m.store.NativeSchedule(ctx, s.id, ref)
	if err != nil {
		slog.Error("failed to read native schedule", "instance_id", s.id)
		return
	}
	if done {
		return
	}
	var pending nativeSchedule
	if raw != "" && json.Unmarshal([]byte(raw), &pending) != nil {
		return
	}
	if !chat.IsEmpty() {
		if !pending.Chat.IsEmpty() && pending.Chat != chat.ToNonAD() {
			return
		}
		pending.Chat = chat.ToNonAD()
	}
	if settings.IgnoreGroups && pending.Chat.Server == types.GroupServer {
		return
	}
	if !pending.merge(signal, stamp) {
		return
	}
	var messageRef string
	if pending.Info != nil {
		if settings.IgnoreGroups && pending.Info.IsGroup {
			return
		}
		messageRef = scheduledMessageRef(account.String(), pending.Chat, pending.Info.ID)
		_, cancelled, err := m.store.NativeSchedule(ctx, s.id, messageRef)
		if err != nil || cancelled {
			return
		}
	}
	msg, decryptErr := pending.open()
	if decryptErr != nil {
		slog.Warn("invalid native scheduled message", "instance_id", s.id)
		return
	}
	// Never use a local clock to release a message. Time only limits retention.
	until := time.Now().Add(24 * time.Hour)
	if pending.At.After(time.Now()) {
		until = pending.At.Add(24 * time.Hour)
	}
	var payload []byte
	if msg == nil {
		payload, err = json.Marshal(pending)
		if err != nil {
			return
		}
	}
	if err = m.store.SaveNativeSchedule(ctx, s.id, ref, messageRef, string(payload), until); err != nil {
		slog.Error("failed to save native schedule", "instance_id", s.id)
		return
	}
	if !pending.Chat.IsEmpty() {
		data := map[string]any{"scheduleId": ref, "chat": pending.Chat.String(), "isGroup": pending.Chat.Server == types.GroupServer}
		if !pending.At.IsZero() {
			data["scheduledAt"] = pending.At.UTC().Format(time.RFC3339)
		}
		if pending.Info != nil {
			data["id"] = pending.Info.ID
			data["fromMe"] = pending.Info.IsFromMe
		}
		switch v := signal.(type) {
		case *events.ScheduledMessagePost:
			data["status"] = v.Status
			data["fromMe"] = true
		case *events.ScheduledMessageReveal:
			data["fromMe"] = false
			if !v.SenderJID.IsEmpty() {
				data["from"] = v.SenderJID.ToNonAD().String()
			}
		}
		m.emit(newEvent(kind, s.id, stamp, data))
	}
	if msg != nil {
		m.deliverMessage(s, msg, settings, ref, pending.At)
	}
}

func (p *nativeSchedule) merge(signal any, stamp time.Time) bool {
	switch v := signal.(type) {
	case *events.Message:
		if p.Info != nil || (v.Info.IsFromMe && len(p.RevealKey) != 0) || (!v.Info.IsFromMe && p.PostStatus != "") {
			return false
		}
		info := v.Info
		if meta := info.MsgMetaInfo.ScheduledMessage; meta != nil {
			if info.IsFromMe {
				p.PostKey = meta.RevealKey
			}
			if !meta.ScheduledTimestamp.IsZero() {
				p.At = meta.ScheduledTimestamp
			}
			info.MsgMetaInfo.ScheduledMessage = nil
		}
		blob, err := proto.Marshal(v.Message.GetConditionalRevealMessage())
		if err != nil {
			return false
		}
		p.Info, p.Envelope = &info, blob
	case *events.ScheduledMessagePost:
		if len(p.RevealKey) != 0 || p.PostStatus == v.Status || p.PostStatus == "SUCCESS" || (p.Info != nil && !p.Info.IsFromMe) {
			return false
		}
		p.PostStatus = v.Status
		if v.Status == "SUCCESS" {
			p.Released = stamp
		}
	case *events.ScheduledMessageReveal:
		if p.PostStatus != "" || len(p.RevealKey) != 0 || (p.Info != nil && p.Info.IsFromMe) {
			return false
		}
		if v.ScheduledTimestamp.Unix() > 0 {
			p.At = time.Unix(v.ScheduledTimestamp.Unix(), 0)
		}
		p.RevealKey, p.RevealSender, p.Released = v.RevealKey, v.SenderJID, stamp
	}
	return true
}

func (p *nativeSchedule) open() (*events.Message, error) {
	if p.Info == nil {
		return nil, nil
	}
	info := *p.Info
	key := p.RevealKey
	if info.IsFromMe {
		if p.PostStatus != "SUCCESS" {
			return nil, nil
		}
		key = p.PostKey
	} else if !p.RevealSender.IsEmpty() && p.RevealSender.ToNonAD() != info.Sender.ToNonAD() && p.RevealSender.ToNonAD() != info.SenderAlt.ToNonAD() {
		return nil, errors.New("scheduled sender mismatch")
	}
	if len(key) == 0 {
		return nil, nil
	}
	var envelope waE2E.ConditionalRevealMessage
	if err := proto.Unmarshal(p.Envelope, &envelope); err != nil {
		return nil, err
	}
	raw, err := whatsmeow.DecryptConditionalRevealMessage(&envelope, key)
	if err != nil {
		return nil, err
	}
	info.Timestamp = p.Released
	if info.Timestamp.IsZero() {
		info.Timestamp = time.Now()
	}
	msg := (&events.Message{Info: info, RawMessage: raw}).UnwrapRaw()
	if msg.Message == nil || isScheduledSignal(msg) {
		return nil, errors.New("invalid scheduled content")
	}
	if media, ok := incomingMediaFromMessage(msg.Message); ok {
		msg.Info.MediaType = media.kind
	} else if messageText(msg.Message) != "" {
		msg.Info.Type, msg.Info.MediaType = "text", ""
	}
	return msg, nil
}
