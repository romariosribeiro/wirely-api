package engine

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

type URLButton struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

func (button URLButton) build(message string, contextInfo *waE2E.ContextInfo) (*waE2E.Message, whatsmeow.SendRequestExtra, error) {
	label := strings.TrimSpace(button.Label)
	if label == "" || utf8.RuneCountInString(label) > 20 || strings.ContainsFunc(label, unicode.IsControl) {
		return nil, whatsmeow.SendRequestExtra{}, errors.New("button.label must contain 1 to 20 characters without control characters")
	}
	address := strings.TrimSpace(button.URL)
	parsed, err := url.Parse(address)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" ||
		parsed.User != nil || len(address) > 2048 || strings.ContainsFunc(address, unicode.IsSpace) {
		return nil, whatsmeow.SendRequestExtra{}, errors.New("button.url must be an absolute HTTP or HTTPS URL without credentials, up to 2048 bytes")
	}
	parameters, err := json.Marshal(map[string]string{
		"display_text": label, "url": address, "merchant_url": address,
	})
	if err != nil {
		return nil, whatsmeow.SendRequestExtra{}, err
	}
	content := &waE2E.Message{InteractiveMessage: &waE2E.InteractiveMessage{
		Body:        &waE2E.InteractiveMessage_Body{Text: proto.String(message)},
		ContextInfo: contextInfo,
		InteractiveMessage: &waE2E.InteractiveMessage_NativeFlowMessage_{
			NativeFlowMessage: &waE2E.InteractiveMessage_NativeFlowMessage{
				Buttons: []*waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton{{
					Name: proto.String("cta_url"), ButtonParamsJSON: proto.String(string(parameters)),
				}},
				MessageVersion: proto.Int32(3),
			},
		},
	}}
	nodes := []waBinary.Node{{Tag: "biz", Content: []waBinary.Node{{
		Tag:   "interactive",
		Attrs: waBinary.Attrs{"type": "native_flow", "v": "1"},
		Content: []waBinary.Node{{
			Tag:   "native_flow",
			Attrs: waBinary.Attrs{"v": "9", "name": "mixed"},
		}},
	}}}}
	return content, whatsmeow.SendRequestExtra{AdditionalNodes: &nodes}, nil
}
