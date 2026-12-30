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

var updateDamage = flag.Bool("update-damage", false, "write testdata/damage.json, which the frontend tests read too")

func TestDamageDTO(t *testing.T) {
	got, err := json.MarshalIndent(toDamageDTO([]handlers.Fighter{
		{Name: "Hero", Self: true, Damage: 6000, Healing: 100, Combat: 40 * time.Second, Weapon: "T8_MAIN_SWORD@1"},
		{Name: "Ally", Damage: 3000, Healing: 1505, Overhealing: 495, Combat: 10 * time.Second},
		{Damage: 1000, Combat: 200 * time.Millisecond, Weapon: "#7749"},
		{Name: "Poison", Weapon: "T4_NEW_WEAPON"}, // has no name yet
	}, handlers.DamageSetup{MidMap: true, Self: true, Party: true, Waiting: []string{"Ally"}}, func(unique string) string {
		return map[string]string{"T8_MAIN_SWORD@1": "Elder's Broadsword"}[unique]
	}), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if *updateDamage {
		if err := os.WriteFile("testdata/damage.json", append(got, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/damage.json")
	if err != nil {
		t.Fatal(err)
	}
	// Git checks the file out with CRLF on Windows.
	if strings.TrimSpace(strings.ReplaceAll(string(want), "\r\n", "\n")) != string(got) {
		t.Errorf("damage = %s\nwant %s", got, want)
	}
}

func TestDamage(t *testing.T) {
	sess := newFakeSession(new([]string))
	svc, _, _ := newTestService(t, sess)
	if _, err := svc.GetDamage(); err == nil {
		t.Error("no error before the session exists")
	}
	if svc.ResetDamage() == nil {
		t.Error("no error for a reset before the session exists")
	}
	svc.SetDamageResetOnMap(true) // the page may be faster than the session
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	if !sess.damagePerMap {
		t.Error("the choice from before the start was lost")
	}
	if svc.SetDamageResetOnMap(false); sess.damagePerMap {
		t.Error("the choice did not reach the session")
	}
	sess.setup = handlers.DamageSetup{MidMap: true, Self: true}
	sess.fighters = []handlers.Fighter{{Name: "Hero", Damage: 7, Weapon: "T4_2H_BOW"}}
	if got := must(svc.GetDamage()); len(got.Fighters) != 1 || got.Fighters[0].Damage != 7 || got.Fighters[0].DPS != 0 ||
		got.Fighters[0].Weapon != "T4_2H_BOW" || got.Fighters[0].WeaponName != "item T4_2H_BOW" {
		t.Errorf("damage = %+v", got)
	}
	if err := svc.ResetDamage(); err != nil {
		t.Fatal(err)
	}
	if got, err := json.Marshal(must(svc.GetDamage())); err != nil || string(got) != `{"fighters":[],"setup":{"mid_map":true,"self":true,"party":false,"waiting":[]},"error":""}` {
		t.Errorf("after a reset = %s, %v", got, err)
	}
}
