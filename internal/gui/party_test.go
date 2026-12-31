package gui

import (
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

var updateParty = flag.Bool("update-party", false, "write testdata/party.json, which the frontend tests read too")

func TestPartyDTO(t *testing.T) {
	member := func(name string, self bool, items ...string) handlers.MemberGear {
		return handlers.MemberGear{PartyMember: handlers.PartyMember{Name: name, Self: self}, Items: items}
	}
	ann := member("Ann", false, "T6_2H_BOW@2", "", "#77", "", "", "", "", "UNIQUE_MOUNT", "", "")
	ann.Spells = [][]handlers.GearSpell{0: {{UniqueName: "MULTISHOT", Name: "Multishot"}, {UniqueName: "PASSIVE_BOW"}}, 9: nil}
	ann.Power = handlers.ItemPower{Value: 1248.9, ReadAt: time.Date(2026, 12, 31, 20, 24, 0, 0, time.UTC)}
	got, err := json.MarshalIndent(toPartyDTO([]handlers.MemberGear{
		member("Hero", true, "T8_MAIN_SWORD@1", "T4_OFF_SHIELD", "T4_HEAD_CLOTH_SET1", "T4_ARMOR_CLOTH_SET1", "T4_SHOES_CLOTH_SET1",
			"T4_BAG", "T4_CAPE", "T3_MOUNT_HORSE", "T4_POTION_HEAL", "T7_MEAL_OMELETTE@3"),
		ann,
		member("", false),
	}, func(unique string) string {
		return map[string]string{"T8_MAIN_SWORD@1": "Elder's Broadsword", "T6_2H_BOW@2": "Master's Bow", "#77": "wrong"}[unique]
	}), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if *updateParty {
		if err := os.WriteFile("testdata/party.json", append(got, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/party.json")
	if err != nil {
		t.Fatal(err)
	}
	// Git checks the file out with CRLF on Windows.
	if strings.TrimSpace(strings.ReplaceAll(string(want), "\r\n", "\n")) != string(got) {
		t.Errorf("party = %s\nwant %s", got, want)
	}
}

func TestGetParty(t *testing.T) {
	sess := newFakeSession(new([]string))
	svc, _, _ := newTestService(t, sess)
	if _, err := svc.GetParty(); err == nil {
		t.Error("no error before the session exists")
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	if got, err := json.Marshal(must(svc.GetParty())); err != nil || string(got) != `{"members":[],"unknown":false,"error":""}` {
		t.Errorf("without a party = %s, %v", got, err)
	}
	sess.partyUnknown = true
	if !must(svc.GetParty()).Unknown {
		t.Error("the page does not know that there is a party")
	}
	sess.gear = []handlers.MemberGear{{PartyMember: handlers.PartyMember{Name: "Hero"}, Items: []string{"T4_BAG"}}}
	if got := must(svc.GetParty()); len(got.Members) != 1 || got.Members[0].Gear[0].Name != "item T4_BAG" {
		t.Errorf("party = %+v", got)
	}
}
