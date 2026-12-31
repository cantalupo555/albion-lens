package handlers

import (
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

const portalCloses = int64(639342653427292837)

func wisp(h *AlbionHandler, object int32, name string, rarity byte) {
	sendEvent(h, events.EventNewMob, photon.MapParams{0: object, 1: int16(125), 33: name, 34: rarity})
}

func openPortal(h *AlbionHandler, object int32, name string, closes int64) {
	sendEvent(h, events.EventNewRandomDungeonExit, photon.MapParams{0: int32(20799), 16: name, 17: object, 19: closes})
}

// checkMists enters the Mists through the portal that closes at that time.
func checkMists(t *testing.T, h *AlbionHandler, closes int64, greater bool, rarity string) {
	t.Helper()
	enterFrom(h, "@MISTS@"+t.Name(), "4000")
	sendEvent(h, events.EventMistsPlayerJoinedInfo, photon.MapParams{1: closes, 5: closes + 1})
	if r := h.GetActiveDungeon(); r == nil || r.Greater != greater || r.Rarity != rarity {
		t.Errorf("run = %+v, want greater %v and %q", r, greater, rarity)
	} else if want := ticksTime(closes + 1); !r.CloseAt.Equal(want) {
		t.Errorf("closes at %v, want %v", r.CloseAt, want)
	}
}

// mistsHandler has the time of the recording that the messages come from.
func mistsHandler() (*AlbionHandler, *time.Time) {
	now := ticksTime(portalCloses).Add(-90 * time.Second)
	return gatheringHandler(&now), &now
}

func TestMistsRarities(t *testing.T) {
	for i, rarity := range []string{"Common", "Uncommon", "Rare", "Epic", "Legendary", ""} {
		for name, greater := range map[string]bool{"MISTS_SOLO_BLACK": false, "MISTS_DUO_BLACK": true} {
			t.Run(name+rarity, func(t *testing.T) {
				h, _ := mistsHandler()
				wisp(h, 20077, name, byte(i))
				openPortal(h, 20077, name, portalCloses)
				checkMists(t, h, portalCloses, greater, rarity)
			})
		}
	}
}

// Other wisps and portals in sight say nothing about the one that the player took.
func TestMistsOfTheRightPortal(t *testing.T) {
	h, _ := mistsHandler()
	wisp(h, 1045, "MISTS_DUO_BLACK", 2)
	wisp(h, 20077, "MISTS_SOLO_BLACK", 1)
	wisp(h, 20078, "MISTS_SOLO_BLACK", 4)
	openPortal(h, 1045, "MISTS_DUO_BLACK", portalCloses)
	openPortal(h, 20077, "MISTS_SOLO_BLACK", portalCloses+5)
	checkMists(t, h, portalCloses, true, "Rare")
}

func TestMistsWithoutTheWisp(t *testing.T) {
	h, _ := mistsHandler()
	openPortal(h, 20077, "MISTS_DUO_BLACK", portalCloses)
	checkMists(t, h, portalCloses, true, "")
}

// The numbers of objects are only good on one map.
func TestMistsWispOfAnotherMap(t *testing.T) {
	h, _ := mistsHandler()
	wisp(h, 20077, "MISTS_SOLO_BLACK", 4)
	enterFrom(h, "4000", "")
	openPortal(h, 20077, "MISTS_DUO_BLACK", portalCloses)
	checkMists(t, h, portalCloses, true, "")
}

func TestMistsPortalSentAgain(t *testing.T) {
	h, _ := mistsHandler()
	wisp(h, 20077, "MISTS_DUO_BLACK", 3)
	openPortal(h, 20077, "MISTS_DUO_BLACK", portalCloses)
	enterFrom(h, "4000", "")
	openPortal(h, 20077, "MISTS_DUO_BLACK", portalCloses)
	checkMists(t, h, portalCloses, true, "Epic")
}

func TestMistsUnknownPortal(t *testing.T) {
	h, _ := mistsHandler()
	wisp(h, 20077, "MISTS_DUO_BLACK", 3)
	openPortal(h, 20077, "MISTS_DUO_BLACK", portalCloses)
	checkMists(t, h, portalCloses+1, false, "")
}

func TestMistsForgetsClosedPortals(t *testing.T) {
	h, now := mistsHandler()
	openPortal(h, 1, "MISTS_DUO_BLACK", portalCloses)
	*now = now.Add(2 * time.Minute)
	openPortal(h, 2, "MISTS_DUO_BLACK", portalCloses+int64(2*time.Minute/100))
	openPortal(h, 3, "", portalCloses+int64(3*time.Minute/100)) // the entrance of a dungeon
	if len(h.mists.open) != 1 || h.mists.open[portalCloses+int64(2*time.Minute/100)] != (mistsKind{greater: true}) {
		t.Errorf("portals = %+v", h.mists.open)
	}
	h.ResetPersistedState()
	if h.mists.open != nil {
		t.Errorf("another server has %+v", h.mists.open)
	}
}

func TestOtherMobsAndEntrancesAreNotOfTheMists(t *testing.T) {
	h, _ := mistsHandler()
	sendEvent(h, events.EventNewMob, photon.MapParams{0: int32(5), 1: int16(300)})
	wisp(h, 6, "KEEPER_DUO", 2)
	openPortal(h, 6, "HELLDUNGEON_DUO", portalCloses)
	openPortal(h, 6, "MISTS_DUO_BLACK", 0)
	if len(h.mists.wisps) != 0 || len(h.mists.open) != 0 {
		t.Errorf("wisps = %+v, portals = %+v", h.mists.wisps, h.mists.open)
	}
}
