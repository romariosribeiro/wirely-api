package engine

import (
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

func callParticipant(jid types.JID) types.JID {
	if jid.User == "" {
		return types.EmptyJID
	}
	switch jid.Server {
	case types.HostedServer:
		return types.NewJID(jid.User, types.DefaultUserServer)
	case types.HostedLIDServer:
		return types.NewJID(jid.User, types.HiddenUserServer)
	case types.DefaultUserServer, types.HiddenUserServer:
		return types.NewJID(jid.User, jid.Server)
	default:
		return types.EmptyJID
	}
}

func callIncoming(meta types.BasicCallMeta, ownPN, ownLID types.JID) (incoming bool, known bool) {
	for _, creator := range []types.JID{meta.CallCreator, meta.CallCreatorAlt} {
		creator = callParticipant(creator)
		if creator.IsEmpty() {
			continue
		}
		for _, local := range []types.JID{callParticipant(ownPN), callParticipant(ownLID)} {
			if creator == local {
				return false, true
			}
			known = known || creator.Server == local.Server
		}
	}
	return known, known
}

func callSignalMedia(node *waBinary.Node) string {
	if node == nil {
		return ""
	}
	if media, _ := node.Attrs["media"].(string); media == "audio" || media == "video" {
		return media
	}
	if node.Tag != "offer" && node.Tag != "accept" {
		return ""
	}
	if _, found := node.GetOptionalChildByTag("video"); found {
		return "video"
	}
	if _, found := node.GetOptionalChildByTag("audio"); found {
		return "audio"
	}
	return ""
}
