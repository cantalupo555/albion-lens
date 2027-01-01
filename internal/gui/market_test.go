package gui

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/items"
)

func TestSearchItems(t *testing.T) {
	sess := newFakeSession(new([]string))
	svc, _, _ := newTestService(t, sess)
	if _, err := svc.SearchItems("bag", "", 0, -1); err == nil {
		t.Error("no error before the session exists")
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	if got, err := json.Marshal(must(svc.SearchItems("x", "", 0, -1))); err != nil || string(got) != `{"items":[],"more":false}` {
		t.Errorf("nothing found = %s, %v", got, err)
	}
	for i := range maxFoundItems {
		sess.found = append(sess.found, items.ItemInfo{UniqueName: fmt.Sprintf("T4_%d", i)})
	}
	if got, err := json.Marshal(FoundItemsDTO{Items: must(svc.SearchItems("bag", "", 0, -1)).Items[:1]}); err != nil ||
		string(got) != `{"items":[{"item":"T4_0","name":"item T4_0"}],"more":false}` {
		t.Errorf("one found = %s, %v", got, err)
	}
	got := must(svc.SearchItems("bag", "bags", 4, 1))
	if len(got.Items) != maxFoundItems || got.More || got.Items[1] != (FoundItemDTO{"T4_1", "item T4_1"}) {
		t.Errorf("found = %+v", got)
	}
	if want := (items.Query{Text: "bag", Category: "bags", Tier: 4, Enchantment: 1}); sess.searched != want {
		t.Errorf("searched %+v, want %+v", sess.searched, want)
	}
	sess.found = append(sess.found, items.ItemInfo{UniqueName: "T5_BAG"})
	if got := must(svc.SearchItems("bag", "", 0, -1)); len(got.Items) != maxFoundItems || !got.More ||
		got.Items[0].Item != "T4_0" || got.Items[maxFoundItems-1].Item != fmt.Sprintf("T4_%d", maxFoundItems-1) {
		t.Errorf("%d items, more %v: %+v", len(got.Items), got.More, got.Items)
	}
}

func TestGetMarketCategories(t *testing.T) {
	sess := newFakeSession(new([]string))
	svc, _, _ := newTestService(t, sess)
	if _, err := svc.GetMarketCategories(); err == nil {
		t.Error("no error before the session exists")
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	check := func(want string) {
		t.Helper()
		if got, err := json.Marshal(must(svc.GetMarketCategories())); err != nil || string(got) != want {
			t.Errorf("categories = %s, %v, want %s", got, err, want)
		}
	}
	check("[]")
	sess.categories = []gamedata.Category{{ID: "a", Name: "A", Subs: []gamedata.Category{{ID: "a/b", Name: "B"}}}}
	check(`[{"id":"a","name":"A","subs":[{"id":"a/b","name":"B","subs":[]}]}]`)
}
