package engine

import (
	"context"
	"testing"

	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

type testUserContacts struct {
	store.NoopStore
	contacts map[types.JID]types.ContactInfo
	lid      types.JID
}

func (s *testUserContacts) GetContact(_ context.Context, jid types.JID) (types.ContactInfo, error) {
	return s.contacts[jid], nil
}

func (s *testUserContacts) GetLIDForPN(context.Context, types.JID) (types.JID, error) {
	return s.lid, nil
}

func TestSynchronizedUserContact(t *testing.T) {
	phone := types.NewJID("5511999999999", types.DefaultUserServer)
	lid := types.NewJID("1234", types.HiddenUserServer)
	for _, test := range []struct {
		name                   string
		phoneInfo, lidInfo     types.ContactInfo
		responseLID, storedLID types.JID
		wantSaved              bool
		wantName               string
	}{
		{name: "absent"},
		{name: "profile names only", phoneInfo: types.ContactInfo{Found: true, PushName: "Profile", BusinessName: "Business"}},
		{name: "empty address-book name", phoneInfo: types.ContactInfo{Found: true, FullName: "  "}},
		{name: "saved under phone", phoneInfo: types.ContactInfo{Found: true, FullName: "Maria"}, wantSaved: true, wantName: "Maria"},
		{name: "saved under current LID", responseLID: lid, lidInfo: types.ContactInfo{Found: true, FirstName: "Maria"}, wantSaved: true, wantName: "Maria"},
		{name: "saved under stored LID", storedLID: lid, lidInfo: types.ContactInfo{Found: true, FullName: "Maria"}, wantSaved: true, wantName: "Maria"},
	} {
		t.Run(test.name, func(t *testing.T) {
			contacts := &testUserContacts{contacts: map[types.JID]types.ContactInfo{phone: test.phoneInfo, lid: test.lidInfo}, lid: test.storedLID}
			device := &store.Device{Contacts: contacts, LIDs: contacts}
			contact, err := synchronizedUserContact(context.Background(), device, phone, test.responseLID)
			if err != nil || hasSavedContactName(contact) != test.wantSaved || firstNotEmpty(contact.FullName, contact.FirstName) != test.wantName {
				t.Fatalf("unexpected contact %+v, error %v", contact, err)
			}
		})
	}
}

func TestMapBlockedUsersNormalizesAndSorts(t *testing.T) {
	users := mapBlockedUsers(&types.Blocklist{Items: []types.BlocklistItem{
		{LID: types.JID{User: "5511999999999", Server: types.DefaultUserServer, Device: 1}, Active: true},
		{LID: types.NewJID("5511888888888", types.DefaultUserServer), Active: true},
	}})
	if len(users) != 2 || users[0].Phone != "5511888888888" || users[1].JID != "5511999999999@s.whatsapp.net" {
		t.Fatalf("unexpected users: %#v", users)
	}
}

func TestMapBlockedUsersHandlesActiveLIDAndPhoneEntries(t *testing.T) {
	users := mapBlockedUsers(&types.Blocklist{Items: []types.BlocklistItem{
		{LID: types.NewJID("100", types.HiddenUserServer), PN: types.NewJID("5511999999999", types.DefaultUserServer), Active: true},
		{LID: types.NewJID("200", types.HiddenUserServer), Active: true},
		{PN: types.NewJID("5511888888888", types.DefaultUserServer), Active: true},
		{LID: types.NewJID("300", types.HiddenUserServer), PN: types.NewJID("5511777777777", types.DefaultUserServer), Active: false},
		{Active: true},
	}})
	if len(users) != 3 || users[0].JID != "100@lid" || users[0].Phone != "5511999999999" ||
		users[1].JID != "200@lid" || users[1].Phone != "" || users[2].Phone != "5511888888888" {
		t.Fatalf("unexpected active blocked users: %#v", users)
	}
}

func TestMapBlockedUsersEmptyList(t *testing.T) {
	for _, list := range []*types.Blocklist{nil, {}, {Items: []types.BlocklistItem{
		{LID: types.NewJID("100", types.HiddenUserServer), Active: false},
	}}} {
		users := mapBlockedUsers(list)
		if users == nil || len(users) != 0 {
			t.Fatalf("expected an empty array, got %#v", users)
		}
	}
}
