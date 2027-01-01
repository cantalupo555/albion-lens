// Package gametest makes a tiny installed game for tests.
package gametest

import (
	"bytes"
	"compress/gzip"
	"crypto/cipher"
	"crypto/des"
	"os"
	"path/filepath"
	"testing"
)

// The files of the game. The parts are the odd cases of the real ones.
const (
	Items = `<?xml version="1.0" encoding="utf-8"?>
<items>
  <shopcategories>
    <shopcategory id="weapons"><shopsubcategory id="bow" /></shopcategory>
    <shopcategory id="bags"><shopsubcategory id="bags" /></shopcategory>
    <shopcategory id="crafting">
      <shopsubcategory id="refinedresources"><shopsubcategory2 id="planks" /><shopsubcategory2 id="metalbars" /></shopsubcategory>
      <shopsubcategory id="tokens" />
      <shopsubcategory id="nameless" />
    </shopcategory>
  </shopcategories>
  <!-- <simpleitem uniquename="T1_COMMENTED" /> -->
  <hideoutitem uniquename="UNIQUE_HIDEOUT" />
  <equipmentitem uniquename="T4_BAG" enchantmentlevel="0" showinmarketplace="true" shopcategory="bags" shopsubcategory1="bags">
    <craftingrequirements><craftresource uniquename="T4_LEATHER" /></craftingrequirements>
    <enchantments>
      <enchantment enchantmentlevel="1"><craftresource uniquename="T4_RUNE" /></enchantment>
      <enchantment enchantmentlevel="2" />
    </enchantments>
  </equipmentitem>
  <simpleitem uniquename="T4_PLANKS_LEVEL1" enchantmentlevel="1" shopcategory="crafting" shopsubcategory1="refinedresources" shopsubcategory2="planks" />
  <journalitem uniquename="T8_JOURNAL_FISHING" shopcategory="crafting" shopsubcategory1="nameless" />
  <simpleitem uniquename="QUESTITEM_MAP" shopcategory="crafting" shopsubcategory1="tokens" showinmarketplace="false" namelocatag="@EXPEDITION_TOKEN" descvariable0="@LEVEL_3" descvariable1="North" />
  <simpleitem uniquename="T4_ARTEFACT_BOW" descvariable0="@ITEMS_T4_BAG" />
  <simpleitem uniquename="T5_NAMELESS_THING" shopcategory="weapons" shopsubcategory1="bow" />
</items>`
	Mobs = `<?xml version="1.0"?>
<Mobs>
  <Mob uniquename="T5_MOB_KEEPER" tier="5"><Loot><Mob uniquename="NESTED" /></Loot></Mob>
  <Mob uniquename="T4_MOB_RD_UNDEAD" tier="4" hitpointsmax="994" namelocatag="@mob_undead" />
</Mobs>`
	Localization = `<?xml version="1.0"?>
<tmx><body>
  <tu tuid="@ITEMS_UNIQUE_HIDEOUT"><tuv xml:lang="DE-DE"><seg>Versteck</seg></tuv><tuv xml:lang="EN-US"><seg>Hideout Kit</seg></tuv><tuv xml:lang="FR-FR"><seg>Kit</seg></tuv></tu>
  <tu tuid="@items_t4_bag"><tuv xml:lang="EN-US"><seg>Adept's Bag</seg></tuv></tu>
  <tu tuid="@ITEMS_T4_PLANKS_LEVEL1"><tuv xml:lang="EN-US"><seg>Pine &amp; Planks</seg></tuv></tu>
  <tu tuid="@ITEMS_T8_JOURNAL_FISHING_FULL"><tuv xml:lang="EN-US"><seg>Journal (Full)</seg></tuv></tu>
  <tu tuid="@EXPEDITION_TOKEN"><tuv xml:lang="EN-US"><seg>Map (Lvl. {0}) - {1}</seg></tuv></tu>
  <tu tuid="@MARKETPLACEGUI_ROLLOUT_SHOPCATEGORY_WEAPONS"><tuv xml:lang="EN-US"><seg>Weapons</seg></tuv></tu>
  <tu tuid="@MARKETPLACEGUI_ROLLOUT_SHOPCATEGORY_BAGS"><tuv xml:lang="EN-US"><seg>Bags</seg></tuv></tu>
  <tu tuid="@MARKETPLACEGUI_ROLLOUT_SHOPSUBCATEGORY_BAGS"><tuv xml:lang="EN-US"><seg>Bag</seg></tuv></tu>
  <tu tuid="@MARKETPLACEGUI_ROLLOUT_SHOPCATEGORY_CRAFTING"><tuv xml:lang="EN-US"><seg>Crafting</seg></tuv></tu>
  <tu tuid="@MARKETPLACEGUI_ROLLOUT_SHOPSUBCATEGORY_REFINEDRESOURCES"><tuv xml:lang="EN-US"><seg>Refined</seg></tuv></tu>
  <tu tuid="@MARKETPLACEGUI_ROLLOUT_SHOPSUBCATEGORY_PLANKS"><tuv xml:lang="EN-US"><seg>Planks</seg></tuv></tu>
  <tu tuid="@MARKETPLACEGUI_ROLLOUT_SHOPSUBCATEGORY_METALBARS"><tuv xml:lang="EN-US"><seg>Bars</seg></tuv></tu>
  <tu tuid="@MARKETPLACEGUI_ROLLOUT_SHOPSUBCATEGORY_TOKENS"><tuv xml:lang="EN-US"><seg>Tokens</seg></tuv></tu>
  <tu tuid="@RANK_1_MALE"><tuv xml:lang="EN-US"><seg>Footman</seg></tuv></tu>
  <tu tuid="@RANK_1_FEMALE"><tuv xml:lang="DE-DE"><seg>Soldatin</seg></tuv><tuv xml:lang="EN-US"><seg>Footwoman</seg></tuv></tu>
  <tu tuid="@RANK_2_MALE"><tuv xml:lang="EN-US"><seg>Paladin</seg></tuv></tu>
  <tu tuid="@RANK_2_FEMALE"><tuv xml:lang="EN-US"><seg>Paladin</seg></tuv></tu>
  <tu tuid="@RANK_3_FEMALE"><tuv xml:lang="EN-US"><seg>Paragon</seg></tuv></tu>
  <tu tuid="@RANK_1_CAERLEON"><tuv xml:lang="EN-US"><seg>Thug</seg></tuv></tu>
  <tu tuid="@MISTCITY_1"><tuv xml:lang="EN-US"><seg>Neutral</seg></tuv></tu>
  <tu tuid="@MISTCITY_2"><tuv xml:lang="EN-US"><seg>Accepted</seg></tuv></tu>
  <tu tuid="@DRAGONS_1"><tuv xml:lang="EN-US"><seg>Novice</seg></tuv></tu>
  <tu tuid="@MOB_T5_MOB_KEEPER"><tuv xml:lang="EN-US"><seg>Keeper</seg></tuv></tu>
  <tu tuid="@MOB_UNDEAD"><tuv xml:lang="EN-US"><seg>Undead Archer</seg></tuv></tu>
  <tu tuid="@LOOTCHEST_NAME_STANDARD"><tuv xml:lang="EN-US"><seg>Common Chest</seg></tuv></tu>
  <tu tuid="@SPELLS_WHIRLWIND"><tuv xml:lang="EN-US"><seg>Whirlwind</seg></tuv></tu>
  <tu tuid="@SPELLS_PASSIVE_STRONG"><tuv xml:lang="EN-US"><seg>Strong</seg></tuv></tu>
  <tu tuid="@LEVEL_3"><tuv xml:lang="EN-US"><seg>3</seg></tuv></tu>
  <tu tuid="@ITEMS_T4_ARTEFACT_BOW"><tuv xml:lang="EN-US"><seg>Carved Bone</seg></tuv></tu>
</body></tmx>`
	World = `<?xml version="1.0"?>
<world><clusters>
  <cluster id="3005" file="3005_CTY_HL_AUTO_T7_NON.cluster.xml" displayname="Caerleon Market" type="PLAYERCITY">
    <exits><cluster id="9999" /></exits>
  </cluster>
  <cluster id="9999" file="9999_WRL_MN_AUTO_T6_KPR_ROY.cluster.xml" displayname="New Peak" type="OPENPVP_RED" />
  <cluster id="9998" file="9998_WRL_FR_AUTO_T5_KPR_OUT_Q1.cluster.xml" displayname="New Forest" type="OPENPVP_BLACK_1" />
  <cluster id="9997" file="9997_WRL_FR_AUTO_T5_KPR_ROY.cluster.xml" displayname="Calm Forest" type="OPENPVP_YELLOW" />
  <cluster id="TNL-001" file="TNL-001_RDS_RO_AUTO_T4_AVA_AVA.cluster.xml" displayname="Renamed Road" type="TUNNEL" />
  <cluster id="NEW-MIST" file="NEW-MIST_WRL_MI_GREEN_T6_UND_MIS.cluster.xml" displayname="New Mist" type="MISTS" />
  <cluster id="5100" file="5100_WRL_MI_GREEN_T6_UND_MIS.cluster.xml" displayname="Brecilien Weald" type="OPENPVP_RED" />
  <cluster id="NEW-EXP" file="NEW-EXP_EXP_FR_GREEN_T6_KPR.cluster.xml" displayname="New Expedition" type="EXPEDITION" />
</clusters></world>`
	Challenges = `<?xml version="1.0"?>
<personalseasons>
  <rewardresettime timestampref="0UTC" />
  <personalseason uniquename="ADCSEASON_01" activemonth="1"><psptrackers>
    <psptracker uniquename="PSPTRACKER_DAILY_01" type="daily"><rewardtrigger psp="1200" /></psptracker>
    <psptracker uniquename="PSPTRACKER_MAIN_01" type="main"><rewardtrigger psp="600000" /></psptracker>
    <psptracker uniquename="PSPTRACKER_SECONDARY_01" type="secondary"><rewardtrigger psp="150000" /><rewardtrigger psp="700000" /></psptracker>
  </psptrackers></personalseason>
  <personalseason uniquename="ADCSEASON_12" activemonth="12"><psptrackers>
    <psptracker uniquename="PSPTRACKER_MAIN_01" type="main"><rewardtrigger psp="100000" /><rewardtrigger psp="500000" /></psptracker>
    <psptracker uniquename="PSPTRACKER_DAILY_01" type="daily"><rewardtrigger psp="1000" /><rewardtrigger psp="400" /></psptracker>
  </psptrackers></personalseason>
</personalseasons>`
	Factions = `<?xml version="1.0"?>
<factionwarfare>
  <factions><faction flagging="Mountain" /><rank minstanding="5" /></factions>
  <factionstanding max="7500000">
    <rank minstanding="0">
      <byfaction faction="Mountain" maletitle="@rank_1_male" femaletitle="@rank_1_female" />
      <byfaction faction="Caerleon" maletitle="@RANK_1_CAERLEON" femaletitle="@RANK_1_UNKNOWN" />
    </rank>
    <rank minstanding="1400000"><byfaction faction="Mountain" maletitle="@RANK_2_MALE" femaletitle="@RANK_2_FEMALE" /></rank>
    <rank minstanding="2000000">
      <byfaction faction="Mountain" maletitle="@RANK_3_UNKNOWN" femaletitle="@RANK_3_FEMALE" />
      <byfaction faction="Caerleon" maletitle="@RANK_3_UNKNOWN" />
    </rank>
  </factionstanding>
  <weekly><rank minstanding="6" /><dailyrewards><rewardtrigger pointrequirement="7" /></dailyrewards></weekly>
  <factioncampaign>
    <dailyrewards>
      <rewardtrigger pointrequirement="2500" /><rewardtrigger pointrequirement="1250" />
      <rewardtrigger pointrequirement="5000" /><rewardtrigger />
    </dailyrewards>
    <campaignrewards><rewardtrigger pointrequirement="25000" /></campaignrewards>
  </factioncampaign>
</factionwarfare>`
	Standings = `<?xml version="1.0"?>
<standings>
  <standing type="mistcity" max="10000000">
    <rank minstanding="0" title="@MISTCITY_1" /><rank minstanding="50000" title="@mistcity_2" />
  </standing>
  <standing type="dragons" max="10000000"><rank minstanding="0" title="@DRAGONS_1" /><rank minstanding="50000" title="@DRAGONS_UNKNOWN" /></standing>
  <standing><rank minstanding="7" title="@DRAGONS_1" /></standing>
</standings>`
	Chests = `<?xml version="1.0"?>
<LootChests>
  <RareStateMappings><RareState name="standard" rarity="0" /></RareStateMappings>
  <LootChest uniquename="KEEPER_SOLO_CHEST_STANDARD" namelocatag="@lootchest_name_standard"><LootChest uniquename="NESTED" namelocatag="@LEVEL_3" /></LootChest>
  <LootChest uniquename="KEEPER_SOLO_CHEST_NAMELESS" namelocatag="@LOOTCHEST_UNKNOWN" />
  <LootChest uniquename="KEEPER_SOLO_CHEST_OLD" />
  <LootChest namelocatag="@LOOTCHEST_NAME_STANDARD" />
  <LootChestSpawnpointPersonal uniquename="SPAWN" namelocatag="@LEVEL_3" />
</LootChests>`
	Dungeons = `<?xml version="1.0"?>
<randomdungeons><DifficultyLevels>
  <difficultygroup name="default">
    <difficulty level="0" mobmodifier="NONE" /><difficulty level="1" mobmodifier="DUNGEON_01" /><difficulty level="2" mobmodifier="DUNGEON_02" />
  </difficultygroup>
  <difficultygroup name="mists"><difficulty level="1" mobmodifier="MISTS_01" /><difficulty level="3" mobmodifier="MISTS_01" /></difficultygroup>
</DifficultyLevels></randomdungeons>`
	Settings = `<?xml version="1.0"?>
<gamedata><ClusterDangerBonusTypes>
  <ClusterDangerBonus type="black1" /><ClusterDangerBonus type="black2" mobbuff="ZONE_Q2" />
  <ClusterDangerBonus type="dragon" mobbuff="MISTS_01" /><Other type="black3" mobbuff="MISTS_01" />
</ClusterDangerBonusTypes>
<PremiumPackages><PremiumPackage days="30" goldcost="3750" /><PremiumPackage days="90" goldcost="10500" /></PremiumPackages></gamedata>`
	Spells = `<?xml version="1.0"?>
<spells>
  <activespell uniquename="DUNGEON_01"><buffovertime type="hitpointsmaxbonus" value="0.25" /><buffovertime type="bonusdamagevsplayers" value="0.9" /></activespell>
  <activespell uniquename="DUNGEON_02"><buffovertime type="hitpointsmaxbonus" value="0.5" /></activespell>
  <activespell uniquename="MISTS_01"><buffovertime type="hitpointsmaxbonus" value="0.7" /></activespell>
  <activespell uniquename="ZONE_Q2"><mobdamagemodifier value="1.9" /><mobhealthmodifier value="1.125"><not /></mobhealthmodifier><mobhealthmodifier /><buffovertime type="hitpointsmaxbonus" value="much" /></activespell>
  <colortag uniquename="damage"><channelingspell /></colortag>
  <activespell uniquename="WHIRLWIND"><channelingspell /></activespell>
  <passivespell uniquename="PASSIVE_SWORD" namelocatag="@spells_passive_strong"><other><channelingspell /></other></passivespell>
  <togglespell uniquename="NAMELESS" />
</spells>`
)

// Write puts the game's files in folder, encrypted as the game does. Changes
// replace the content of a file, by its name without extension.
func Write(t testing.TB, folder string, changes map[string]string) {
	t.Helper()
	for name, content := range map[string]string{
		"items": Items, "mobs": Mobs, "localization": Localization, "cluster/world": World, "personalseasons": Challenges, "factionwarfare": Factions, "standings": Standings, "lootchests": Chests,
		"randomdungeons": Dungeons, "gamedata": Settings, "spells": Spells,
	} {
		if change, ok := changes[name]; ok {
			content = change
		}
		path := filepath.Join(folder, filepath.FromSlash(name)+".bin")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, encrypt(t, content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Isolate keeps the app's data and cache out of the real folders.
func Isolate(t testing.TB) {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "XDG_DATA_HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(name, home)
	}
	t.Setenv("SUDO_USER", "") // whose home is searched too
}

func encrypt(t testing.TB, content string) []byte {
	t.Helper()
	var zipped bytes.Buffer
	writer := gzip.NewWriter(&zipped)
	if _, err := writer.Write([]byte("\ufeff" + content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	block, err := des.NewCipher([]byte{48, 239, 114, 71, 66, 242, 4, 50})
	if err != nil {
		t.Fatal(err)
	}
	padding := block.BlockSize() - zipped.Len()%block.BlockSize()
	data := append(zipped.Bytes(), bytes.Repeat([]byte{byte(padding)}, padding)...)
	cipher.NewCBCEncrypter(block, []byte{14, 166, 220, 137, 219, 237, 220, 79}).CryptBlocks(data, data)
	return data
}
