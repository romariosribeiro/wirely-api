package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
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

func TestIncomingMediaMetadata(t *testing.T) {
	message := &waE2E.Message{AudioMessage: &waE2E.AudioMessage{
		Mimetype: proto.String("audio/ogg; codecs=opus"), FileLength: proto.Uint64(2048),
		Seconds: proto.Uint32(9), PTT: proto.Bool(true),
	}}
	media, ok := incomingMediaFromMessage(message)
	if !ok || media.kind != "audio" || media.mimeType != "audio/ogg" || media.declared != 2048 || media.duration != 9 || !media.voice {
		t.Fatalf("unexpected audio metadata: %#v", media)
	}

	document, ok := incomingMediaFromMessage(&waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{
		Mimetype: proto.String("application/pdf"), FileName: proto.String("../invoice.pdf"),
		FileLength: proto.Uint64(42), Caption: proto.String("Fatura"),
	}})
	if !ok || receivedMediaFileName("MSG-1", document.fileName, document.mimeType) != "invoice.pdf" || document.caption != "Fatura" {
		t.Fatalf("unexpected document metadata: %#v", document)
	}
}

func TestIncomingAudioStickerUsesExistingMediaFields(t *testing.T) {
	message := (&events.Message{
		Info: types.MessageInfo{ID: "audio-sticker"},
		RawMessage: &waE2E.Message{AudioStickerMessage: &waE2E.FutureProofMessage{
			Message: &waE2E.Message{AudioMessage: &waE2E.AudioMessage{
				Mimetype:   proto.String("audio/ogg; codecs=opus"),
				FileLength: proto.Uint64(MaxReceivedMediaBytes + 1),
				Seconds:    proto.Uint32(3),
			}},
		}},
	}).UnwrapRaw()
	manager := &Manager{}
	event := manager.prepareIncomingMessage(&session{id: "instance-1"}, message)
	media, ok := event.Data["media"].(map[string]any)
	if !ok || event.Data["type"] != "audio" || media["mimetype"] != "audio/ogg" || media["duration"] != uint32(3) || media["downloadUrl"] != "/api/messages/audio-sticker/media" {
		t.Fatalf("unexpected audio sticker data: %#v", event.Data)
	}
}

func TestStructuredIncomingMessageMetadata(t *testing.T) {
	data := map[string]any{}
	addStructuredMessageMetadata(data, &waE2E.Message{LocationMessage: &waE2E.LocationMessage{
		DegreesLatitude: proto.Float64(-23.5505), DegreesLongitude: proto.Float64(-46.6333),
		Name: proto.String("Praça da Sé"), Address: proto.String("São Paulo"),
	}})
	location, ok := data["location"].(map[string]any)
	if !ok || data["type"] != "location" || location["name"] != "Praça da Sé" {
		t.Fatalf("unexpected location metadata: %#v", data)
	}

	data = map[string]any{}
	addStructuredMessageMetadata(data, &waE2E.Message{ContactMessage: &waE2E.ContactMessage{
		DisplayName: proto.String("Maria"), Vcard: proto.String("BEGIN:VCARD"),
	}})
	contact, ok := data["contact"].(map[string]any)
	if !ok || data["type"] != "contact" || contact["displayName"] != "Maria" {
		t.Fatalf("unexpected contact metadata: %#v", data)
	}
}

func TestOpenReceivedMediaIsScopedByInstance(t *testing.T) {
	manager := &Manager{dataDirectory: t.TempDir()}
	contentPath, metadataPath := manager.receivedMediaPaths("instance-a", "message-1")
	if err := os.MkdirAll(filepath.Dir(contentPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(contentPath, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	metadata := []byte(`{"messageId":"message-1","type":"image","mimetype":"image/png","fileName":"photo.png","size":5,"savedAt":"2026-09-17T12:00:00Z"}`)
	if err := os.WriteFile(metadataPath, metadata, 0o600); err != nil {
		t.Fatal(err)
	}

	opened, err := manager.OpenReceivedMedia(context.Background(), "instance-a", "message-1")
	if err != nil {
		t.Fatal(err)
	}
	defer opened.File.Close()
	if opened.Size != 5 || opened.FileName != "photo.png" || opened.SavedAt.IsZero() {
		t.Fatalf("unexpected received media: %#v", opened)
	}
	if _, err := manager.OpenReceivedMedia(context.Background(), "instance-b", "message-1"); !errors.Is(err, ErrReceivedMediaNotFound) {
		t.Fatalf("media escaped instance scope: %v", err)
	}
	if strings.Contains(contentPath, "instance-a") || strings.Contains(contentPath, "message-1") {
		t.Fatalf("raw identifiers leaked into storage path: %s", contentPath)
	}
}

func TestReceivedThumbnailUsesSeparateStorage(t *testing.T) {
	manager := &Manager{dataDirectory: t.TempDir(), mediaDownloads: make(chan struct{}, 1)}
	current := &session{id: "instance-a"}
	message := &events.Message{
		Info: types.MessageInfo{ID: "MSG-1"},
		Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String("https://example.org"), JPEGThumbnail: []byte{0xff, 0xd8, 0xff, 0xdb},
		}},
	}
	event := manager.prepareIncomingMessage(current, message)
	thumbnail, ok := event.Data["thumbnail"].(map[string]any)
	if !ok || thumbnail["downloadUrl"] != "/api/messages/MSG-1/thumbnail" {
		t.Fatalf("unexpected event data: %#v", event.Data)
	}
	media, err := manager.OpenMessageThumbnail(context.Background(), current.id, "MSG-1")
	if err != nil {
		t.Fatal(err)
	}
	defer media.File.Close()
	if media.MIMEType != "image/jpeg" || media.Size != 4 {
		t.Fatalf("unexpected thumbnail metadata: %#v", media)
	}
	if _, err := manager.OpenReceivedMedia(context.Background(), current.id, "MSG-1"); !errors.Is(err, ErrReceivedMediaNotFound) {
		t.Fatalf("original media should not resolve to thumbnail: %v", err)
	}
	if _, err := manager.OpenMessageThumbnail(context.Background(), "instance-b", "MSG-1"); !errors.Is(err, ErrReceivedMediaNotFound) {
		t.Fatalf("thumbnail escaped instance scope: %v", err)
	}
	message.IsViewOnce = true
	if event := manager.prepareIncomingMessage(current, message); event.Data["thumbnail"] != nil {
		t.Fatal("view-once event should not publish a thumbnail")
	}
}

func TestGroupHistoryBundleIsScopedByInstanceAndGroup(t *testing.T) {
	manager := &Manager{dataDirectory: t.TempDir(), mediaDownloads: make(chan struct{}, 1)}
	ownJID := types.NewJID("5511999999999", types.DefaultUserServer)
	ownLID := types.NewJID("123456", types.HiddenUserServer)
	current := &session{id: "instance-a", client: whatsmeow.NewClient(&store.Device{ID: &ownJID, LID: ownLID}, nil)}
	ctx := context.Background()
	const group = "123@g.us"
	_, err := manager.cacheReceivedFile(ctx, current, groupHistoryStorageID(group, "MSG-1"), receivedMediaMetadata{
		MessageID: "MSG-1", Kind: "group-history", MIMEType: "application/octet-stream", FileName: "history.zlib",
	}, MaxReceivedMediaBytes, func(_ context.Context, file *os.File) error {
		_, err := file.WriteString("bundle")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	media, err := manager.OpenGroupHistoryBundle(ctx, current.id, group, "MSG-1")
	if err != nil {
		t.Fatal(err)
	}
	defer media.File.Close()
	if media.Kind != "group-history" || media.Size != 6 {
		t.Fatalf("unexpected group history bundle: %#v", media)
	}
	for _, scope := range [][2]string{{current.id, "456@g.us"}, {"instance-b", group}, {current.id, "123@s.whatsapp.net"}} {
		if _, err := manager.OpenGroupHistoryBundle(ctx, scope[0], scope[1], "MSG-1"); !errors.Is(err, ErrReceivedMediaNotFound) {
			t.Fatalf("bundle escaped requested scope %v: %v", scope, err)
		}
	}
	received := make(chan Event, 2)
	manager.SetEventHandler(func(event Event) { received <- event })
	info := types.MessageInfo{ID: "MSG-1", MessageSource: types.MessageSource{Chat: types.NewJID("123", types.GroupServer), IsGroup: true}}
	bundle := &waE2E.MessageHistoryBundle{MessageHistoryMetadata: &waE2E.MessageHistoryMetadata{
		HistoryReceivers: []string{"654321@lid"}, MessageCount: proto.Int64(3),
	}}
	manager.handleGroupHistoryBundle(current, info, bundle)
	bundle.MessageHistoryMetadata.HistoryReceivers = []string{"123456:3@lid"}
	manager.handleGroupHistoryBundle(current, info, bundle)
	select {
	case event := <-received:
		if event.Event != "history.sync" || event.Data["available"] != true || event.Data["downloadUrl"] != "/api/groups/123@g.us/history/MSG-1" {
			t.Fatalf("unexpected history event: %#v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("history event was not emitted for the intended account")
	}
}

func TestPruneReceivedMedia(t *testing.T) {
	manager := &Manager{dataDirectory: t.TempDir()}
	writeStoredMedia := func(messageID string, savedAt time.Time) (string, string) {
		t.Helper()
		contentPath, metadataPath := manager.receivedMediaPaths("instance-a", messageID)
		if err := os.MkdirAll(filepath.Dir(contentPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(contentPath, []byte(messageID), 0o600); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(receivedMediaMetadata{MessageID: messageID, Kind: "image", MIMEType: "image/png",
			FileName: messageID + ".png", Size: int64(len(messageID)), SavedAt: savedAt.UTC().Format(time.RFC3339)})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(metadataPath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		return contentPath, metadataPath
	}
	now := time.Now().UTC()
	oldContent, oldMetadata := writeStoredMedia("old-message", now.Add(-31*24*time.Hour))
	newContent, newMetadata := writeStoredMedia("new-message", now.Add(-29*24*time.Hour))

	removed, err := manager.PruneReceivedMedia(now)
	if err != nil || removed != 1 {
		t.Fatalf("unexpected prune result: %d %v", removed, err)
	}
	for _, path := range []string{oldContent, oldMetadata} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("old media was not removed: %s", path)
		}
	}
	for _, path := range []string{newContent, newMetadata} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("recent media was removed: %s: %v", path, err)
		}
	}
}

func TestStatusMediaExpiresAndIsPrunedWhileRunning(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	instance, err := db.CreateInstance(t.Context(), "Status test")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"legacy", "shared"} {
		_, err := db.SaveActivityEvent(t.Context(), "status-"+id, instance.ID, "status.received",
			time.Now().Format(time.RFC3339), map[string]any{"id": id, "chat": "status@broadcast"})
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.SaveActivityEvent(t.Context(), "chat-shared", instance.ID, "message.received",
		time.Now().Format(time.RFC3339), map[string]any{"id": "shared", "chat": "123@lid"})
	if err != nil {
		t.Fatal(err)
	}
	manager := &Manager{store: db, dataDirectory: dir, mediaDownloads: make(chan struct{}, 1)}
	current := &session{id: instance.ID}
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		for _, id := range []string{"legacy", "shared", "chat"} {
			_, err := manager.cacheReceivedFile(ctx, current, id, receivedMediaMetadata{
				MessageID: id, Kind: "image", MIMEType: "image/jpeg",
			}, 1024, func(_ context.Context, file *os.File) error {
				_, err := file.WriteString("image")
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(25 * time.Hour)
		manager.StartMediaCleanup(ctx)
		synctest.Wait()
		if _, err := manager.OpenReceivedMedia(ctx, instance.ID, "legacy"); !errors.Is(err, ErrReceivedMediaNotFound) {
			t.Fatalf("legacy status still available: %v", err)
		}
		time.Sleep(5 * time.Minute)
		msg := &events.Message{
			Info: types.MessageInfo{ID: "new", MessageSource: types.MessageSource{Chat: types.StatusBroadcastJID}},
			Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				JPEGThumbnail: []byte{0xff, 0xd8, 0xff, 0xdb},
			}},
		}
		event := manager.prepareIncomingMessage(current, msg)
		if event.Data["thumbnail"] == nil {
			t.Fatal("missing status thumbnail")
		}
		time.Sleep(24*time.Hour - time.Second)
		thumbnail, err := manager.OpenMessageThumbnail(ctx, instance.ID, "new")
		if err != nil {
			t.Fatal(err)
		}
		thumbnail.File.Close()
		time.Sleep(time.Second)
		if _, err := manager.OpenMessageThumbnail(ctx, instance.ID, "new"); !errors.Is(err, ErrReceivedMediaNotFound) {
			t.Fatalf("expired status thumbnail still available: %v", err)
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		for _, key := range []string{"legacy", thumbnailStorageID("new")} {
			content, metadata := manager.receivedMediaPaths(instance.ID, key)
			for _, path := range []string{content, metadata} {
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("expired file still on disk: %s", path)
				}
			}
		}
		for _, id := range []string{"shared", "chat"} {
			media, err := manager.OpenReceivedMedia(ctx, instance.ID, id)
			if err != nil {
				t.Fatal(err)
			}
			media.File.Close()
		}
	})
}
