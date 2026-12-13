package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

const MaxReceivedMediaBytes = 100 << 20

var ErrReceivedMediaNotFound = errors.New("received media not found")

type ReceivedMedia struct {
	File     *os.File
	Kind     string
	MIMEType string
	FileName string
	Size     int64
	SavedAt  time.Time
}

type receivedMediaMetadata struct {
	MessageID string `json:"messageId"`
	Kind      string `json:"type"`
	MIMEType  string `json:"mimetype"`
	FileName  string `json:"fileName"`
	Size      int64  `json:"size"`
	SavedAt   string `json:"savedAt"`
	Status    bool   `json:"status,omitempty"`
}

type incomingMedia struct {
	download whatsmeow.DownloadableMessage
	kind     string
	mimeType string
	fileName string
	declared uint64
	caption  string
	duration uint32
	voice    bool
	animated bool
}

func (m *Manager) prepareIncomingMessage(current *session, message *events.Message) Event {
	event := incomingMessageEvent(current.id, message)
	if _, known := event.Data["phone"]; !known && message.Info.Sender.Server == types.HiddenUserServer &&
		current.client != nil && current.client.Store != nil && current.client.Store.LIDs != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		jid, err := current.client.Store.LIDs.GetPNForLID(ctx, message.Info.Sender.ToNonAD())
		cancel()
		if err == nil {
			if phone := senderPhoneFromJID(jid); phone != "" {
				event.Data["phone"] = phone
			}
		}
	}
	addStructuredMessageMetadata(event.Data, message.Message)
	if !message.IsViewOnce {
		if thumbnail := m.cacheMessageThumbnail(current, message); thumbnail != nil {
			event.Data["thumbnail"] = thumbnail
		}
	}
	media, ok := incomingMediaFromMessage(message.Message)
	if !ok {
		return event
	}
	messageID := string(message.Info.ID)
	media.fileName = receivedMediaFileName(messageID, media.fileName, media.mimeType)
	metadata := map[string]any{
		"available": false, "type": media.kind, "mimetype": media.mimeType,
		"fileName": media.fileName, "size": media.declared,
		"downloadUrl": "/api/messages/" + url.PathEscape(messageID) + "/media",
	}
	if media.caption != "" {
		metadata["caption"] = media.caption
	}
	if media.duration > 0 {
		metadata["duration"] = media.duration
	}
	if media.voice {
		metadata["voice"] = true
	}
	if media.animated {
		metadata["animated"] = true
	}
	event.Data["media"] = metadata
	event.Data["type"] = media.kind
	event.Data["mimetype"] = media.mimeType
	event.Data["fileName"] = media.fileName
	event.Data["fileSize"] = media.declared
	if media.declared > MaxReceivedMediaBytes {
		metadata["error"] = fmt.Sprintf("media exceeds the %d MB receive limit", MaxReceivedMediaBytes>>20)
		return event
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	stored, err := m.cacheReceivedFile(ctx, current, messageID, receivedMediaMetadata{
		MessageID: messageID, Kind: media.kind, MIMEType: media.mimeType, FileName: media.fileName,
		Status: message.Info.Chat == types.StatusBroadcastJID && !message.Info.IsFromMe,
	}, MaxReceivedMediaBytes, func(ctx context.Context, file *os.File) error {
		return current.client.DownloadToFile(ctx, media.download, file)
	})
	if err != nil {
		metadata["error"] = "media download failed"
		return event
	}
	metadata["available"] = true
	metadata["size"] = stored.Size
	metadata["savedAt"] = stored.SavedAt
	event.Data["fileSize"] = stored.Size
	return event
}

func incomingMediaFromMessage(message *waE2E.Message) (incomingMedia, bool) {
	if message == nil {
		return incomingMedia{}, false
	}
	switch {
	case message.GetImageMessage() != nil:
		item := message.GetImageMessage()
		return incomingMedia{download: item, kind: "image", mimeType: cleanReceivedMIME(item.GetMimetype(), "image/jpeg"), declared: item.GetFileLength(), caption: item.GetCaption()}, true
	case message.GetVideoMessage() != nil:
		item := message.GetVideoMessage()
		return incomingMedia{download: item, kind: "video", mimeType: cleanReceivedMIME(item.GetMimetype(), "video/mp4"), declared: item.GetFileLength(), caption: item.GetCaption(), duration: item.GetSeconds()}, true
	case message.GetAudioMessage() != nil:
		item := message.GetAudioMessage()
		return incomingMedia{download: item, kind: "audio", mimeType: cleanReceivedMIME(item.GetMimetype(), "audio/ogg"), declared: item.GetFileLength(), duration: item.GetSeconds(), voice: item.GetPTT()}, true
	case message.GetDocumentMessage() != nil:
		item := message.GetDocumentMessage()
		return incomingMedia{download: item, kind: "document", mimeType: cleanReceivedMIME(item.GetMimetype(), "application/octet-stream"), fileName: item.GetFileName(), declared: item.GetFileLength(), caption: item.GetCaption()}, true
	case message.GetStickerMessage() != nil:
		item := message.GetStickerMessage()
		return incomingMedia{download: item, kind: "sticker", mimeType: cleanReceivedMIME(item.GetMimetype(), "image/webp"), declared: item.GetFileLength(), animated: item.GetIsAnimated()}, true
	default:
		return incomingMedia{}, false
	}
}

func addStructuredMessageMetadata(data map[string]any, message *waE2E.Message) {
	if message == nil {
		return
	}
	if item := message.GetLocationMessage(); item != nil {
		data["type"] = "location"
		data["location"] = map[string]any{
			"latitude": item.GetDegreesLatitude(), "longitude": item.GetDegreesLongitude(),
			"name": item.GetName(), "address": item.GetAddress(), "url": item.GetURL(),
			"isLive": item.GetIsLive(), "accuracy": item.GetAccuracyInMeters(),
		}
		return
	}
	if item := message.GetContactMessage(); item != nil {
		data["type"] = "contact"
		data["contact"] = map[string]any{"displayName": item.GetDisplayName(), "vcard": item.GetVcard()}
		return
	}
	if item := message.GetContactsArrayMessage(); item != nil {
		contacts := make([]map[string]string, 0, len(item.GetContacts()))
		for _, contact := range item.GetContacts() {
			contacts = append(contacts, map[string]string{"displayName": contact.GetDisplayName(), "vcard": contact.GetVcard()})
		}
		data["type"] = "contacts"
		data["contacts"] = contacts
	}
}

func (m *Manager) cacheReceivedFile(ctx context.Context, current *session, storageID string, metadata receivedMediaMetadata, maxBytes int64, write func(context.Context, *os.File) error) (receivedMediaMetadata, error) {
	select {
	case m.mediaDownloads <- struct{}{}:
		defer func() { <-m.mediaDownloads }()
	case <-ctx.Done():
		return receivedMediaMetadata{}, ctx.Err()
	}
	contentPath, metadataPath := m.receivedMediaPaths(current.id, storageID)
	if stored, ok := cachedReceivedMedia(contentPath, metadataPath); ok {
		return stored, nil
	}
	directory := filepath.Dir(contentPath)
	current.mu.RLock()
	if current.retired {
		current.mu.RUnlock()
		return receivedMediaMetadata{}, ErrReceivedMediaNotFound
	}
	err := os.MkdirAll(directory, 0o700)
	current.mu.RUnlock()
	if err != nil {
		return receivedMediaMetadata{}, fmt.Errorf("create received media directory: %w", err)
	}
	temporary, err := os.CreateTemp(directory, ".download-*")
	if err != nil {
		return receivedMediaMetadata{}, fmt.Errorf("create received media file: %w", err)
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	defer temporary.Close()
	if err := write(ctx, temporary); err != nil {
		return receivedMediaMetadata{}, fmt.Errorf("download received media: %w", err)
	}
	info, err := temporary.Stat()
	if err != nil {
		return receivedMediaMetadata{}, fmt.Errorf("inspect received media: %w", err)
	}
	if info.Size() > maxBytes {
		return receivedMediaMetadata{}, fmt.Errorf("received media exceeds %d bytes", maxBytes)
	}
	if metadata.Kind == "thumbnail" {
		var header [512]byte
		n, _ := temporary.ReadAt(header[:], 0)
		metadata.MIMEType = http.DetectContentType(header[:n])
		switch metadata.MIMEType {
		case "image/jpeg", "image/png", "image/webp":
			metadata.FileName = "thumbnail-" + strings.TrimPrefix(receivedMediaFileName(metadata.MessageID, "", metadata.MIMEType), "media-")
		default:
			return receivedMediaMetadata{}, errors.New("unsupported thumbnail content type")
		}
	}
	if err := temporary.Close(); err != nil {
		return receivedMediaMetadata{}, err
	}
	metadata.Size = info.Size()
	metadata.SavedAt = time.Now().UTC().Format(time.RFC3339)
	metadataFile, err := os.CreateTemp(directory, ".download-*")
	if err != nil {
		return receivedMediaMetadata{}, err
	}
	defer os.Remove(metadataFile.Name())
	defer metadataFile.Close()
	if err := json.NewEncoder(metadataFile).Encode(metadata); err != nil {
		return receivedMediaMetadata{}, fmt.Errorf("write received media metadata: %w", err)
	}
	if err := metadataFile.Close(); err != nil {
		return receivedMediaMetadata{}, err
	}
	current.mu.Lock()
	defer current.mu.Unlock()
	if current.retired {
		return receivedMediaMetadata{}, ErrReceivedMediaNotFound
	}
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	if stored, ok := cachedReceivedMedia(contentPath, metadataPath); ok {
		return stored, nil
	}
	if err := os.Rename(temporaryName, contentPath); err != nil {
		return receivedMediaMetadata{}, fmt.Errorf("commit received media: %w", err)
	}
	if err := os.Rename(metadataFile.Name(), metadataPath); err != nil {
		_ = os.Remove(contentPath)
		return receivedMediaMetadata{}, fmt.Errorf("commit received media metadata: %w", err)
	}
	return metadata, nil
}

func cachedReceivedMedia(contentPath, metadataPath string) (receivedMediaMetadata, bool) {
	metadata, err := readReceivedMediaMetadata(metadataPath)
	if err != nil {
		return receivedMediaMetadata{}, false
	}
	info, err := os.Stat(contentPath)
	if err != nil || !info.Mode().IsRegular() {
		return receivedMediaMetadata{}, false
	}
	metadata.Size = info.Size()
	return metadata, true
}

func (m *Manager) OpenReceivedMedia(_ context.Context, instanceID, messageID string) (ReceivedMedia, error) {
	return m.openReceivedFile(instanceID, messageID, messageID)
}

func (m *Manager) openReceivedFile(instanceID, storageID, messageID string) (ReceivedMedia, error) {
	if strings.TrimSpace(instanceID) == "" || strings.TrimSpace(messageID) == "" || strings.ContainsRune(messageID, '\x00') {
		return ReceivedMedia{}, ErrReceivedMediaNotFound
	}
	contentPath, metadataPath := m.receivedMediaPaths(instanceID, storageID)
	metadata, err := readReceivedMediaMetadata(metadataPath)
	if err != nil || metadata.MessageID != messageID || metadata.statusExpired(time.Now()) {
		return ReceivedMedia{}, ErrReceivedMediaNotFound
	}
	file, err := os.Open(contentPath)
	if errors.Is(err, os.ErrNotExist) {
		return ReceivedMedia{}, ErrReceivedMediaNotFound
	}
	if err != nil {
		return ReceivedMedia{}, fmt.Errorf("open received media: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return ReceivedMedia{}, fmt.Errorf("inspect received media: %w", err)
	}
	savedAt, _ := time.Parse(time.RFC3339, metadata.SavedAt)
	return ReceivedMedia{File: file, Kind: metadata.Kind, MIMEType: metadata.MIMEType, FileName: metadata.FileName, Size: info.Size(), SavedAt: savedAt}, nil
}

func (metadata receivedMediaMetadata) statusExpired(now time.Time) bool {
	if !metadata.Status {
		return false
	}
	savedAt, err := time.Parse(time.RFC3339, metadata.SavedAt)
	return err == nil && !now.Before(savedAt.Add(24*time.Hour))
}

func (m *Manager) PruneReceivedMedia(now time.Time) (int, error) {
	before := now.Add(-30 * 24 * time.Hour)
	root := filepath.Join(m.dataDirectory, "received-media")
	removed := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if errors.Is(walkErr, os.ErrNotExist) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasSuffix(entry.Name(), ".json") {
			m.mediaMu.Lock()
			defer m.mediaMu.Unlock()
			metadata, err := readReceivedMediaMetadata(path)
			if err != nil {
				return nil
			}
			savedAt, err := time.Parse(time.RFC3339, metadata.SavedAt)
			if err != nil || (!savedAt.Before(before) && !metadata.statusExpired(now)) {
				return nil
			}
			if err := os.Remove(strings.TrimSuffix(path, ".json") + ".bin"); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			removed++
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".download-") || strings.HasSuffix(entry.Name(), ".tmp") {
			info, err := entry.Info()
			if err == nil && info.ModTime().Before(before) {
				_ = os.Remove(path)
			}
		}
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return removed, fmt.Errorf("prune received media: %w", err)
	}
	return removed, nil
}

func readReceivedMediaMetadata(path string) (receivedMediaMetadata, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return receivedMediaMetadata{}, err
	}
	var metadata receivedMediaMetadata
	if err := json.Unmarshal(raw, &metadata); err != nil {
		return receivedMediaMetadata{}, err
	}
	return metadata, nil
}

func (m *Manager) receivedMediaPaths(instanceID, messageID string) (string, string) {
	instanceHash := sha256.Sum256([]byte(instanceID))
	messageHash := sha256.Sum256([]byte(instanceID + "\x00" + messageID))
	directory := filepath.Join(m.dataDirectory, "received-media", hex.EncodeToString(instanceHash[:16]))
	base := filepath.Join(directory, hex.EncodeToString(messageHash[:]))
	return base + ".bin", base + ".json"
}

func cleanReceivedMIME(value, fallback string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	if parsed, _, err := mime.ParseMediaType(value); err == nil {
		return parsed
	}
	return fallback
}

func receivedMediaFileName(messageID, value, mimeType string) string {
	if value = safeFileName(value); value != "" {
		return value
	}
	extension := ""
	if extensions, _ := mime.ExtensionsByType(mimeType); len(extensions) > 0 {
		extension = extensions[0]
	}
	return "media-" + safeIdentifier(messageID) + extension
}

func safeIdentifier(value string) string {
	var builder strings.Builder
	for _, character := range value {
		if character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9' || character == '-' || character == '_' {
			builder.WriteRune(character)
		}
	}
	if builder.Len() == 0 {
		return "message"
	}
	return builder.String()
}
