package handlers

import "github.com/cantalupo555/albion-lens/pkg/photon"

// guidWidth is the size of a user id, which the game sends as bytes.
const guidWidth = 16

// partyRoster keeps the local player's user id and the party members by user id
// and known name, so that loot reserved to a member can be attributed. It lives
// in memory only. The caller holds fameMu.
type partyRoster struct {
	localGUID string            // the local player's user id, empty until OpJoin has one
	members   map[string]string // party members by user id; "" until their name is known
}

// setLocalGUID records the local player's user id. Another character has
// another party, so the members of the previous one are dropped. An empty id
// keeps what is known.
func (p *partyRoster) setLocalGUID(guid string) {
	if guid == "" {
		return
	}
	if p.localGUID != "" && p.localGUID != guid {
		p.members = nil
	}
	p.localGUID = guid
}

// setMembers replaces the roster with the list that the game sends when the
// player joins a party. A missing name keeps the one already known.
func (p *partyRoster) setMembers(guids, names []string) {
	if len(guids) == 0 {
		return
	}
	members := make(map[string]string, len(guids))
	for i, guid := range guids {
		if guid == "" {
			continue
		}
		name := ""
		if i < len(names) {
			name = names[i]
		}
		if name == "" {
			name = p.members[guid]
		}
		members[guid] = name
	}
	p.members = members
}

// addMember adds or updates one member. An empty name keeps the existing name.
func (p *partyRoster) addMember(guid, name string) {
	if guid == "" {
		return
	}
	if p.members == nil {
		p.members = make(map[string]string)
	}
	if name == "" {
		name = p.members[guid]
	}
	p.members[guid] = name
}

// removeMember forgets one member. When the local player leaves, the party is over.
func (p *partyRoster) removeMember(guid string) {
	if guid == "" {
		return
	}
	if guid == p.localGUID {
		p.members = nil
		return
	}
	delete(p.members, guid)
}

// clearMembers forgets the party while keeping the local user id.
func (p *partyRoster) clearMembers() {
	p.members = nil
}

// learnName sets a party member's name from a character description.
func (p *partyRoster) learnName(guid, name string) {
	if guid == "" || name == "" {
		return
	}
	if _, ok := p.members[guid]; ok {
		p.members[guid] = name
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

// handlePartyJoined handles EventPartyJoined (230). The game lists the party
// members as user ids in [8] and names in [9]; older clients use [5] and [6].
func (h *AlbionHandler) handlePartyJoined(params photon.Params) {
	guids, names := getGUIDs(params, 8), getStrings(params, 9)
	if len(guids) == 0 {
		guids, names = getGUIDs(params, 5), getStrings(params, 6)
	}
	if len(guids) == 0 {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.party.setMembers(guids, names)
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
}

// handlePartyDisbanded handles EventPartyDisbanded (231).
func (h *AlbionHandler) handlePartyDisbanded() {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.party.clearMembers()
}

// handlePartyOnClusterPartyJoined handles EventPartyOnClusterPartyJoined (242),
// which lists the party members on the new cluster in [0]. Their names may come later.
func (h *AlbionHandler) handlePartyOnClusterPartyJoined(params photon.Params) {
	guids := getGUIDs(params, 0)
	if len(guids) == 0 {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	for _, guid := range guids {
		h.party.addMember(guid, "")
	}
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
// bytes each; an object list of byte ids is accepted too.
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
		guids := make([]string, 0, len(v))
		for _, item := range v {
			b, _ := item.([]byte)
			if len(b) == guidWidth {
				guids = append(guids, string(b))
			}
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
