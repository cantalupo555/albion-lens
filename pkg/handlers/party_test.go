package handlers

import (
	"slices"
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

	rejoin := NewAlbionHandler()
	joinLocal(rejoin, "Hero", local)
	sendEvent(rejoin, events.EventPartyPlayerJoined, photon.MapParams{1: testGUID(2), 2: "Partner"})
	joinLocal(rejoin, "Hero", nil)
	if got := rejoin.party.localGUID; got != string(local) {
		t.Errorf("same character rejoin without GUID local GUID = %x, want %x", got, local)
	}
	if got := rejoin.party.name(string(testGUID(2))); got != "Partner" {
		t.Errorf("same character rejoin without GUID partner = %q, want %q", got, "Partner")
	}

	oversized := NewAlbionHandler()
	joinLocal(oversized, "Hero", append(testGUID(1), 0))
	if oversized.party.localGUID != "" {
		t.Errorf("17-byte param 1 local GUID = %x, want empty", oversized.party.localGUID)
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

	sameName := NewAlbionHandler()
	joinLocal(sameName, "Hero", local)
	sendEvent(sameName, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})
	joinLocal(sameName, "Hero", alt)
	if got := sameName.party.localGUID; got != string(alt) {
		t.Errorf("same-name new GUID local GUID = %x, want %x", got, alt)
	}
	if sameName.party.isMember(string(partner)) {
		t.Error("same-name new GUID kept the old party")
	}

	missing := NewAlbionHandler()
	joinLocal(missing, "Hero", local)
	sendEvent(missing, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})
	joinLocal(missing, "Hero", nil)
	if got := missing.party.localGUID; got != string(local) {
		t.Errorf("same-name rejoin without GUID local GUID = %x, want %x", got, local)
	}
	if got := missing.party.name(string(partner)); got != "Partner" {
		t.Errorf("same-name rejoin without GUID partner = %q, want %q", got, "Partner")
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

	// A new list replaces the party, and a missing name stays empty until known.
	other, missing := testGUID(4), testGUID(5)
	sendEvent(h, events.EventPartyJoined, photon.MapParams{
		8: guidList(other, missing),
		9: []string{"Other"},
	})
	if h.party.isMember(string(partner)) {
		t.Error("a new party list kept the previous member")
	}
	if got := h.party.name(string(other)); got != "Other" {
		t.Errorf("name in the new list = %q, want %q", got, "Other")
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
	local, known, unnamed, elsewhere := testGUID(1), testGUID(2), testGUID(3), testGUID(4)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: known, 2: "Known"})
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: elsewhere, 2: "Elsewhere"})

	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: guidList(known, unnamed)})
	if got := h.party.name(string(known)); got != "Known" {
		t.Errorf("known member name = %q, want %q", got, "Known")
	}
	if !h.party.isMember(string(unnamed)) || h.party.name(string(unnamed)) != "" {
		t.Errorf("cluster member isMember=%v name=%q, want member without name", h.party.isMember(string(unnamed)), h.party.name(string(unnamed)))
	}
	// The cluster list adds members; it does not drop someone already in the party.
	if got := h.party.name(string(elsewhere)); got != "Elsewhere" {
		t.Errorf("member outside the cluster list = %q, want %q", got, "Elsewhere")
	}
}

// In a recording, the app started when the player was already in a party. On the next map
// the list only had who was there first, and the others came later.
func TestPartyCompletesWhenMembersArrive(t *testing.T) {
	h := NewAlbionHandler()
	local, first, later := testGUID(1), testGUID(2), testGUID(3)
	joinLocal(h, "Hero", local)
	h.EnterDungeon(h.nowFunc())
	role := func(guid []byte) {
		sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{0: byte(5), 1: guid})
	}
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: guidList(local, first)})
	if got := h.GetActiveDungeon().Party; got != 2 {
		t.Errorf("party of %d after the list of the map, want 2", got)
	}
	role(local)
	if got := h.GetActiveDungeon().Party; got != 2 {
		t.Errorf("party of %d before the last one came, want 2", got)
	}

	sendEvent(h, events.EventNewCharacter, photon.MapParams{0: int32(100), 1: "Later", 7: later})
	role(later)
	role(later) // the game sends it twice
	if got := h.party.name(string(later)); got != "Later" {
		t.Errorf("name = %q, want %q", got, "Later")
	}
	if got := h.GetActiveDungeon().Party; got != 3 {
		t.Errorf("party of %d, want 3", got)
	}

	sendEvent(h, events.EventPartyPlayerLeft, photon.MapParams{1: later})
	if h.party.isMember(string(later)) {
		t.Error("who left is still in the party")
	}
}

// The role may come before the character is described, or change later.
func TestPartyRoleKeepsAndLearnsNames(t *testing.T) {
	h := NewAlbionHandler()
	local, known, unnamed := testGUID(1), testGUID(2), testGUID(3)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: known, 2: "Known"})
	for _, guid := range [][]byte{known, unnamed, nil, []byte("short"), append(testGUID(4), 0)} {
		sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{0: int16(-1), 1: guid})
	}
	sendEvent(h, events.EventNewCharacter, photon.MapParams{0: int32(100), 1: "Unnamed", 7: unnamed})
	if a, b := h.party.name(string(known)), h.party.name(string(unnamed)); a != "Known" || b != "Unnamed" {
		t.Errorf("names = %q and %q", a, b)
	}
	if got := h.partySize(); got != 3 {
		t.Errorf("party of %d, want 3", got)
	}
}

// Without our user id, ours is one of those in the list and does not count twice.
func TestPartySizeBeforeThePlayerIsKnown(t *testing.T) {
	h := NewAlbionHandler()
	h.EnterDungeon(h.nowFunc())
	if got := h.GetActiveDungeon().Party; got != 1 {
		t.Errorf("party of %d alone, want 1", got)
	}
	local, other := testGUID(1), testGUID(2)
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: guidList(local, other)})
	if got := h.GetActiveDungeon().Party; got != 2 {
		t.Errorf("party of %d before the player is known, want 2", got)
	}
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{1: local})
	if got := h.partySize(); got != 2 {
		t.Errorf("party of %d after the player is known, want 2", got)
	}
}

func TestPartyMembers(t *testing.T) {
	h := NewAlbionHandler()
	check := func(when string, want ...PartyMember) {
		t.Helper()
		if got := h.Party(); !slices.Equal(got, want) {
			t.Errorf("%s: party = %+v, want %+v", when, got, want)
		}
	}
	local, zoe, ann, unnamed := testGUID(1), testGUID(2), testGUID(3), testGUID(4)
	check("alone")
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(local, zoe, ann), 9: []string{"Hero", "Zoe", "ann"}})
	check("before the player is known", PartyMember{Name: "ann"}, PartyMember{Name: "Hero"}, PartyMember{Name: "Zoe"})
	h.SetLocalPlayer("Hero")
	hero := PartyMember{Name: "Hero", Self: true}
	check("only the name is known", hero, PartyMember{Name: "ann"}, PartyMember{Name: "Zoe"})
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: unnamed})
	check("someone without a name", hero, PartyMember{Name: "ann"}, PartyMember{Name: "Zoe"}, PartyMember{})
	for _, guid := range [][]byte{zoe, ann, unnamed} {
		sendEvent(h, events.EventPartyPlayerLeft, photon.MapParams{1: guid})
	}
	check("everyone left")
	// The list of a map has no names, not even the player's own.
	sendEvent(h, events.EventPartyDisbanded, photon.MapParams{})
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: guidList(local, unnamed)})
	check("after a map change", hero, PartyMember{})

	// Silver told the name, and nothing the user id.
	h = NewAlbionHandler()
	h.SetLocalPlayer("Hero")
	sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{1: local})
	check("only the player's own role")
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: zoe, 2: "Zoe"})
	check("one of the unnamed is the player", hero, PartyMember{Name: "Zoe"})
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: ann})
	check("another without a name", hero, PartyMember{Name: "Zoe"}, PartyMember{})
	sendEvent(h, events.EventNewCharacter, photon.MapParams{0: int32(100), 1: "ann", 7: ann})
	h.party.learnName(string(local), "Hero")
	check("all names are known", hero, PartyMember{Name: "ann"}, PartyMember{Name: "Zoe"})
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: unnamed})
	check("the player has a name, and another does not", hero, PartyMember{Name: "ann"}, PartyMember{Name: "Zoe"}, PartyMember{})

	h = NewAlbionHandler()
	h.SetLocalPlayer("Hero")
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: zoe, 2: "Zoe"})
	check("only someone with a name", hero, PartyMember{Name: "Zoe"})
	if got := h.partySize(); got != 2 {
		t.Errorf("party of %d with only the other in the list, want 2", got)
	}

	h = NewAlbionHandler()
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: unnamed})
	check("the user id is known and not in the list", hero, PartyMember{})

	h = NewAlbionHandler()
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: unnamed})
	check("nothing is known", PartyMember{})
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

	// An invalid entry keeps its position, so the names stay paired.
	sendEvent(h, events.EventPartyJoined, photon.MapParams{
		8: []interface{}{third, []byte("short"), partner},
		9: []interface{}{"Third", "Bogus", "Partner"},
	})
	if got := h.party.name(string(third)); got != "Third" {
		t.Errorf("positioned third name = %q, want %q", got, "Third")
	}
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("positioned partner name = %q, want %q", got, "Partner")
	}

	// A list with no valid id leaves the roster unchanged.
	sendEvent(h, events.EventPartyJoined, photon.MapParams{
		8: []interface{}{[]byte("short")},
		9: []string{"Bogus"},
	})
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("invalid object-list entry replaced the roster: partner name = %q, want %q", got, "Partner")
	}

	// Non-byte entries in an object list do not panic or replace the roster.
	sendEvent(h, events.EventPartyJoined, photon.MapParams{
		8: []interface{}{nil, "bad"},
		9: []interface{}{"Bad", "Bad"},
	})
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("non-byte object-list entry replaced the roster: partner name = %q, want %q", got, "Partner")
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

func TestPartyNamesFromEarlierCharacters(t *testing.T) {
	h := NewAlbionHandler()
	local, partner := testGUID(1), testGUID(2)
	joinLocal(h, "Hero", local)

	// On a new map the game describes the players before the party list and Join.
	h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: "3206"})
	sendEvent(h, events.EventNewCharacter, photon.MapParams{1: "Partner", 7: partner})
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: guidList(local, partner)})
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("name from character description before party list = %q, want %q", got, "Partner")
	}

	joinLocal(h, "Hero", local)
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("name after Join = %q, want %q", got, "Partner")
	}
	if len(h.party.names) != 0 || h.party.before[string(partner)] != "Partner" {
		t.Errorf("after map change names=%v before=%v, want previous map's name only", h.party.names, h.party.before)
	}

	// A second map change with no descriptions keeps the previous map's names.
	h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: "3207"})
	if got := h.party.before[string(partner)]; got != "Partner" {
		t.Errorf("after empty map change before name = %q, want %q", got, "Partner")
	}

	// The previous map's name still fills a member added without one.
	sendEvent(h, events.EventPartyPlayerLeft, photon.MapParams{1: partner})
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: partner})
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("name from previous map = %q, want %q", got, "Partner")
	}
}

func TestPartyListBeforeJoin(t *testing.T) {
	h := NewAlbionHandler()
	oldLocal, newLocal, partner := testGUID(1), testGUID(2), testGUID(3)
	joinLocal(h, "Old", oldLocal)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})

	// The new character's party list arrives before their Join.
	sendEvent(h, events.EventPartyJoined, photon.MapParams{
		8: guidList(newLocal, partner),
		9: []string{"New", "Partner"},
	})
	joinLocal(h, "New", newLocal)

	if got := h.party.localGUID; got != string(newLocal) {
		t.Errorf("local GUID = %x, want %x", got, newLocal)
	}
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("party list before Join was dropped: partner name = %q, want %q", got, "Partner")
	}
}

// A full list keeps the party only for the Join that follows it. Later, a character
// that was in that list must not inherit the party of the one before.
func TestPartyListIsForgotten(t *testing.T) {
	local, other, partner := testGUID(1), testGUID(2), testGUID(3)
	tests := map[string]func(h *AlbionHandler){
		"after Join":            func(h *AlbionHandler) { joinLocal(h, "Hero", local) },
		"after Join without id": func(h *AlbionHandler) { joinLocal(h, "Hero", nil) },
		"member left": func(h *AlbionHandler) {
			sendEvent(h, events.EventPartyPlayerLeft, photon.MapParams{1: other})
		},
		"local player left": func(h *AlbionHandler) {
			sendEvent(h, events.EventPartyPlayerLeft, photon.MapParams{1: local})
		},
		"disbanded": func(h *AlbionHandler) {
			sendEvent(h, events.EventPartyDisbanded, photon.MapParams{})
		},
	}
	for name, forget := range tests {
		t.Run(name, func(t *testing.T) {
			h := NewAlbionHandler()
			joinLocal(h, "Hero", local)
			sendEvent(h, events.EventPartyJoined, photon.MapParams{
				8: guidList(local, other),
				9: []string{"Hero", "Other"},
			})
			forget(h)
			sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})

			joinLocal(h, "Other", other)
			if h.party.isMember(string(partner)) {
				t.Error("the previous character's party stayed after the switch")
			}
		})
	}
}

func TestPartyClusterListBeforeJoinDoesNotKeepOldParty(t *testing.T) {
	h := NewAlbionHandler()
	oldLocal, newLocal, partner := testGUID(1), testGUID(2), testGUID(3)
	joinLocal(h, "Old", oldLocal)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})

	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: guidList(newLocal)})
	joinLocal(h, "New", newLocal)
	if got := h.party.localGUID; got != string(newLocal) {
		t.Errorf("local GUID = %x, want %x", got, newLocal)
	}
	if h.party.isMember(string(partner)) || h.party.isMember(string(newLocal)) {
		t.Errorf("cluster list before Join kept old party: partner=%v new=%v", h.party.isMember(string(partner)), h.party.isMember(string(newLocal)))
	}
}

func TestPartyNameChangeWithoutGUIDClearsParty(t *testing.T) {
	h := NewAlbionHandler()
	local, partner := testGUID(1), testGUID(2)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})

	joinLocal(h, "Alt", []byte("short"))
	if h.party.localGUID != "" || h.party.isMember(string(partner)) || h.party.name(string(partner)) != "" {
		t.Errorf("after name change without GUID local=%x member=%v name=%q, want empty", h.party.localGUID, h.party.isMember(string(partner)), h.party.name(string(partner)))
	}

	newLocal, second := testGUID(3), testGUID(4)
	joinLocal(h, "Alt", newLocal)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: second, 2: "Second"})
	h.SetLocalPlayer("Other")
	if h.party.localGUID != "" || h.party.isMember(string(second)) {
		t.Errorf("SetLocalPlayer name change kept party: local=%x member=%v", h.party.localGUID, h.party.isMember(string(second)))
	}
}

func TestPartyLeftWithoutLocalGUIDClearsParty(t *testing.T) {
	h := NewAlbionHandler()
	partner, third := testGUID(2), testGUID(3)
	joinLocal(h, "Hero", nil)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: third, 2: "Third"})

	sendEvent(h, events.EventPartyPlayerLeft, photon.MapParams{1: partner})
	if h.party.isMember(string(third)) || h.party.name(string(third)) != "" {
		t.Errorf("party stayed after leave with unknown local GUID: member=%v name=%q", h.party.isMember(string(third)), h.party.name(string(third)))
	}
}

func TestPartyFirstJoinKeepsEarlierPartyList(t *testing.T) {
	h := NewAlbionHandler()
	local, partner := testGUID(1), testGUID(2)
	sendEvent(h, events.EventNewCharacter, photon.MapParams{1: "Partner", 7: partner})
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: partner})

	joinLocal(h, "Hero", local)
	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("party list before first Join was dropped: partner name = %q, want %q", got, "Partner")
	}
}

func TestPartySwitchAfterUnknownLocalGUIDClears(t *testing.T) {
	h := NewAlbionHandler()
	local, partner := testGUID(2), testGUID(3)
	joinLocal(h, "Hero", nil)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: partner, 2: "Partner"})

	joinLocal(h, "Alt", local)
	if h.party.isMember(string(partner)) {
		t.Error("previous character's party stayed after switching from unknown local GUID")
	}
}

func TestPartyCurrentMapNameWins(t *testing.T) {
	h := NewAlbionHandler()
	local, partner := testGUID(1), testGUID(2)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventNewCharacter, photon.MapParams{1: "Old", 7: partner})
	h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: "3206"})
	sendEvent(h, events.EventNewCharacter, photon.MapParams{1: "New", 7: partner})
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: partner})

	if got := h.party.name(string(partner)); got != "New" {
		t.Errorf("current map name = %q, want %q", got, "New")
	}
}

func TestPartyKnownMemberNameBeforeCache(t *testing.T) {
	h := NewAlbionHandler()
	local, partner := testGUID(1), testGUID(2)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventNewCharacter, photon.MapParams{1: "Cached", 7: partner})
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: partner, 9: []string{"Partner"}})
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: partner})

	if got := h.party.name(string(partner)); got != "Partner" {
		t.Errorf("known member name lost to cache: got %q, want %q", got, "Partner")
	}
}

func TestPartyOlderMapNameDropped(t *testing.T) {
	h := NewAlbionHandler()
	local, partner := testGUID(1), testGUID(2)
	joinLocal(h, "Hero", local)
	sendEvent(h, events.EventNewCharacter, photon.MapParams{1: "Old", 7: partner})
	h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: "3206"})
	sendEvent(h, events.EventNewCharacter, photon.MapParams{1: "New", 7: partner})
	h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: "3207"})

	if got := h.party.knownName(string(partner)); got != "New" {
		t.Errorf("name from two maps ago = %q, want %q", got, "New")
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
