package handlers

import (
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/cantalupo555/albion-lens/pkg/gamedata"
)

// clusterOverrides takes precedence over the game's names where we want a
// cleaner one (e.g. "Caerleon" instead of "Caerleon Market").
var clusterOverrides = map[string]string{
	"3005": "Caerleon",
	"3013": "Caerleon",
}

// zoneType classifies a zone by its PvP risk level. The type the game gives an
// open-PvP zone or a static dungeon wins, since the tier alone does not determine the risk: T5 zones
// are Yellow, Red or Black. Every other zone depends on its area and tier.
func zoneType(area, tier, typ string) string {
	switch {
	case strings.Contains(typ, "OPENPVP_BLACK"), strings.HasPrefix(typ, "DUNGEON_BLACK"):
		return "Black"
	case strings.Contains(typ, "OPENPVP_RED"), typ == "DUNGEON_RED":
		return "Red"
	case strings.Contains(typ, "OPENPVP_YELLOW"), typ == "DUNGEON_YELLOW":
		return "Yellow"
	case typ == "DUNGEON_SAFEAREA":
		return "Blue"
	}
	switch area {
	case "OUT":
		return "Black" // Outlands — full-loot black zones
	case "ROY":
		// Royal continent: tier determines PvP risk level.
		// T1 = Blue (safe), T2-T4 = Yellow (knockdown), T5+ = Red (full-loot).
		switch tier {
		case "1":
			return "Blue"
		case "2", "3", "4":
			return "Yellow"
		case "5", "6", "7", "8":
			return "Red"
		}
	}
	return "" // cities, islands and others need no label
}

// gameZones holds the zones of the installed game, nil when it was not read.
var gameZones atomic.Pointer[map[string]gamedata.Zone]

// useGameZones takes the zones from the installed game.
func useGameZones(zones []gamedata.Zone) {
	entries := make(map[string]gamedata.Zone, len(zones))
	for _, zone := range zones {
		if name, ok := clusterOverrides[zone.Index]; ok {
			zone.Name = name
		}
		entries[zone.Index] = zone
	}
	gameZones.Store(&entries)
}

// findCluster returns the zone of a cluster index.
func findCluster(index string) (gamedata.Zone, bool) {
	zones := gameZones.Load()
	if zones == nil {
		return gamedata.Zone{}, false
	}
	zone, ok := (*zones)[index]
	return zone, ok
}

// ClusterName returns the human-readable name for a cluster index, or the raw
// index if no mapping is known.
func ClusterName(index string) string {
	if e, ok := findCluster(index); ok && e.Name != "" {
		return e.Name
	}
	return index
}

// MapDisplay is like ClusterDisplay, and also names the maps that are made for each
// visit, such as a dungeon, whose index is a new one every time.
func MapDisplay(index string) string {
	return ZoneInfo{MapType: ParseMapType(index), ClusterIndex: index}.DisplayString()
}

// ClusterDisplay returns a formatted string with the map name, tier, and area
// type for display in the UI. For cities only the name is shown; for open-world
// zones the tier and area type are appended (e.g. "Battlebrae Grassland · T7 · Black").
func ClusterDisplay(index string) string {
	e, ok := findCluster(index)
	if !ok || e.Name == "" {
		return index
	}

	parts := []string{e.Name}
	if e.Tier != "" && e.Tier != "1" && e.Area != "CTY" {
		parts = append(parts, "T"+e.Tier)
	}
	if zt := zoneType(e.Area, e.Tier, e.Type); zt != "" {
		parts = append(parts, zt)
	}

	if len(parts) == 1 {
		return parts[0]
	}
	// Join with middle dot separator
	result := parts[0]
	for _, p := range parts[1:] {
		result = fmt.Sprintf("%s · %s", result, p)
	}
	return result
}
