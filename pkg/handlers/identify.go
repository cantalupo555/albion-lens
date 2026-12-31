package handlers

import (
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// The game says who the local player is only when a map loads. After a start in the
// middle of a map, silver, the total fame or a new party tell. Fame only grows, so two
// characters do not share a large total.

// leastTellingFame is the least total that names a character. New characters go
// through the same quests, so theirs can be equal.
const leastTellingFame = 10_000

// maxSeenProfiles bounds the profiles kept while the local player is not known.
const maxSeenProfiles = 100

// silverNamesWait is how long the names of a pickup wait for the new balance, which
// comes in the same moment.
const silverNamesWait = time.Second

// silverNames has who got the silver that one player picked up.
type silverNames struct {
	taker int64 // the number of who picked it up
	names map[string]bool
	at    time.Time
}

// identifyBySilver names the local player by the silver they pick up. The game tells
// everyone near who got it, and then the new balance, only to its owner. A party
// shares silver, and with more than one name there is no telling which is ours.
func (h *AlbionHandler) identifyBySilver(code events.EventCode, params photon.Params) {
	if code != events.EventOtherGrabbedLoot && code != events.EventUpdateMoney {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	if h.GetLocalPlayer() != "" {
		return
	}
	object, now := number(params, 0), h.nowFunc()
	if object == 0 {
		return
	}
	last := &h.silverNames
	if code == events.EventOtherGrabbedLoot {
		name := getString(params, 2)
		if name == "" || !getBool(params, 3) {
			return
		}
		if last.taker != object || now.Sub(last.at) >= silverNamesWait {
			*last = silverNames{taker: object, names: make(map[string]bool), at: now}
		}
		last.names[name] = true
		return
	}
	if h.localObject == 0 {
		h.setLocalObject(params)
	}
	if last.taker == object && now.Sub(last.at) < silverNamesWait && len(last.names) == 1 {
		for name := range last.names {
			h.identified(name)
		}
	}
	h.silverNames = silverNames{} // those of the next pickup are others
}

// identifyByFame names the local player by the whole fame they had before a gain:
// the last total saved for a character, or the one in a profile opened just before.
// The caller holds fameMu.
func (h *AlbionHandler) identifyByFame(before int64) {
	if h.GetLocalPlayer() != "" || before < leastTellingFame {
		return
	}
	names := h.fameHistory.withTotal(before)
	for name, total := range h.seenProfiles {
		if total == before {
			names[name] = true
		}
	}
	if len(names) == 1 {
		for name := range names {
			h.identified(name)
		}
	}
}

// identifyByProfile names the local player by a profile. The game does not tell whose
// it is, and players open those of others too, so its total must be the last one of
// that character or the current one of the local player. Otherwise the next gain may
// tell. The caller holds fameMu.
func (h *AlbionHandler) identifyByProfile(name string, total int64) {
	if h.GetLocalPlayer() != "" || name == "" || total < leastTellingFame {
		return
	}
	if total == h.totalFame.Load()/10000 || h.fameHistory.withTotal(total)[name] {
		h.identified(name)
		return
	}
	if h.seenProfiles == nil || len(h.seenProfiles) >= maxSeenProfiles {
		h.seenProfiles = make(map[string]int64)
	}
	h.seenProfiles[name] = total
}

// ownMemberWait is how long after the full list of a party the game tells which member
// is the local player. It does so in the same moment.
const ownMemberWait = time.Second

// identifyByParty names the local player when they create or join a party. The game
// lists all members, then those on the player's map, and then the role of the player.
// So guid is theirs when it is alone on the map, or the first one with a role.
// The caller holds fameMu.
func (h *AlbionHandler) identifyByParty(guid string) {
	p := &h.party
	inTime := !p.joined.IsZero() && h.nowFunc().Sub(p.joined) < ownMemberWait
	p.joined = time.Time{} // the next ones are of others
	name, player := p.members[guid], h.GetLocalPlayer()
	if !inTime || p.localGUID != "" || !p.listed[guid] || name == "" || (player != "" && player != name) {
		return
	}
	p.localGUID, p.midMap = guid, true
	if player == "" {
		h.identified(name)
	}
}

// identified keeps the total and the signals of the current gain, unlike
// setLocalIdentity: they are of this character.
func (h *AlbionHandler) identified(name string) {
	h.localPlayerMu.Lock()
	h.localPlayer = name
	h.localPlayerMu.Unlock()
	h.seenProfiles = nil
	h.debugNotify("local player detected in the middle of a map", name)
}

// withTotal returns the characters whose last total is total.
func (f *fameHistory) withTotal(total int64) map[string]bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := make(map[string]bool)
	for name, c := range f.characters {
		if c.Total == total {
			names[name] = true
		}
	}
	return names
}
