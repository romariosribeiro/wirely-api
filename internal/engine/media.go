package engine

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"mime"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

type MediaKind string

const (
	MediaImage    MediaKind = "image"
	MediaVideo    MediaKind = "video"
	MediaAudio    MediaKind = "audio"
	MediaDocument MediaKind = "document"
	MediaSticker  MediaKind = "sticker"
	MaxMediaBytes           = 32 << 20
	oggOpusMIME             = "audio/ogg; codecs=opus"
)

type MediaPayload struct {
	Kind            MediaKind
	Data            []byte
	MIMEType        string
	FileName        string
	Caption         string
	Voice           bool
	DurationSeconds uint32
	ViewOnce        bool
	Options         MessageOptions
}

func (m *Manager) SendMedia(ctx context.Context, id, recipient string, media MediaPayload) (SentMessage, error) {
	current, err := m.get(id)
	if err != nil {
		return SentMessage{}, err
	}
	if !current.client.IsConnected() || !current.client.IsLoggedIn() {
		return SentMessage{}, ErrNotConnected
	}
	if err := ValidateMedia(&media); err != nil {
		return SentMessage{}, err
	}
	jid, display, err := resolveMessageRecipient(ctx, current.client, recipient)
	if err != nil {
		return SentMessage{}, err
	}

	uploadType := whatsmeow.MediaDocument
	switch media.Kind {
	case MediaImage, MediaSticker:
		uploadType = whatsmeow.MediaImage
	case MediaVideo:
		uploadType = whatsmeow.MediaVideo
	case MediaAudio:
		uploadType = whatsmeow.MediaAudio
	}
	upload, err := current.client.Upload(ctx, media.Data, uploadType)
	if err != nil {
		return SentMessage{}, fmt.Errorf("upload WhatsApp media: %w", err)
	}
	message := uploadedMessage(media, upload)
	if err := applyMessageOptions(message, jid, media.Options); err != nil {
		return SentMessage{}, err
	}
	if media.ViewOnce {
		message = &waE2E.Message{ViewOnceMessageV2: &waE2E.FutureProofMessage{Message: message}}
	}
	response, err := current.client.SendMessage(ctx, jid, message)
	if err != nil {
		return SentMessage{}, fmt.Errorf("send WhatsApp %s: %w", media.Kind, err)
	}
	timestamp := response.Timestamp.UTC()
	if timestamp.IsZero() {
		timestamp = time.Now().UTC()
	}
	data := map[string]any{
		"id": string(response.ID), "chat": jid.String(), "fromMe": true, "isGroup": jid.Server == types.GroupServer,
		"type": string(media.Kind), "text": media.Caption, "mimetype": media.MIMEType,
		"fileName": media.FileName, "fileSize": len(media.Data),
	}
	if audio := message.GetAudioMessage(); audio != nil {
		data["mimetype"] = audio.GetMimetype()
		if audio.Seconds != nil {
			data["duration"] = audio.GetSeconds()
		}
	}
	m.emit(newEvent("message.sent", id, timestamp, data))
	return SentMessage{ID: string(response.ID), Recipient: display, Timestamp: timestamp.Format(time.RFC3339), Type: string(media.Kind)}, nil
}

func ValidateMedia(media *MediaPayload) error {
	if media.DurationSeconds > 0 && media.Kind != MediaAudio {
		return errors.New("duration is only supported for audio")
	}
	if len(media.Data) == 0 {
		return errors.New("file is required")
	}
	if len(media.Data) > MaxMediaBytes {
		return fmt.Errorf("file must have at most %d MB", MaxMediaBytes>>20)
	}
	media.MIMEType = strings.ToLower(strings.TrimSpace(strings.Split(media.MIMEType, ";")[0]))
	if _, _, err := mime.ParseMediaType(media.MIMEType); err != nil {
		return errors.New("invalid file MIME type")
	}
	switch media.Kind {
	case MediaImage:
		if !strings.HasPrefix(media.MIMEType, "image/") {
			return errors.New("image endpoint requires an image file")
		}
	case MediaVideo:
		if !strings.HasPrefix(media.MIMEType, "video/") {
			return errors.New("video type requires a video file")
		}
	case MediaAudio:
		if media.ViewOnce {
			return errors.New("viewOnce is only supported for image or video")
		}
		if !strings.HasPrefix(media.MIMEType, "audio/") && !isOggAudio(media.MIMEType) {
			return errors.New("audio endpoint requires an audio file")
		}
		if media.Voice {
			if _, opus := oggOpusInfo(media.Data); !isOggAudio(media.MIMEType) || !opus {
				return errors.New("voice messages require an OGG/Opus audio file")
			}
		}
	case MediaDocument:
		if media.ViewOnce {
			return errors.New("viewOnce is only supported for image or video")
		}
	case MediaSticker:
		if media.ViewOnce {
			return errors.New("viewOnce is only supported for image or video")
		}
		if media.MIMEType != "image/webp" {
			return errors.New("sticker type requires a WebP file")
		}
	default:
		return errors.New("unsupported media type")
	}
	media.Caption = strings.TrimSpace(media.Caption)
	if media.Kind == MediaSticker && media.Caption != "" {
		return errors.New("sticker type does not support captions")
	}
	if len([]rune(media.Caption)) > 1024 {
		return errors.New("caption must have at most 1024 characters")
	}
	media.FileName = safeFileName(media.FileName)
	if media.Kind == MediaDocument && media.FileName == "" {
		return errors.New("document file name is required")
	}
	return nil
}

func safeFileName(value string) string {
	value = filepath.Base(strings.TrimSpace(value))
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, value)
	runes := []rune(value)
	if len(runes) > 180 {
		value = string(runes[:180])
	}
	if value == "." {
		return ""
	}
	return value
}

func uploadedMessage(media MediaPayload, upload whatsmeow.UploadResponse) *waE2E.Message {
	switch media.Kind {
	case MediaImage:
		return &waE2E.Message{ImageMessage: &waE2E.ImageMessage{URL: proto.String(upload.URL), DirectPath: proto.String(upload.DirectPath), MediaKey: upload.MediaKey, FileEncSHA256: upload.FileEncSHA256, FileSHA256: upload.FileSHA256, FileLength: proto.Uint64(upload.FileLength), Mimetype: proto.String(media.MIMEType), Caption: proto.String(media.Caption)}}
	case MediaVideo:
		return &waE2E.Message{VideoMessage: &waE2E.VideoMessage{URL: proto.String(upload.URL), DirectPath: proto.String(upload.DirectPath), MediaKey: upload.MediaKey, FileEncSHA256: upload.FileEncSHA256, FileSHA256: upload.FileSHA256, FileLength: proto.Uint64(upload.FileLength), Mimetype: proto.String(media.MIMEType), Caption: proto.String(media.Caption), StreamingSidecar: upload.StreamingSidecar}}
	case MediaAudio:
		audio := &waE2E.AudioMessage{
			URL: proto.String(upload.URL), DirectPath: proto.String(upload.DirectPath),
			MediaKey: upload.MediaKey, FileEncSHA256: upload.FileEncSHA256, FileSHA256: upload.FileSHA256,
			FileLength: proto.Uint64(upload.FileLength), Mimetype: proto.String(media.MIMEType), PTT: proto.Bool(media.Voice),
		}
		duration := media.DurationSeconds
		if isOggAudio(media.MIMEType) {
			audio.Mimetype = proto.String("audio/ogg")
			if seconds, opus := oggOpusInfo(media.Data); opus {
				audio.Mimetype = proto.String(oggOpusMIME)
				if duration == 0 {
					duration = seconds
				}
			}
		}
		if duration > 0 {
			audio.Seconds = proto.Uint32(duration)
		}
		return &waE2E.Message{AudioMessage: audio}
	case MediaSticker:
		return &waE2E.Message{StickerMessage: &waE2E.StickerMessage{URL: proto.String(upload.URL), DirectPath: proto.String(upload.DirectPath), MediaKey: upload.MediaKey, FileEncSHA256: upload.FileEncSHA256, FileSHA256: upload.FileSHA256, FileLength: proto.Uint64(upload.FileLength), Mimetype: proto.String(media.MIMEType)}}
	default:
		return &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{URL: proto.String(upload.URL), DirectPath: proto.String(upload.DirectPath), MediaKey: upload.MediaKey, FileEncSHA256: upload.FileEncSHA256, FileSHA256: upload.FileSHA256, FileLength: proto.Uint64(upload.FileLength), Mimetype: proto.String(media.MIMEType), FileName: proto.String(media.FileName), Title: proto.String(media.FileName), Caption: proto.String(media.Caption)}}
	}
}

func isOggAudio(mimeType string) bool {
	return mimeType == "audio/ogg" || mimeType == "application/ogg"
}

// Ogg Opus granule positions count decoded samples at 48 kHz, including the pre-skip.
// A recognized Opus stream can still have an unknown duration when its end page is absent.
func oggOpusInfo(data []byte) (seconds uint32, opus bool) {
	const pageHeader = 27
	const samplesPerSecond = 48000
	var preSkip uint64
	var stream uint32
	for first := true; len(data) >= pageHeader; first = false {
		payloadStart := pageHeader + int(data[26])
		if string(data[:4]) != "OggS" || data[4] != 0 || payloadStart > len(data) {
			return 0, opus
		}
		pageEnd := payloadStart
		for _, segment := range data[pageHeader:payloadStart] {
			pageEnd += int(segment)
		}
		if pageEnd > len(data) {
			return 0, opus
		}
		serial := binary.LittleEndian.Uint32(data[14:18])
		if first {
			payload := data[payloadStart:pageEnd]
			if data[5]&2 == 0 || data[26] == 0 || data[27] < 19 || len(payload) < 19 || string(payload[:8]) != "OpusHead" {
				return 0, false
			}
			opus = true
			preSkip = uint64(binary.LittleEndian.Uint16(payload[10:12]))
			stream = serial
		}
		if serial == stream && data[5]&4 != 0 {
			end := binary.LittleEndian.Uint64(data[6:14])
			if end <= preSkip || end-preSkip > uint64(math.MaxUint32)*samplesPerSecond {
				return 0, opus
			}
			return uint32(max(1, (end-preSkip)/samplesPerSecond)), opus
		}
		data = data[pageEnd:]
	}
	return 0, opus
}
