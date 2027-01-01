package gamedata

import (
	"bufio"
	"compress/gzip"
	"crypto/cipher"
	"crypto/des"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The files the app reads, relative to the data folder.
var (
	itemsFile        = "items.bin"
	mobsFile         = "mobs.bin"
	localizationFile = "localization.bin"
	worldFile        = filepath.Join("cluster", "world.bin")
	challengesFile   = "personalseasons.bin"
	factionsFile     = "factionwarfare.bin"
	standingsFile    = "standings.bin"
	chestsFile       = "lootchests.bin"
	dungeonsFile     = "randomdungeons.bin"
	settingsFile     = "gamedata.bin"
	spellsFile       = "spells.bin"
	dataFiles        = []string{itemsFile, mobsFile, localizationFile, worldFile}
)

// The key every data file of the game is encrypted with, as published by
// AlbionOnline-StatisticsAnalysis.
var (
	fileKey = []byte{48, 239, 114, 71, 66, 242, 4, 50}
	fileIV  = []byte{14, 166, 220, 137, 219, 237, 220, 79}
)

// decrypter decrypts a stream of whole blocks.
type decrypter struct {
	source io.Reader
	mode   cipher.BlockMode
	buffer [4096]byte
	ready  []byte
}

func (d *decrypter) Read(p []byte) (int, error) {
	if len(d.ready) == 0 {
		n, err := io.ReadFull(d.source, d.buffer[:])
		if n == 0 {
			return 0, err
		}
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
			return 0, err
		}
		if n%d.mode.BlockSize() != 0 {
			return 0, errors.New("incomplete encrypted block")
		}
		d.mode.CryptBlocks(d.buffer[:n], d.buffer[:n])
		d.ready = d.buffer[:n]
	}
	n := copy(p, d.ready)
	d.ready = d.ready[n:]
	return n, nil
}

// parseFile streams the XML in one data file to parse. The localization is 78 MB
// once expanded, so nothing here holds a whole file.
func parseFile(folder, name string, parse func(*xml.Decoder) error) error {
	file, err := os.Open(filepath.Join(folder, name))
	if err != nil {
		return err
	}
	defer file.Close()
	block, err := des.NewCipher(fileKey)
	if err != nil {
		return err
	}
	// The encryption padding after the gzip data is not another gzip member.
	unzipped, err := gzip.NewReader(bufio.NewReader(&decrypter{source: file, mode: cipher.NewCBCDecrypter(block, fileIV)}))
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	unzipped.Multistream(false)
	if err := parse(xml.NewDecoder(bufio.NewReaderSize(unzipped, 1<<16))); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func attribute(element xml.StartElement, name string) string {
	for _, attr := range element.Attr {
		if attr.Name.Local == name {
			return attr.Value
		}
	}
	return ""
}

// eachElement calls visit for every element with its depth, the root being 1.
func eachElement(decoder *xml.Decoder, visit func(depth int, element xml.StartElement)) error {
	depth := 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch token := token.(type) {
		case xml.StartElement:
			depth++
			visit(depth, token)
		case xml.EndElement:
			depth--
		}
	}
}

// itemName is where an item's name is in the localization. Text may have
// variables, as in "Map (Lvl. {0})", whose values are often keys as well.
type itemName struct {
	key       string
	variables [2]string
}

// readItems lists the items in the order that gives each one its number, and
// where to find the name of each. After the items of the file come the empty and
// full versions of every journal. The categories have the key of their name.
func readItems(folder string) ([]Item, []itemName, []Category, error) {
	var items []Item
	var names []itemName
	var categories []Category
	type journal struct{ unique, category string }
	var journals []journal
	add := func(unique, category string, name itemName) {
		items = append(items, Item{Index: len(items) + 1, UniqueName: unique, Category: category})
		names = append(names, name)
	}
	err := parseFile(folder, itemsFile, func(decoder *xml.Decoder) error {
		unique, category, name, enchantments, menu := "", "", itemName{}, false, false
		return eachElement(decoder, func(depth int, element xml.StartElement) {
			switch {
			case depth == 2:
				enchantments, menu = false, element.Name.Local == "shopcategories"
				if unique = attribute(element, "uniquename"); unique == "" {
					return
				}
				name = itemName{
					key:       attribute(element, "namelocatag"),
					variables: [2]string{attribute(element, "descvariable0"), attribute(element, "descvariable1")},
				}
				if name.key == "" {
					name.key = "@ITEMS_" + unique
				}
				numbered := unique
				if level := attribute(element, "enchantmentlevel"); level != "" && level != "0" {
					numbered += "@" + level
				}
				category = marketCategory(element)
				if element.Name.Local == "journalitem" {
					// Only its empty and full versions can be sold.
					journals = append(journals, journal{unique, category})
					category = ""
				}
				add(numbered, category, name)
			case menu:
				addCategory(&categories, depth-3, element)
			case depth == 3:
				enchantments = element.Name.Local == "enchantments"
			case depth == 4 && enchantments && unique != "":
				add(unique+"@"+attribute(element, "enchantmentlevel"), category, name)
			}
		})
	})
	if err != nil {
		return nil, nil, nil, err
	}
	if len(items) == 0 {
		return nil, nil, nil, fmt.Errorf("%s: no items", itemsFile)
	}
	for _, journal := range journals {
		for _, state := range []string{"_EMPTY", "_FULL"} {
			add(journal.unique+state, journal.category, itemName{key: "@ITEMS_" + journal.unique + state})
		}
	}
	return items, names, categories, nil
}

func wantText(texts map[string]string, key string) {
	if strings.HasPrefix(key, "@") {
		texts[strings.ToUpper(key)] = ""
	}
}

func (n itemName) want(texts map[string]string) {
	for _, key := range append(n.variables[:], n.key) {
		wantText(texts, key)
	}
}

// in returns the English name, empty when the game has none.
func (n itemName) in(texts map[string]string) string {
	text := texts[strings.ToUpper(n.key)]
	for number, value := range n.variables {
		if strings.HasPrefix(value, "@") {
			value = texts[strings.ToUpper(value)]
		}
		text = strings.ReplaceAll(text, "{"+strconv.Itoa(number)+"}", value)
	}
	return text
}

// rankName is a rank with the keys of its titles, for a man and for a woman.
type rankName struct {
	standing int64
	titles   map[string][2]string
}

func (r rankName) want(texts map[string]string) {
	for _, keys := range r.titles {
		wantText(texts, keys[0])
		wantText(texts, keys[1])
	}
}

// in returns the rank with its English titles. The app does not know whether
// the character is a man or a woman, so it has both titles when they differ.
func (r rankName) in(texts map[string]string) Rank {
	rank := Rank{Standing: r.standing, Titles: make(map[string]string, len(r.titles))}
	for faction, keys := range r.titles {
		man, woman := texts[strings.ToUpper(keys[0])], texts[strings.ToUpper(keys[1])]
		switch {
		case man == "":
			man = woman
		case woman != "" && woman != man:
			man += " / " + woman
		}
		if man != "" {
			rank.Titles[faction] = man
		}
	}
	return rank
}

// readTexts fills in the English text of each key that the game has.
func readTexts(folder string, texts map[string]string) error {
	return parseFile(folder, localizationFile, func(decoder *xml.Decoder) error {
		key, wanted, english, text := "", false, false, false
		for {
			token, err := decoder.RawToken() // twice as fast, and it expands &amp; too
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
			switch token := token.(type) {
			case xml.StartElement:
				switch token.Name.Local {
				case "tu":
					key = strings.ToUpper(attribute(token, "tuid"))
					_, wanted = texts[key]
				case "tuv":
					english = attribute(token, "lang") == "EN-US"
				case "seg":
					text = english && wanted
				}
			case xml.EndElement:
				text = false
			case xml.CharData:
				if text {
					texts[key] = strings.TrimSpace(string(token))
				}
			}
		}
	})
}

// readMobs also returns the localization key of each mob that leaves loot, by what
// the game sends for it. That is the key itself, which many mobs share.
func readMobs(folder string) ([]Mob, map[string]string, error) {
	var mobs []Mob
	sources := make(map[string]string)
	err := parseFile(folder, mobsFile, func(decoder *xml.Decoder) error {
		return eachElement(decoder, func(depth int, element xml.StartElement) {
			if depth != 2 || element.Name.Local != "Mob" {
				return
			}
			tier, _ := strconv.Atoi(attribute(element, "tier"))
			health, _ := strconv.Atoi(attribute(element, "hitpointsmax"))
			mob := Mob{UniqueName: attribute(element, "uniquename"), Tier: tier, Health: health}
			mobs = append(mobs, mob)
			key := strings.ToUpper(attribute(element, "namelocatag"))
			if key == "" {
				key = "@MOB_" + strings.ToUpper(mob.UniqueName)
			}
			sources[key] = key
		})
	})
	if err == nil && len(mobs) == 0 {
		err = fmt.Errorf("%s: no mobs", mobsFile)
	}
	return mobs, sources, err
}

// readSpells lists the spells in the order that gives each one its number, and the key of
// the name of each. A spell that is channeled takes two numbers. The lists are empty when
// the file cannot be read, since a missing spell would give the wrong number to the next.
func readSpells(folder string) (spells []Spell, keys []string) {
	err := parseFile(folder, spellsFile, func(decoder *xml.Decoder) error {
		spell := false
		return eachElement(decoder, func(depth int, element xml.StartElement) {
			switch {
			case depth == 2:
				if spell = element.Name.Local != "colortag"; !spell {
					return
				}
				unique, key := attribute(element, "uniquename"), attribute(element, "namelocatag")
				if key == "" {
					key = "@SPELLS_" + unique
				}
				spells, keys = append(spells, Spell{UniqueName: unique}), append(keys, key)
			case depth == 3 && spell && element.Name.Local == "channelingspell":
				spells, keys = append(spells, spells[len(spells)-1]), append(keys, keys[len(keys)-1])
			}
		})
	})
	if err != nil {
		return nil, nil
	}
	return spells, keys
}

// readMobHealth finds the spells that the game casts on the mobs of each level and
// map, and how much health they give.
func readMobHealth(folder string) MobHealth {
	levels := make(map[int]string) // spells by level
	inDefault := false
	err := parseFile(folder, dungeonsFile, func(decoder *xml.Decoder) error {
		return eachElement(decoder, func(_ int, element xml.StartElement) {
			switch element.Name.Local {
			case "difficultygroup": // the Mists and others have their own
				inDefault = attribute(element, "name") == "default"
			case "difficulty":
				if level, _ := strconv.Atoi(attribute(element, "level")); inDefault && level > 0 {
					levels[level] = attribute(element, "mobmodifier")
				}
			}
		})
	})
	if err != nil || len(levels) == 0 {
		return MobHealth{}
	}
	var zones []string
	err = parseFile(folder, settingsFile, func(decoder *xml.Decoder) error {
		return eachElement(decoder, func(_ int, element xml.StartElement) {
			if element.Name.Local != "ClusterDangerBonus" || !strings.HasPrefix(attribute(element, "type"), "black") {
				return // only the black zones have random dungeons and such a bonus
			}
			if spell := attribute(element, "mobbuff"); spell != "" {
				zones = append(zones, spell)
			}
		})
	})
	if err != nil || len(zones) == 0 {
		return MobHealth{}
	}
	factors := make(map[string]float64)
	spell := ""
	err = parseFile(folder, spellsFile, func(decoder *xml.Decoder) error {
		return eachElement(decoder, func(depth int, element xml.StartElement) {
			if depth == 2 {
				spell = attribute(element, "uniquename")
				return
			}
			value, err := strconv.ParseFloat(attribute(element, "value"), 64)
			switch {
			case err != nil:
			case element.Name.Local == "mobhealthmodifier":
				factors[spell] = value
			case element.Name.Local == "buffovertime" && attribute(element, "type") == "hitpointsmaxbonus":
				factors[spell] = 1 + value
			}
		})
	})
	if err != nil {
		return MobHealth{}
	}
	health := MobHealth{Levels: []float64{1}, Zones: []float64{1}}
	for level := 1; level <= len(levels); level++ {
		factor := factors[levels[level]]
		if factor <= 0 {
			return MobHealth{} // a wrong level would be worse than none
		}
		health.Levels = append(health.Levels, factor)
	}
	for _, zone := range zones {
		factor := factors[zone]
		if factor <= 0 {
			return MobHealth{}
		}
		health.Zones = append(health.Zones, factor)
	}
	return health
}

// readChests returns the localization key of each chest by its unique name. It
// leaves out what it cannot read, like readChallenges.
func readChests(folder string) map[string]string {
	chests := make(map[string]string)
	err := parseFile(folder, chestsFile, func(decoder *xml.Decoder) error {
		return eachElement(decoder, func(depth int, element xml.StartElement) {
			name := attribute(element, "uniquename")
			if depth == 2 && element.Name.Local == "LootChest" && name != "" {
				chests[name] = strings.ToUpper(attribute(element, "namelocatag"))
			}
		})
	})
	if err != nil {
		return nil
	}
	return chests
}

// zoneFile matches the zones whose file name tells the area and tier, such as
// 4206_WRL_MN_AUTO_T5_KPR_ROY.cluster.xml. Expeditions, arenas and islands have a
// tier there too, but it says nothing about their risk.
var zoneFile = regexp.MustCompile(`_(WRL|CTY|HBS|DNG)_[A-Z]+_[A-Z0-9]+_T(\d)_[A-Z]+(?:_(OUT|ROY|MIS))?[_.]`)

func readZones(folder string) ([]Zone, error) {
	var zones []Zone
	err := parseFile(folder, worldFile, func(decoder *xml.Decoder) error {
		return eachElement(decoder, func(_ int, element xml.StartElement) {
			// The same element without a file only points to a zone.
			file := attribute(element, "file")
			if element.Name.Local != "cluster" || file == "" {
				return
			}
			zone := Zone{Index: attribute(element, "id"), Name: attribute(element, "displayname"), Type: attribute(element, "type")}
			if match := zoneFile.FindStringSubmatch(file); match != nil {
				zone.Area = match[3]
				if zone.Area == "" && match[1] == "CTY" {
					zone.Area = "CTY"
				}
				if zone.Area == "MIS" && !strings.HasPrefix(zone.Type, "OPENPVP") {
					zone.Area = "" // only the ones around Brecilien are open world
				}
				if zone.Area != "" {
					zone.Tier = match[2]
				}
			}
			zones = append(zones, zone)
		})
	})
	if err == nil && len(zones) == 0 {
		err = fmt.Errorf("%s: no zones", worldFile)
	}
	return zones, err
}

// readChallenges leaves out what it cannot read: without goals the app still
// shows the points.
func readChallenges(folder string) []Challenge {
	var challenges []Challenge
	var tracker string
	err := parseFile(folder, challengesFile, func(decoder *xml.Decoder) error {
		return eachElement(decoder, func(_ int, element xml.StartElement) {
			switch element.Name.Local {
			case "personalseason":
				month, _ := strconv.Atoi(attribute(element, "activemonth"))
				challenges = append(challenges, Challenge{Month: month})
			case "psptracker":
				tracker = attribute(element, "type")
			case "rewardtrigger":
				if len(challenges) == 0 {
					return
				}
				current := &challenges[len(challenges)-1]
				points, _ := strconv.ParseInt(attribute(element, "psp"), 10, 64)
				switch tracker {
				case "daily":
					current.Daily = max(current.Daily, points)
				case "main":
					current.Total = max(current.Total, points)
				}
			}
		})
	})
	if err != nil {
		return nil
	}
	return challenges
}

// readRanks leaves out what it cannot read, like readChallenges.
func readRanks(folder string) []rankName {
	var ranks []rankName
	inside := false
	err := parseFile(folder, factionsFile, func(decoder *xml.Decoder) error {
		return eachElement(decoder, func(depth int, element xml.StartElement) {
			switch {
			case depth == 2:
				inside = element.Name.Local == "factionstanding"
			case !inside:
			case element.Name.Local == "rank":
				standing, _ := strconv.ParseInt(attribute(element, "minstanding"), 10, 64)
				ranks = append(ranks, rankName{standing: standing, titles: make(map[string][2]string)})
			case element.Name.Local == "byfaction" && len(ranks) > 0:
				titles := [2]string{attribute(element, "maletitle"), attribute(element, "femaletitle")}
				ranks[len(ranks)-1].titles[attribute(element, "faction")] = titles
			}
		})
	})
	if err != nil {
		return nil
	}
	return ranks
}

// readStandings leaves out what it cannot read, like readChallenges.
func readStandings(folder string) map[string][]rankName {
	standings := make(map[string][]rankName)
	name := ""
	err := parseFile(folder, standingsFile, func(decoder *xml.Decoder) error {
		return eachElement(decoder, func(depth int, element xml.StartElement) {
			switch {
			case depth == 2:
				name = attribute(element, "type")
			case name != "" && element.Name.Local == "rank":
				standing, _ := strconv.ParseInt(attribute(element, "minstanding"), 10, 64)
				title := attribute(element, "title")
				standings[name] = append(standings[name], rankName{standing: standing, titles: map[string][2]string{name: {title, title}}})
			}
		})
	})
	if err != nil {
		return nil
	}
	return standings
}

// readFactionDaily leaves out what it cannot read, like readChallenges.
func readFactionDaily(folder string) []int64 {
	var goals []int64
	campaign, daily := false, false
	err := parseFile(folder, factionsFile, func(decoder *xml.Decoder) error {
		return eachElement(decoder, func(depth int, element xml.StartElement) {
			switch {
			case depth == 2:
				campaign = element.Name.Local == "factioncampaign"
			case depth == 3:
				daily = campaign && element.Name.Local == "dailyrewards"
			case daily && element.Name.Local == "rewardtrigger":
				if points, _ := strconv.ParseInt(attribute(element, "pointrequirement"), 10, 64); points > 0 {
					goals = append(goals, points)
				}
			}
		})
	})
	if err != nil {
		return nil
	}
	slices.Sort(goals)
	return goals
}

// readPremiumGold returns zero when it cannot read it, like readChallenges.
func readPremiumGold(folder string) int64 {
	var gold int64
	err := parseFile(folder, settingsFile, func(decoder *xml.Decoder) error {
		return eachElement(decoder, func(_ int, element xml.StartElement) {
			if element.Name.Local == "PremiumPackage" && attribute(element, "days") == "30" {
				if cost, err := strconv.ParseInt(attribute(element, "goldcost"), 10, 32); err == nil && cost > 0 {
					gold = cost
				}
			}
		})
	})
	if err != nil {
		return 0
	}
	return gold
}
