package handlers

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/cantalupo555/albion-lens/pkg/gamedata"
)

//go:embed data/world.json
var worldDataFS embed.FS

// worldEntry represents a single cluster entry in world.json.
type worldEntry struct {
	Index string `json:"Index"`
	Name  string `json:"Name"`
	Tier  string `json:"Tier"`
	Area  string `json:"Area"`
	Type  string `json:"Type"`
}

// clusterOverrides takes precedence over world.json for entries where we want
// a cleaner display name (e.g. "Caerleon" instead of "Caerleon Market").
var clusterOverrides = map[string]string{
	"3005": "Caerleon",
	"3013": "Caerleon",
}

// zoneType classifies a zone by its PvP risk level. The game-recorded
// cluster type (the @type field of the Albion world data, merged into
// the embedded world.json from the Albion-Online-OpenRadar ao-bin-dumps
// snapshot, fetched 2026-12-15) wins for open-PvP zones: types containing
// OPENPVP_BLACK (snapshot values OPENPVP_BLACK_1 through OPENPVP_BLACK_6),
// OPENPVP_RED or OPENPVP_YELLOW are authoritative per zone, since tier
// alone does not determine the label (in the snapshot, T5 open-PvP zones
// are Yellow or Black). All other types, and entries missing from the
// snapshot, keep the area+tier heuristic below.
//
// The snapshot is only the starting point: useGameZones renews names and types
// from the installed game.
func zoneType(area, tier, typ string) string {
	switch {
	case strings.Contains(typ, "OPENPVP_BLACK"):
		return "Black"
	case strings.Contains(typ, "OPENPVP_RED"):
		return "Red"
	case strings.Contains(typ, "OPENPVP_YELLOW"):
		return "Yellow"
	}
	switch area {
	case "CTY":
		return "" // City — safe, no label needed
	case "OUT":
		return "Black" // Outlands — full-loot black zones
	case "TNL":
		return "Roads" // Avalonian Roads
	case "ROY", "":
		// Royal continent (or unknown area): tier determines PvP risk level.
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
	return ""
}

// clusterData holds the parsed world data, keyed by cluster Index.
var clusterData map[string]worldEntry

func init() {
	raw, err := worldDataFS.ReadFile("data/world.json")
	if err != nil {
		panic("failed to read embedded world.json: " + err.Error())
	}

	var entries []worldEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		panic("failed to parse world.json: " + err.Error())
	}

	clusterData = make(map[string]worldEntry, len(entries))
	for _, e := range entries {
		if e.Index == "" {
			continue
		}
		if override, ok := clusterOverrides[e.Index]; ok {
			e.Name = override
		}
		clusterData[e.Index] = e
	}
}

// gameZones holds the zones of the installed game, nil when it was not read.
var gameZones atomic.Pointer[map[string]worldEntry]

// useGameZones takes names and types from the installed game, which knows zones
// newer than the embedded ones. Area and tier stay as embedded where the game's
// files do not tell them.
func useGameZones(zones []gamedata.Zone) {
	entries := make(map[string]worldEntry, len(zones))
	for _, zone := range zones {
		entry := clusterData[zone.Index]
		entry.Index = zone.Index
		if name, ok := clusterOverrides[zone.Index]; ok {
			entry.Name = name // the zone may be missing from the embedded ones
		} else if zone.Name != "" {
			entry.Name = zone.Name
		}
		if zone.Type != "" {
			entry.Type = zone.Type
		}
		if zone.Area != "" {
			entry.Area, entry.Tier = zone.Area, zone.Tier
		}
		entries[zone.Index] = entry
	}
	gameZones.Store(&entries)
}

// findCluster returns the zone of a cluster index.
func findCluster(index string) (worldEntry, bool) {
	if zones := gameZones.Load(); zones != nil {
		if entry, ok := (*zones)[index]; ok {
			return entry, true
		}
	}
	entry, ok := clusterData[index]
	return entry, ok
}

// ClusterName returns the human-readable name for a cluster index, or the raw
// index if no mapping is known.
func ClusterName(index string) string {
	if e, ok := findCluster(index); ok && e.Name != "" {
		return e.Name
	}
	return index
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
