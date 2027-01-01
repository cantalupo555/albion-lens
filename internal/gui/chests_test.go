package gui

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

func TestSnapshotCountsTheChests(t *testing.T) {
	h := seedSnapshotHandler(t)
	h.LoadGameData(&gamedata.Data{Sources: map[string]string{"KEEPER_SOLO_CHEST_RARE": "Rare Chest"}})
	snap := BuildSnapshot(&fakeSnapshotSource{handler: h})
	want := []ChestCountDTO{{ChestKindDTO{Name: "Rare Chest", Rarity: "Rare"}, 1}}
	if got := snap.RecentRuns[0].Chests; !reflect.DeepEqual(got, want) {
		t.Errorf("finished = %+v", got)
	}
	openChest(h)
	if got := BuildSnapshot(&fakeSnapshotSource{handler: h}).ActiveDungeon.Chests; !reflect.DeepEqual(got, want) {
		t.Errorf("active = %+v", got)
	}

	name := func(from string) string { return "Chest " + from }
	got := countChests([]handlers.RunChest{
		{Name: "A", Rarity: 0}, {Name: "B", Rarity: 3}, {Name: "A", Rarity: 0}, {Name: "A", Rarity: 1},
		{Name: "A_BOSS", Rarity: -1}, {Name: "B", Rarity: 4},
	}, name)
	want = []ChestCountDTO{
		{ChestKindDTO{Name: "Chest A", Rarity: "Common"}, 2}, {ChestKindDTO{Name: "Chest B", Rarity: "Legendary"}, 1},
		{ChestKindDTO{Name: "Chest A", Rarity: "Uncommon"}, 1}, {ChestKindDTO{Name: "Chest A_BOSS", Boss: true}, 1},
		{ChestKindDTO{Name: "Chest B"}, 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("counts = %+v", got)
	}
}

func TestGetRunChests(t *testing.T) {
	sess := newFakeSession(new([]string))
	svc, _, _ := newTestService(t, sess)
	entered := time.Date(2026, 12, 30, 21, 46, 25, 239089276, time.UTC)
	if _, err := svc.GetRunChests(entered); err == nil {
		t.Error("no error before the session exists")
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	sess.chests = []handlers.RunChest{
		{Name: "SOLO_CHEST_BOSS", Rarity: 1, OpenedAt: entered, Items: []handlers.RunItem{
			{Item: "T4_RUNE", Amount: 3}, {Item: "T1_WOOD", Amount: 1, Value: 9999}, {Item: "T4_SOUL", Amount: 2, Value: 1555734}, {Item: "T4_BAG", Quality: 2, Amount: 1, Value: 201432935, BlackMarket: 230154812},
		}},
		{Name: "SOLO_CHEST", OpenedAt: entered},
	}
	got, err := json.Marshal(must(svc.GetRunChests(entered)))
	want := `[{"name":"source SOLO_CHEST_BOSS","rarity":"Uncommon","boss":true,"opened_at":"2026-12-30T21:46:25.239089276Z","items":[` +
		`{"item":"T4_BAG","item_name":"item T4_BAG","quality":2,"amount":1,"value":20143,"valued":true,"black_market":23015},` +
		`{"item":"T4_SOUL","item_name":"item T4_SOUL","quality":0,"amount":2,"value":155,"valued":true,"black_market":0},` +
		`{"item":"T4_RUNE","item_name":"item T4_RUNE","quality":0,"amount":3,"value":0,"valued":false,"black_market":0},` +
		`{"item":"T1_WOOD","item_name":"item T1_WOOD","quality":0,"amount":1,"value":0,"valued":true,"black_market":0}]},` +
		`{"name":"source SOLO_CHEST","rarity":"Common","boss":false,"opened_at":"2026-12-30T21:46:25.239089276Z","items":[]}]`
	if err != nil || string(got) != want || !sess.chestsOf.Equal(entered) {
		t.Errorf("chests of %v = %s, %v", sess.chestsOf, got, err)
	}
	if sess.chests = nil; must(svc.GetRunChests(entered)) == nil {
		t.Error("null for a run without chests")
	}
}
