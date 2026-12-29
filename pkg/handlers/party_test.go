package handlers

import (
	"testing"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// testGUID makes a 16-byte user id, unique per first byte, like the game's ids.
func testGUID(first byte) []byte {
	id := make([]byte, 16)
	id[0] = first
	return id
}

func guidList(guids ...[]byte) []byte {
	var out []byte
	for _, guid := range guids {
		out = append(out, guid...)
	}
	return out
}

func joinLocal(h *AlbionHandler, name string, guid []byte) {
	params := photon.MapParams{2: name}
	if guid != nil {
		params[1] = guid
	}
	h.OnResponse(events.OperationJoin, 0, "", params)
}

func TestPartyIdentityFromOpJoin(t *testing.T) {
	h := NewAlbionHandler()
	local := testGUID(1)
	joinLocal(h, "Hero", local)
	if got := h.party.localGUID; got != string(local) {
		t.Errorf("local GUID = %x, want %x", got, local)
	}

	withoutGUID := NewAlbionHandler()
	joinLocal(withoutGUID, "Hero", nil)
	if withoutGUID.party.localGUID != "" {
		t.Errorf("without param 1 local GUID = %x, want empty", withoutGUID.party.localGUID)
	}

	short := NewAlbionHandler()
	short.OnResponse(events.OperationJoin, 0, "", photon.MapParams{1: []byte("short"), 2: "Hero"})
	if short.party.localGUID != "" {
		t.Errorf("short param 1 local GUID = %x, want empty", short.party.localGUID)
	}
}

func TestPartySwitchesWithCharacter(t *testing.T) {
	h := NewAlbionHandler()
	local, partner, alt := testGUID(1), testGUID(2), testGUID(3)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: partner, 9: []string{"Partner"}})

	joinLocal(h, "Hero", local)
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("after rejoin of the same character partner = %q, want %q", got, "Partner")
	}

	joinLocal(h, "Alt", alt)
	if got := h.party.localGUID; got != string(alt) {
		t.Errorf("local GUID after character switch = %x, want %x", got, alt)
	}
	if h.party.isMember(string(partner)) {
		t.Error("the old character's party stayed after switching character")
	}
}

func TestPartyJoinedBuildsRoster(t *testing.T) {
	h := NewAlbionHandler()
	local, partner, third := testGUID(1), testGUID(2), testGUID(3)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyJoined, photon.MapParams{
		8: guidList(partner, local, third),
		9: []string{"Partner", "Hero", "Third"},
	})
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("partner name = %q, want %q", got, "Partner")
	}
	if got := h.party.name(string(third)); got != "Third" {
		t.Errorf("third name = %q, want %q", got, "Third")
	}
	if got := h.party.name(string(local)); got != "" {
		t.Errorf("local player resolved as a party member %q", got)
	}
	if h.party.isMember(string(local)) {
		t.Error("local player counted as another party member")
	}

	// Older clients use params 5/6, and a missing name stays empty until known.
	other, missing := testGUID(4), testGUID(5)
	sendEvent(h, events.EventPartyJoined, photon.MapParams{
		5: guidList(other, missing),
		6: []string{"Other"},
	})
	if h.party.isMember(string(partner)) {
		t.Error("a new party list kept the previous member")
	}
	if got := h.party.name(string(other)); got != "Other" {
		t.Errorf("older layout name = %q, want %q", got, "Other")
	}
	if !h.party.isMember(string(missing)) || h.party.name(string(missing)) != "" {
		t.Errorf("missing member isMember=%v name=%q, want member without name", h.party.isMember(string(missing)), h.party.name(string(missing)))
	}
}

func TestPartyPlayerJoinedAndLeft(t *testing.T) {
	h := NewAlbionHandler()
	local, partner, third := testGUID(1), testGUID(2), testGUID(3)
	joinLocal(h, "Hero", local)

	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("joined member name = %q, want %q", got, "Partner")
	}
	// A later message without a name does not erase the known one.
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: partner})
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("member after nameless update = %q, want %q", got, "Partner")
	}

	sendEvent(h, events.EventPartyPlayerLeft, photon.MapParams{1: partner})
	if h.party.isMember(string(partner)) {
		t.Error("left member stayed in the party")
	}

	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: third, 2: "Third"})
	sendEvent(h, events.EventPartyPlayerLeft, photon.MapParams{1: local})
	if h.party.isMember(string(partner)) || h.party.isMember(string(third)) {
		t.Error("party stayed after the local player left it")
	}
	if h.party.localGUID != string(local) {
		t.Errorf("local GUID after leaving = %x, want %x", h.party.localGUID, local)
	}
}

func TestPartyDisbandedClearsRoster(t *testing.T) {
	h := NewAlbionHandler()
	local, partner := testGUID(1), testGUID(2)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})

	sendEvent(h, events.EventPartyDisbanded, photon.MapParams{})
	if h.party.isMember(string(partner)) {
		t.Error("disbanded party kept its members")
	}
	if h.party.localGUID != string(local) {
		t.Errorf("local GUID after disband = %x, want %x", h.party.localGUID, local)
	}
}

func TestPartyOnClusterPartyJoined(t *testing.T) {
	h := NewAlbionHandler()
	local, known, unnamed := testGUID(1), testGUID(2), testGUID(3)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: known, 2: "Known"})

	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: guidList(known, unnamed)})
	if got := h.party.name(string(known)); got != "Known" {
		t.Errorf("known member name = %q, want %q", got, "Known")
	}
	if !h.party.isMember(string(unnamed)) || h.party.name(string(unnamed)) != "" {
		t.Errorf("cluster member isMember=%v name=%q, want member without name", h.party.isMember(string(unnamed)), h.party.name(string(unnamed)))
	}
}

func TestNewCharacterNamesPartyMember(t *testing.T) {
	h := NewAlbionHandler()
	local, partner, stranger := testGUID(1), testGUID(2), testGUID(9)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: partner})

	sendEvent(h, events.EventNewCharacter, photon.MapParams{0: int32(100), 1: "Partner", 7: partner})
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("named party member = %q, want %q", got, "Partner")
	}

	sendEvent(h, events.EventNewCharacter, photon.MapParams{0: int32(101), 1: "Stranger", 7: stranger})
	if h.party.isMember(string(stranger)) {
		t.Error("NewCharacter added a non-member to the party")
	}
	sendEvent(h, events.EventNewCharacter, photon.MapParams{0: int32(102), 1: "Nameless"})
	if h.party.name(string(partner)) != "Partner" {
		t.Error("NewCharacter without a GUID changed a party member's name")
	}
}

func TestPartyResetOnServerChange(t *testing.T) {
	h := NewAlbionHandler()
	local, partner := testGUID(1), testGUID(2)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})

	h.ResetPersistedState()
	if h.party.localGUID != "" || h.party.name(string(partner)) != "" {
		t.Errorf("after reset local GUID=%x partner name=%q, want empty", h.party.localGUID, h.party.name(string(partner)))
	}
}

func TestPartyJoinedKeepsKnownName(t *testing.T) {
	h := NewAlbionHandler()
	local, partner := testGUID(1), testGUID(2)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: partner, 9: []string{"Partner"}})
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: partner, 9: []string{""}})

	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("partner name after blank name in new list = %q, want %q", got, "Partner")
	}
}

func TestPartyIgnoresMalformedGUIDList(t *testing.T) {
	h := NewAlbionHandler()
	local, partner := testGUID(1), testGUID(2)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})

	bad := append(testGUID(3), 0) // 17 bytes, not a whole number of user ids
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: bad, 9: []string{"Bogus"}})

	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("malformed list replaced the roster: partner name = %q, want %q", got, "Partner")
	}
	if h.party.isMember(string(testGUID(3))) {
		t.Error("malformed list added a member")
	}
}

func TestPartyObjectGUIDList(t *testing.T) {
	h := NewAlbionHandler()
	local, partner, third := testGUID(1), testGUID(2), testGUID(3)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyJoined, photon.MapParams{
		8: []interface{}{partner, local, third},
		9: []string{"Partner", "Hero", "Third"},
	})
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("object-list partner name = %q, want %q", got, "Partner")
	}
	if got := h.party.name(string(third)); got != "Third" {
		t.Errorf("object-list third name = %q, want %q", got, "Third")
	}

	// An entry that is not a full user id is ignored and leaves the roster.
	sendEvent(h, events.EventPartyJoined, photon.MapParams{
		8: []interface{}{[]byte("short")},
		9: []string{"Bogus"},
	})
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("invalid object-list entry replaced the roster: partner name = %q, want %q", got, "Partner")
	}
}

func TestPartyObjectNameList(t *testing.T) {
	h := NewAlbionHandler()
	local, first, second, third := testGUID(1), testGUID(2), testGUID(3), testGUID(4)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyJoined, photon.MapParams{
		8: guidList(first, second, third),
		9: []interface{}{"First", nil, "Third"},
	})
	if got := h.party.name(string(first)); got != "First" {
		t.Errorf("first name = %q, want %q", got, "First")
	}
	if got := h.party.name(string(second)); got != "" {
		t.Errorf("second name = %q, want empty", got)
	}
	if got := h.party.name(string(third)); got != "Third" {
		t.Errorf("third name = %q, want %q", got, "Third")
	}
}

func TestPartyNilParams(t *testing.T) {
	h := NewAlbionHandler()
	local, partner := testGUID(1), testGUID(2)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})

	for _, code := range []events.EventCode{
		events.EventPartyJoined,
		events.EventPartyPlayerJoined,
		events.EventPartyPlayerLeft,
		events.EventPartyOnClusterPartyJoined,
	} {
		h.OnEvent(byte(code), nil)
	}
	if h.party.localGUID != string(local) || h.party.name(string(partner)) != "Partner" {
		t.Errorf("nil params changed the roster: local GUID=%x partner name=%q", h.party.localGUID, h.party.name(string(partner)))
	}
}
