package handlers

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// guidWidth is the size of a user id, which the game sends as bytes.
const guidWidth = 16

// partyRoster keeps the local player's user id and the party members by user id
// and known name, so that loot reserved to a member can be attributed. It lives
// in memory only. The caller holds fameMu.
type partyRoster struct {
	localGUID string            // the local player's user id, empty until OpJoin has one
	members   map[string]string // party members by user id; "" until their name is known
	// listed has the user ids of the last full PartyJoined list. It lets setLocal
	// keep a party list that arrived before OpJoin, unlike partial cluster lists.
	listed map[string]bool
	// named has the names of members that came without their user ids, from the party finder
	// of the game or from what it asks when a map loads.
	named []string
	// whole tells that named came from the party finder, which has everyone.
	whole bool
	// near has the user ids of members who came to the player's map, so they are not those
	// that the game asks about by name, who are on other maps.
	near map[string]bool
	// names and before hold the names of the characters described on this map and
	// the one before, by user id. The game describes players before the party list.
	names, before map[string]string
	// joined is when the last full list came, until it told the local player's user id
	// or was no longer able to. onMap tells that the list of who is on the map followed.
	joined time.Time
	onMap  bool
	// midMap tells that the party told localGUID, and not a map that loaded.
	midMap bool
}

// setLocal records the local player's user id. When the character changed, the
// previous character's party is dropped unless a full PartyJoined list arrived
// first and includes this user id. The name cache is kept across maps.
func (p *partyRoster) setLocal(guid string, characterChanged bool) {
	p.midMap = false
	if guid == "" {
		if characterChanged {
			p.localGUID = ""
			p.clearMembers()
		}
		p.listed = nil
		return
	}
	if characterChanged || (p.localGUID != "" && p.localGUID != guid) {
		if !p.listed[guid] {
			p.clearMembers()
		}
	}
	p.listed = nil
	p.localGUID = guid
}

// changeMap keeps the names of this map as the previous map's names, and forgets who was
// on it.
func (p *partyRoster) changeMap() {
	p.near = nil
	if p.names != nil {
		p.names, p.before = nil, p.names
	}
}

// knownName returns the name seen for a user id on this or the previous map.
func (p *partyRoster) knownName(guid string) string {
	if name := p.names[guid]; name != "" {
		return name
	}
	return p.before[guid]
}

// setMembers replaces the roster with the list that the game sends when the
// player joins a party. A missing name keeps the one already known.
func (p *partyRoster) setMembers(guids, names []string) {
	if len(guids) == 0 {
		return
	}
	members := make(map[string]string, len(guids))
	listed := make(map[string]bool, len(guids))
	for i, guid := range guids {
		if guid == "" {
			continue
		}
		name := ""
		if i < len(names) {
			name = names[i]
		}
		members[guid] = p.resolveName(guid, name)
		listed[guid] = true
	}
	p.clearMembers()
	p.members = members
	p.listed = listed
}

// setFinder takes the names of the whole party. Members who are not there have left. The
// user id comes from the characters seen on this or the previous map.
func (p *partyRoster) setFinder(names []string, leader, leaderName string) {
	p.named, p.whole = names, true
	for guid, name := range p.members {
		if name != "" && !slices.Contains(names, name) {
			delete(p.members, guid)
			delete(p.listed, guid)
			delete(p.near, guid)
		}
	}
	p.findNamed()
	if slices.Contains(names, leaderName) {
		p.addMember(leader, leaderName)
	}
}

// addNamed adds one member by name.
func (p *partyRoster) addNamed(name string) {
	if !slices.Contains(p.named, name) {
		p.named = append(p.named, name)
		p.findNamed()
	}
}

// findNamed looks for the user ids of the named members among the characters seen.
func (p *partyRoster) findNamed() {
	for _, seen := range []map[string]string{p.before, p.names} {
		for guid, name := range seen {
			if slices.Contains(p.named, name) {
				p.addMember(guid, name)
			}
		}
	}
}

// resolveName keeps the name the game sent, falling back to the known member
// name, then the name cached from this or the previous map.
func (p *partyRoster) resolveName(guid, name string) string {
	if name != "" {
		return name
	}
	if name = p.members[guid]; name != "" {
		return name
	}
	return p.knownName(guid)
}

// addMember adds or updates one member. An empty name keeps the existing name,
// or fills it from the cached map names.
func (p *partyRoster) addMember(guid, name string) {
	if guid == "" {
		return
	}
	if p.members == nil {
		p.members = make(map[string]string)
	}
	p.members[guid] = p.resolveName(guid, name)
}

// cameNear tells that a member is on the player's map.
func (p *partyRoster) cameNear(guid string) {
	if p.near == nil {
		p.near = make(map[string]bool)
	}
	p.near[guid] = true
}

// removeMember forgets one member. When the local player leaves, or the local
// user id is unknown, the party ends.
func (p *partyRoster) removeMember(guid string) {
	if guid == "" {
		return
	}
	if p.localGUID == "" || guid == p.localGUID {
		p.clearMembers()
		return
	}
	if name := p.members[guid]; name != "" {
		p.named = slices.DeleteFunc(p.named, func(n string) bool { return n == name })
	} else {
		// It can be any of them, and keeping all would show someone who left, with what
		// they wear. The party finder tells who stayed.
		p.named, p.whole = nil, false
	}
	delete(p.members, guid)
	delete(p.listed, guid)
	delete(p.near, guid)
}

// clearMembers forgets the party while keeping the local user id.
func (p *partyRoster) clearMembers() {
	p.members, p.listed, p.near = nil, nil, nil
	p.named, p.whole = nil, false
}

// learnName caches a character's name by user id for later party lists and
// updates the member's name if the party already includes that user id.
func (p *partyRoster) learnName(guid, name string) {
	if guid == "" || name == "" {
		return
	}
	if p.names == nil {
		p.names = make(map[string]string)
	}
	p.names[guid] = name
	if _, ok := p.members[guid]; ok || slices.Contains(p.named, name) {
		p.addMember(guid, name)
	}
}

// name returns the name of the party member with that user id, or "" when the
// user is the local player, is not a party member, or has no known name.
func (p *partyRoster) name(guid string) string {
	if guid == "" || guid == p.localGUID {
		return ""
	}
	return p.members[guid]
}

// isMember tells whether the user id belongs to a party member other than the local player.
func (p *partyRoster) isMember(guid string) bool {
	if guid == "" || guid == p.localGUID {
		return false
	}
	_, ok := p.members[guid]
	return ok
}

// PartyMember is one player of the party.
type PartyMember struct {
	Name string // empty until the game told it
	Self bool   // the local player
}

// Party returns the players of the party, the local one first and then by name, or
// nothing without a party.
func (h *AlbionHandler) Party() []PartyMember {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	var out []PartyMember
	for _, e := range h.partyLocked() {
		out = append(out, e.PartyMember)
	}
	return out
}

// PartyUnknown tells that the player is in a party, but not who else is in it. A map that
// loads brings only the leader, who can be the player.
func (h *AlbionHandler) PartyUnknown() bool {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	return len(h.party.members) > 0 && len(h.partyLocked()) == 0
}

// partySize counts the players of the party with the local one, so it is 1 without a
// party. The caller holds fameMu.
func (h *AlbionHandler) partySize() int {
	return max(1, len(h.partyLocked()))
}

type partyEntry struct {
	PartyMember
	key string // the user id, localFighter, or nameKey while the user id is not known
}

// nameKey is the key of a member whose user id is not known.
func nameKey(name string) string {
	return "name:" + name
}

// partyLocked is Party for a caller that holds fameMu.
func (h *AlbionHandler) partyLocked() []partyEntry {
	player := h.GetLocalPlayer()
	var members []partyEntry
	found := h.party.localGUID != "" || player == ""
	for guid, name := range h.party.members {
		if guid == h.party.localGUID || (player != "" && name == player) {
			found = true
			continue
		}
		members = append(members, partyEntry{PartyMember{Name: name}, guid})
	}
	unnamed := 0 // members with a user id who can be the ones that only have a name
	for _, name := range h.party.named {
		if name != player && !slices.ContainsFunc(members, func(e partyEntry) bool { return e.Name == name }) {
			members = append(members, partyEntry{PartyMember{Name: name}, nameKey(name)})
			unnamed++
		}
	}
	members = slices.DeleteFunc(members, func(e partyEntry) bool {
		if e.Name != "" || unnamed == 0 || (h.party.near[e.key] && !h.party.whole) {
			return false
		}
		unnamed--
		return true
	})
	slices.SortFunc(members, func(a, b partyEntry) int {
		if (a.Name == "") != (b.Name == "") { // the unknown ones last
			return cmp.Compare(b.Name, a.Name)
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if last := len(members) - 1; !found && last >= 0 && members[last].Name == "" {
		members = members[:last] // it can be the player, who must not show twice
	}
	if len(members) == 0 {
		return nil
	}
	if h.party.localGUID == "" && player == "" {
		return members // the player is one of them, but not known yet
	}
	return slices.Insert(members, 0, partyEntry{PartyMember{Name: player, Self: true}, localFighter})
}

// handlePartyJoined handles EventPartyJoined (230). The game lists the party
// members as user ids in [8] and names in [9].
func (h *AlbionHandler) handlePartyJoined(params photon.Params) {
	guids, names := getGUIDs(params, 8), getStrings(params, 9)
	if len(guids) == 0 {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.party.setMembers(guids, names)
	h.forgetGear()
	h.party.joined, h.party.onMap = h.nowFunc(), false
	h.partyChanged()
}

// handlePartyPlayerJoined handles EventPartyPlayerJoined (232): [1] the user id
// and [2] the name of the member who joined.
func (h *AlbionHandler) handlePartyPlayerJoined(params photon.Params) {
	guid := getGUID(params, 1)
	if guid == "" {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.party.addMember(guid, getString(params, 2))
	h.partyChanged()
}

// handlePartyPlayerLeft handles EventPartyPlayerLeft (234), whose [1] is the
// user id of the member who left.
func (h *AlbionHandler) handlePartyPlayerLeft(params photon.Params) {
	guid := getGUID(params, 1)
	if guid == "" {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.party.removeMember(guid)
	h.forgetGear()
}

// handlePartyDisbanded handles EventPartyDisbanded (231).
func (h *AlbionHandler) handlePartyDisbanded() {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.party.clearMembers()
	h.forgetGear()
}

// handlePartyOnClusterPartyJoined handles EventPartyOnClusterPartyJoined (242),
// which lists the party members on the new cluster in [0]. Members already known
// stay, so a partial list does not drop them. Names for the members in [0] may
// arrive later.
func (h *AlbionHandler) handlePartyOnClusterPartyJoined(params photon.Params) {
	guids := getGUIDs(params, 0)
	if len(guids) == 0 {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	for _, guid := range guids {
		h.party.addMember(guid, "")
		if len(guids) > 1 { // a single one is the leader, who can be on another map
			h.party.cameNear(guid)
		}
	}
	if len(guids) == 1 {
		h.identifyByParty(guids[0])
	}
	h.party.onMap = true
	h.partyChanged()
}

// handlePartyRole handles EventPartySetRoleFlag (243), whose [1] is the user id of a
// member. The game sends it when the role of a member changes, and also when one comes to
// the player's map. The full list only comes when the player joins the party, so this is
// how the others are known when the app starts later. It was never sent for someone who
// was not in the party.
func (h *AlbionHandler) handlePartyRole(params photon.Params) {
	guid := getGUID(params, 1)
	if guid == "" {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.party.addMember(guid, "")
	h.party.cameNear(guid)
	if h.party.onMap {
		h.identifyByParty(guid)
	}
	h.partyChanged()
}

// handleFinderUpdate handles EventPartyFinderUpdate (371), which the game sends while its
// party finder is open. [1] tells the player's own party from the others, which are
// ignored. [2] and [4] are the user id and name of the leader, and [5] the names of all
// members, on any map, with their average item power in [10]. It completes a party that was
// formed before the app started.
func (h *AlbionHandler) handleFinderUpdate(params photon.Params) {
	all, power := getStrings(params, 5), floats(params, 10)
	names := slices.DeleteFunc(slices.Clone(all), func(n string) bool { return n == "" })
	if number(params, 1) != 1 || len(names) == 0 {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	// Under the lock, since a change of character sets the name and clears the party there.
	if player := h.GetLocalPlayer(); player != "" && !slices.Contains(names, player) {
		return
	}
	h.party.setFinder(names, getGUID(params, 2), getString(params, 4))
	if len(power) == len(all) {
		for i, name := range all {
			h.setItemPower(name, power[i])
		}
	}
	h.forgetGear()
	h.partyChanged()
}

// handleMemberCluster handles the request of the game about a member of the party who is
// on another map (546), sent when a map loads. Only the name in [0] is used: the answer,
// which tells the map of that member, is never read.
func (h *AlbionHandler) handleMemberCluster(params photon.Params) {
	name := getString(params, 0)
	if name == "" {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.party.addNamed(name)
	h.partyChanged()
}

// getGUID reads a user id, which the game sends as 16 bytes. It returns "" when
// the value is missing or does not have that size.
func getGUID(params photon.Params, key byte) string {
	guid := getID(params, key)
	if len(guid) != guidWidth {
		return ""
	}
	return guid
}

// getGUIDs reads a list of user ids. The game packs them in one byte list, 16
// bytes each; an object list of byte ids is accepted too. Invalid entries in an
// object list keep their position as "", so names stay paired with their ids.
// If no entry is a valid user id, it returns nil so the party list is ignored.
func getGUIDs(params photon.Params, key byte) []string {
	if params == nil {
		return nil
	}
	v, _ := params.GetAny(key)
	switch v := v.(type) {
	case []byte:
		if len(v) == 0 || len(v)%guidWidth != 0 {
			return nil
		}
		guids := make([]string, len(v)/guidWidth)
		for i := range guids {
			guids[i] = string(v[i*guidWidth : (i+1)*guidWidth])
		}
		return guids
	case []interface{}:
		guids := make([]string, len(v))
		valid := false
		for i, item := range v {
			b, _ := item.([]byte)
			if len(b) == guidWidth {
				guids[i] = string(b)
				valid = true
			}
		}
		if !valid {
			return nil
		}
		return guids
	}
	return nil
}

// getStrings reads a list of text values, keeping the positions of non-text
// entries so that names stay paired with their ids.
func getStrings(params photon.Params, key byte) []string {
	if params == nil {
		return nil
	}
	v, _ := params.GetAny(key)
	switch v := v.(type) {
	case []string:
		return v
	case []interface{}:
		out := make([]string, len(v))
		for i, item := range v {
			out[i], _ = item.(string)
		}
		return out
	}
	return nil
}
