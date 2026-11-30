package engine

import (
	"testing"

	"go.mau.fi/whatsmeow"
	"google.golang.org/protobuf/proto"
)

func TestUploadedAudioDurationOnlyChangesSeconds(t *testing.T) {
	for _, voice := range []bool{false, true} {
		media := MediaPayload{Kind: MediaAudio, MIMEType: "audio/ogg", Voice: voice}
		upload := whatsmeow.UploadResponse{URL: "https://example.test/audio", FileLength: 286253}
		want := uploadedMessage(media, upload)
		want.GetAudioMessage().Seconds = proto.Uint32(30)
		media.DurationSeconds = 30
		if got := uploadedMessage(media, upload); !proto.Equal(got, want) {
			t.Fatalf("duration changed other audio fields (voice=%v): %v", voice, got)
		}
	}
}
