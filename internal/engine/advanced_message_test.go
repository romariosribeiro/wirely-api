package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/types"
)

func TestOutgoingTextWithURLButton(t *testing.T) {
	chat := types.NewJID("5511999999999", types.DefaultUserServer)
	button := &URLButton{Label: "Ver pedido", URL: "https://example.org/pedido?q=1&open=true"}
	message, extra, err := outgoingTextMessage("Seu pedido está pronto", chat, MessageOptions{Button: button, ReplyTo: &ReplyOptions{MessageID: "ABC"}})
	if err != nil {
		t.Fatal(err)
	}
	interactive := message.GetInteractiveMessage()
	buttons := interactive.GetNativeFlowMessage().GetButtons()
	if len(buttons) != 1 || buttons[0].GetName() != "cta_url" || messageText(message) != "Seu pedido está pronto" || interactive.GetContextInfo().GetStanzaID() != "ABC" {
		t.Fatalf("unexpected interactive message: %v", message)
	}
	var parameters map[string]string
	if err := json.Unmarshal([]byte(buttons[0].GetButtonParamsJSON()), &parameters); err != nil || parameters["display_text"] != button.Label || parameters["url"] != button.URL {
		t.Fatalf("unexpected CTA parameters: %#v %v", parameters, err)
	}
	if len(extra) != 1 || extra[0].AdditionalNodes == nil || (*extra[0].AdditionalNodes)[0].Tag != "biz" {
		t.Fatalf("expected interactive send metadata: %#v", extra)
	}
	for _, options := range []MessageOptions{
		{Button: button, LinkPreview: true},
		{Button: &URLButton{URL: button.URL}},
		{Button: &URLButton{Label: button.Label, URL: "javascript:alert(1)"}},
		{Button: &URLButton{Label: button.Label, URL: "https://user@example.org"}},
	} {
		if _, _, err := outgoingTextMessage("Pedido", chat, options); err == nil {
			t.Fatalf("expected validation failure for %#v", options)
		}
	}
}

func TestAdvancedTextContext(t *testing.T) {
	chat := types.NewJID("120363000000000000", types.GroupServer)
	message, err := textMessage("Veja https://example.com", chat, MessageOptions{
		ReplyTo:  &ReplyOptions{MessageID: "ABC", Participant: "5511999999999", Text: "original"},
		Mentions: []string{"5511888888888", "5511888888888"}, Forwarded: true, LinkPreview: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	extended := message.GetExtendedTextMessage()
	contextInfo := extended.GetContextInfo()
	if extended.GetMatchedText() != "https://example.com" || contextInfo.GetStanzaID() != "ABC" || !contextInfo.GetIsForwarded() || len(contextInfo.GetMentionedJID()) != 1 {
		t.Fatalf("unexpected advanced context: %#v", extended)
	}
}

func TestAdvancedTextValidation(t *testing.T) {
	private := types.NewJID("5511999999999", types.DefaultUserServer)
	group := types.NewJID("120363000000000000", types.GroupServer)
	tests := []struct {
		name    string
		chat    types.JID
		options MessageOptions
		want    string
	}{
		{"missing group participant", group, MessageOptions{ReplyTo: &ReplyOptions{MessageID: "ABC"}}, "participant"},
		{"participant in private", private, MessageOptions{ReplyTo: &ReplyOptions{MessageID: "ABC", Participant: "5511888888888"}}, "only supported"},
		{"preview without url", private, MessageOptions{LinkPreview: true}, "requires"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := textMessage("hello", test.chat, test.options)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestViewOnceValidation(t *testing.T) {
	for _, kind := range []MediaKind{MediaAudio, MediaDocument, MediaSticker} {
		payload := MediaPayload{Kind: kind, Data: []byte("x"), MIMEType: "application/octet-stream", FileName: "file.bin", ViewOnce: true}
		if kind == MediaAudio {
			payload.MIMEType = "audio/ogg"
		}
		if kind == MediaSticker {
			payload.MIMEType = "image/webp"
			payload.FileName = ""
		}
		if err := ValidateMedia(&payload); err == nil || !strings.Contains(err.Error(), "viewOnce") {
			t.Fatalf("%s: got %v", kind, err)
		}
	}
}

func TestLiveLocationValidation(t *testing.T) {
	if err := ValidateLiveLocation(&LiveLocationPayload{Latitude: -23.5, Longitude: -46.6, Bearing: 359}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLiveLocation(&LiveLocationPayload{Latitude: 91, Longitude: 0}); err == nil {
		t.Fatal("expected invalid latitude")
	}
	if err := ValidateLiveLocation(&LiveLocationPayload{Latitude: 0, Longitude: 0, Bearing: 360}); err == nil {
		t.Fatal("expected invalid bearing")
	}
}
