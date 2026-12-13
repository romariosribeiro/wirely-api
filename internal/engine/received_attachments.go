package engine

import (
	"context"
	"errors"
	"net/url"
	"os"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

const maxMessageThumbnailBytes = 2 << 20

func (m *Manager) cacheMessageThumbnail(current *session, message *events.Message) map[string]any {
	messageID := string(message.Info.ID)
	if messageID == "" {
		return nil
	}
	content := message.Message
	link := content.GetExtendedTextMessage()
	thumbnail := link.GetJPEGThumbnail()
	for _, attachment := range []interface{ GetJPEGThumbnail() []byte }{
		content.GetImageMessage(), content.GetVideoMessage(), content.GetDocumentMessage(),
	} {
		if len(thumbnail) == 0 {
			thumbnail = attachment.GetJPEGThumbnail()
		}
	}
	if len(thumbnail) > maxMessageThumbnailBytes || (len(thumbnail) == 0 && link.GetThumbnailDirectPath() == "") {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	stored, err := m.cacheReceivedFile(ctx, current, thumbnailStorageID(messageID), receivedMediaMetadata{
		MessageID: messageID, Kind: "thumbnail",
		Status: message.Info.Chat == types.StatusBroadcastJID && !message.Info.IsFromMe,
	}, maxMessageThumbnailBytes, func(ctx context.Context, file *os.File) error {
		if len(thumbnail) == 0 {
			var err error
			thumbnail, err = current.client.DownloadThumbnail(ctx, link)
			if err != nil {
				return err
			}
		}
		if len(thumbnail) > maxMessageThumbnailBytes {
			return errors.New("thumbnail exceeds the receive limit")
		}
		_, err := file.Write(thumbnail)
		return err
	})
	if err != nil {
		return nil
	}
	return map[string]any{
		"mimetype": stored.MIMEType, "size": stored.Size,
		"downloadUrl": "/api/messages/" + url.PathEscape(messageID) + "/thumbnail",
	}
}

func (m *Manager) OpenMessageThumbnail(_ context.Context, instanceID, messageID string) (ReceivedMedia, error) {
	return m.openReceivedFile(instanceID, thumbnailStorageID(messageID), messageID)
}

func thumbnailStorageID(messageID string) string {
	return "thumbnail\x00" + messageID
}

func (m *Manager) handleGroupHistoryBundle(current *session, info types.MessageInfo, bundle *waE2E.MessageHistoryBundle) {
	metadata := bundle.GetMessageHistoryMetadata()
	if info.IsFromMe || info.ID == "" || info.Chat.Server != types.GroupServer ||
		!isGroupHistoryReceiver(metadata.GetHistoryReceivers(), current.client.Store.GetJID(), current.client.Store.GetLID()) {
		return
	}
	groupJID := info.Chat.ToNonAD().String()
	messageID := string(info.ID)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	stored, err := m.cacheReceivedFile(ctx, current, groupHistoryStorageID(groupJID, messageID), receivedMediaMetadata{
		MessageID: messageID, Kind: "group-history", MIMEType: "application/octet-stream",
		FileName: "group-history-" + safeIdentifier(messageID) + ".zlib",
	}, MaxReceivedMediaBytes, func(ctx context.Context, file *os.File) error {
		return current.client.DownloadToFile(ctx, bundle, file)
	})
	data := map[string]any{
		"type": "GROUP_HISTORY_BUNDLE", "groupJid": groupJID, "messageId": messageID,
		"messageCount": metadata.GetMessageCount(), "available": err == nil,
	}
	if err == nil {
		data["size"] = stored.Size
		data["downloadUrl"] = "/api/groups/" + url.PathEscape(groupJID) + "/history/" + url.PathEscape(messageID)
	}
	m.emit(newEvent("history.sync", current.id, info.Timestamp, data))
}

func isGroupHistoryReceiver(receivers []string, ownJID, ownLID types.JID) bool {
	for _, receiver := range receivers {
		jid, err := types.ParseJID(receiver)
		if err != nil || jid.IsEmpty() {
			continue
		}
		bare := jid.ToNonAD()
		if bare == ownJID.ToNonAD() || bare == ownLID.ToNonAD() {
			return true
		}
	}
	return false
}

func (m *Manager) OpenGroupHistoryBundle(_ context.Context, instanceID, groupJID, messageID string) (ReceivedMedia, error) {
	jid, err := parseGroupJID(groupJID)
	if err != nil {
		return ReceivedMedia{}, ErrReceivedMediaNotFound
	}
	return m.openReceivedFile(instanceID, groupHistoryStorageID(jid.String(), messageID), messageID)
}

func groupHistoryStorageID(groupJID, messageID string) string {
	return "group-history\x00" + groupJID + "\x00" + messageID
}
