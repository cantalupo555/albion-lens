package handlers

import "github.com/cantalupo555/albion-lens/pkg/photon"

// affiliation is the guild and alliance of a player, empty without one.
type affiliation struct {
	guild, alliance string
}

// knownPlayers has the affiliation of the players that the game described, by name.
// It only serves to complete the loot that they take: it stays in memory and is
// never shown by itself. The game describes everyone again on each map, but those
// already there come just before the response that tells of the new map, so the ones
// of the last map are kept too. The caller holds fameMu.
type knownPlayers struct {
	now, before map[string]affiliation
}

func (p *knownPlayers) add(name string, a affiliation) {
	if p.now == nil {
		p.now = make(map[string]affiliation)
	}
	p.now[name] = a
}

func (p *knownPlayers) get(name string) affiliation {
	if a, ok := p.now[name]; ok {
		return a
	}
	return p.before[name]
}

// changeMap may come twice for one change, first as the player leaves and then with
// the new map. Without anyone described in between, there is nothing to forget.
func (p *knownPlayers) changeMap() {
	if p.now != nil {
		p.now, p.before = nil, p.now
	}
}

// handleNewCharacter keeps the guild [8] and the alliance [51] of the player [1],
// and uses the user id [7] to set the name of that party member if the id is in
// the roster. The game leaves the guild out for a player without one.
func (h *AlbionHandler) handleNewCharacter(params photon.Params) {
	name := getString(params, 1)
	if name == "" {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.players.add(name, affiliation{guild: getString(params, 8), alliance: getString(params, 51)})
	h.party.learnName(getGUID(params, 7), name)
}
