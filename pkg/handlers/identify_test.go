package handlers

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// midMap is a start in the middle of a map, with the last totals of earlier runs.
func midMap(t *testing.T, saved map[string]int64) *AlbionHandler {
	t.Helper()
	before := NewAlbionHandler()
	before.nowFunc = func() time.Time { return fameDay1 }
	for name, total := range saved {
		joinAs(before, name)
		sendFame(before, total, 0)
	}
	path := filepath.Join(t.TempDir(), "fame-history.json")
	if err := before.SaveFameHistory(path); err != nil {
		t.Fatal(err)
	}
	h := NewAlbionHandler()
	h.nowFunc = func() time.Time { return fameDay1.Add(time.Hour) }
	if err := h.LoadFameHistory(path); err != nil {
		t.Fatal(err)
	}
	return h
}

func profileOf(name string, total int64) photon.MapParams {
	p := profileParams(name)
	p[7] = total * 10000
	return p
}

func TestIdentifyByFame(t *testing.T) {
	saved := map[string]int64{"Hero": 5_000_000, "Alt": 700_000, "TwinA": 800_000, "TwinB": 800_000, "New": 3000}
	for name, c := range map[string]struct {
		total, gained int64
		want          string
	}{
		"gain after the saved total": {5_000_400, 400, "Hero"},
		"another character":          {700_250, 250, "Alt"},
		"only the total":             {5_000_000, 0, "Hero"},
		"played while closed":        {5_100_000, 400, ""},
		"one fame apart":             {5_000_401, 400, ""},
		"two with the same total":    {800_100, 100, ""},
		"too little fame to tell":    {3100, 100, ""},
	} {
		h := midMap(t, saved)
		sendFame(h, c.total, c.gained)
		if got := h.GetLocalPlayer(); got != c.want {
			t.Errorf("%s: player = %q, want %q", name, got, c.want)
		}
	}
}

func TestIdentifiedGainCounts(t *testing.T) {
	h := midMap(t, map[string]int64{"Hero": 5_000_000})
	// The harvest ends just before the gain that tells who we are, and is not lost.
	sendEvent(h, events.EventHarvestFinished, photon.MapParams{5: int64(3)})
	sendFame(h, 5_000_400, 400)
	sendFame(h, 5_000_900, 500)
	checkFame(t, h, "Hero", 5_000_000, 5_000_900, map[string]FameDay{
		"2026-12-27": {Total: 5_000_900, Gained: 900, Gathering: 400},
	})
	joinAs(h, "Alt") // the game has the last word
	if got := h.GetLocalPlayer(); got != "Alt" {
		t.Errorf("player after a map change = %q", got)
	}
}

func TestIdentifyByProfile(t *testing.T) {
	saved := map[string]int64{"Hero": 5_000_000}
	for name, c := range map[string]struct {
		do   func(h *AlbionHandler)
		want string
	}{
		"saved total": {func(h *AlbionHandler) {
			openProfile(h, profileOf("Hero", 5_000_000))
		}, "Hero"},
		"profile of someone else": {func(h *AlbionHandler) {
			openProfile(h, profileOf("Stranger", 5_000_000))
		}, ""},
		"played while closed": {func(h *AlbionHandler) {
			openProfile(h, profileOf("Hero", 5_100_000))
		}, ""},
		"gain, then profile": {func(h *AlbionHandler) {
			sendFame(h, 9_000_400, 400)
			openProfile(h, profileOf("Stranger", 8_000_000))
			openProfile(h, profileOf("Unseen", 9_000_400))
		}, "Unseen"},
		"profile, then gain": {func(h *AlbionHandler) {
			openProfile(h, profileOf("Unseen", 9_000_000))
			openProfile(h, profileOf("Stranger", 8_000_000))
			sendFame(h, 9_000_400, 400)
		}, "Unseen"},
		"too little fame to tell": {func(h *AlbionHandler) {
			sendFame(h, 3000, 100)
			openProfile(h, profileOf("Stranger", 3000))
		}, ""},
		"already known": {func(h *AlbionHandler) {
			joinAs(h, "Hero")
			sendFame(h, 9_000_400, 400)
			openProfile(h, profileOf("Stranger", 9_000_400))
		}, "Hero"},
	} {
		h := midMap(t, saved)
		c.do(h)
		if got := h.GetLocalPlayer(); got != c.want {
			t.Errorf("%s: player = %q, want %q", name, got, c.want)
		}
	}
}

func TestSeenProfilesAreBounded(t *testing.T) {
	h := NewAlbionHandler()
	for i := range int64(3 * maxSeenProfiles) {
		openProfile(h, profileOf(string(rune('A'+i)), 1_000_000+i))
		if n := len(h.seenProfiles); n == 0 || n > maxSeenProfiles {
			t.Fatalf("%d profiles kept after %d", n, i+1)
		}
	}
	joinAs(h, "Hero")
	if len(h.seenProfiles) != 0 {
		t.Error("profiles kept after the character is known")
	}
}

// The profile has the number of the local player, also when it is of someone else.
func TestProfileTellsTheLocalObject(t *testing.T) {
	h := NewAlbionHandler()
	openProfile(h, profileOf("Stranger", 8_000_000))
	h.OnEvent(byte(events.EventHealthUpdate), photon.MapParams{
		0: int64(9), 2: float32(-100), 3: float32(500), 6: int64(763114),
		events.ParamEventCode: int16(events.EventHealthUpdate),
	})
	if got := h.Fighters(); len(got) != 1 || !got[0].Self || got[0].Damage != 100 {
		t.Errorf("fighters = %+v", got)
	}
}

// pickUpSilver is a pickup by taker, as the game sends it to everyone near.
func pickUpSilver(h *AlbionHandler, taker int64, names ...string) {
	for _, name := range names {
		h.OnEvent(0, photon.MapParams{
			0: taker, 2: name, 3: true, 5: int64(461_295),
			events.ParamEventCode: int16(events.EventOtherGrabbedLoot),
		})
	}
}

// newBalance comes only to the owner of the silver.
func newBalance(h *AlbionHandler, object int64) {
	h.OnEvent(0, photon.MapParams{
		0: object, 1: int64(63_298_584_295), 2: int64(1_500_000),
		events.ParamEventCode: int16(events.EventUpdateMoney),
	})
}

func TestIdentifyBySilver(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(h *AlbionHandler, wait func(time.Duration))
		want string
	}{
		"own pickup": {func(h *AlbionHandler, _ func(time.Duration)) {
			pickUpSilver(h, 7, "Hero")
			newBalance(h, 7)
		}, "Hero"},
		"someone else's pickup": {func(h *AlbionHandler, _ func(time.Duration)) {
			pickUpSilver(h, 8, "Stranger")
		}, ""},
		"share of what a friend picked up": {func(h *AlbionHandler, _ func(time.Duration)) {
			pickUpSilver(h, 8, "Friend")
			newBalance(h, 7)
		}, ""},
		"shared with a friend": {func(h *AlbionHandler, _ func(time.Duration)) {
			pickUpSilver(h, 7, "Friend", "Hero")
			newBalance(h, 7)
		}, ""},
		"alone after a shared one": {func(h *AlbionHandler, _ func(time.Duration)) {
			pickUpSilver(h, 7, "Friend", "Hero")
			newBalance(h, 7)
			pickUpSilver(h, 7, "Hero")
			newBalance(h, 7)
		}, "Hero"},
		"a stranger just before": {func(h *AlbionHandler, _ func(time.Duration)) {
			pickUpSilver(h, 8, "Stranger")
			pickUpSilver(h, 7, "Hero")
			newBalance(h, 7)
		}, "Hero"},
		"balance much later": {func(h *AlbionHandler, wait func(time.Duration)) {
			pickUpSilver(h, 7, "Hero")
			wait(silverNamesWait)
			newBalance(h, 7)
		}, ""},
		"an old pickup with another name": {func(h *AlbionHandler, wait func(time.Duration)) {
			pickUpSilver(h, 7, "Friend")
			wait(silverNamesWait)
			pickUpSilver(h, 7, "Hero")
			newBalance(h, 7)
		}, "Hero"},
		"an item instead of silver": {func(h *AlbionHandler, _ func(time.Duration)) {
			h.OnEvent(0, photon.MapParams{
				0: int64(7), 1: "Chest", 2: "Hero", 4: int32(1), 5: int32(1),
				events.ParamEventCode: int16(events.EventOtherGrabbedLoot),
			})
			newBalance(h, 7)
		}, ""},
		"already known": {func(h *AlbionHandler, _ func(time.Duration)) {
			joinAs(h, "Alt")
			pickUpSilver(h, 7, "Hero")
			newBalance(h, 7)
		}, "Alt"},
	} {
		h := NewAlbionHandler()
		now := fameDay1
		h.nowFunc = func() time.Time { return now }
		c.do(h, func(d time.Duration) { now = now.Add(d) })
		if got := h.GetLocalPlayer(); got != c.want {
			t.Errorf("%s: player = %q, want %q", name, got, c.want)
		}
	}
}

// The balance tells which number is ours, so our hits count even without a name.
func TestBalanceTellsTheLocalObject(t *testing.T) {
	h := NewAlbionHandler()
	newBalance(h, 7)
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	if h.localObject != 7 {
		t.Errorf("local object = %d, want 7", h.localObject)
	}
}

func TestIdentifyByParty(t *testing.T) {
	hero, ann, bob, stranger := testGUID(1), testGUID(2), testGUID(3), testGUID(4)
	now := time.Now()
	list := func(h *AlbionHandler) {
		sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(ann, hero, bob), 9: []string{"Ann", "Hero", "Bob"}})
	}
	onMap := func(guids ...[]byte) func(*AlbionHandler) {
		return func(h *AlbionHandler) {
			sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: guidList(guids...)})
		}
	}
	role := func(guid []byte) func(*AlbionHandler) {
		return func(h *AlbionHandler) { sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{1: guid}) }
	}
	later := func(h *AlbionHandler) { h.nowFunc = func() time.Time { return now.Add(ownMemberWait) } }
	known := func(name string) func(*AlbionHandler) {
		return func(h *AlbionHandler) { h.identified(name) }
	}
	unnamed := func(h *AlbionHandler) {
		sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(ann, hero)})
	}
	seen := func(h *AlbionHandler) { h.party.learnName(string(stranger), "Stranger") }
	for _, tt := range []struct {
		name  string
		steps []func(*AlbionHandler)
		want  string
		guid  []byte
	}{
		{"alone on the map", []func(*AlbionHandler){list, onMap(hero)}, "Hero", hero},
		{"alone, and another comes", []func(*AlbionHandler){list, onMap(hero), role(ann)}, "Hero", hero},
		{"with others on the map", []func(*AlbionHandler){list, onMap(ann, hero), role(hero), role(ann)}, "Hero", hero},
		{"others on the map and no role", []func(*AlbionHandler){list, onMap(ann, hero)}, "", nil},
		{"a role before the map", []func(*AlbionHandler){list, role(ann)}, "", nil},
		{"a new list starts over", []func(*AlbionHandler){list, onMap(ann, hero), list, role(ann)}, "", nil},
		{"no list", []func(*AlbionHandler){onMap(hero), role(ann)}, "", nil},
		{"too late", []func(*AlbionHandler){list, later, onMap(ann)}, "", nil},
		{"a role too late", []func(*AlbionHandler){list, onMap(ann, hero), later, role(ann)}, "", nil},
		{"not in the list", []func(*AlbionHandler){list, onMap(stranger)}, "", nil},
		{"a player seen on the map, not in the list", []func(*AlbionHandler){seen, list, onMap(stranger)}, "", nil},
		{"the first role is of someone else", []func(*AlbionHandler){list, onMap(ann, hero), role(stranger), role(ann)}, "", nil},
		{"without a name", []func(*AlbionHandler){unnamed, onMap(hero)}, "", nil},
		{"name already known", []func(*AlbionHandler){known("Hero"), list, onMap(hero)}, "Hero", hero},
		{"another name already known", []func(*AlbionHandler){known("Ann"), list, onMap(hero)}, "Ann", nil},
	} {
		h := NewAlbionHandler()
		h.nowFunc = func() time.Time { return now }
		for _, step := range tt.steps {
			step(h)
		}
		if got := h.GetLocalPlayer(); got != tt.want {
			t.Errorf("%s: player = %q, want %q", tt.name, got, tt.want)
		}
		if got := h.party.localGUID; got != string(tt.guid) {
			t.Errorf("%s: user id = %x, want %x", tt.name, got, tt.guid)
		}
	}

	// A map that loaded tells it better.
	h := NewAlbionHandler()
	joinLocal(h, "Ann", ann)
	list(h)
	onMap(hero)(h)
	if got := h.GetLocalPlayer(); got != "Ann" || h.party.localGUID != string(ann) {
		t.Errorf("player = %q after a map told Ann", got)
	}
}

func TestDamageSetupAfterIdentifyByParty(t *testing.T) {
	now := time.Now()
	fixed := func() time.Time { return now } // a slow machine must not run out of time
	h := NewAlbionHandler()
	h.nowFunc = fixed
	hero, ann := testGUID(1), testGUID(2)
	for _, guid := range [][]byte{hero, nil} { // the map may not tell the user id
		h := NewAlbionHandler()
		h.nowFunc = fixed
		sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(hero, ann), 9: []string{"Hero", "Ann"}})
		sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: guidList(hero)})
		joinLocal(h, "Hero", guid)
		if got := h.DamageSetup(); got.MidMap {
			t.Errorf("setup = %+v after a map with user id %x, want nothing missing", got, guid)
		}
	}
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(hero, ann), 9: []string{"Hero", "Ann"}})
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: guidList(hero)})
	if got := h.DamageSetup(); !got.MidMap || got.Self || !got.Party || len(got.Waiting) != 1 || got.Waiting[0] != "Ann" {
		t.Errorf("setup = %+v, want our number and Ann still missing", got)
	}
	joinLocal(h, "Hero", hero)
	if got := h.DamageSetup(); got.MidMap {
		t.Errorf("setup = %+v after a map loaded, want nothing missing", got)
	}
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(hero, ann), 9: []string{"Hero", "Ann"}})
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: guidList(hero)})
	if got := h.DamageSetup(); got.MidMap {
		t.Errorf("setup = %+v after another party, want nothing missing", got)
	}
}
