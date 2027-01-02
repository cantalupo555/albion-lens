import type { DungeonRunDTO } from "./api";

/** The picture of the game and the color that a kind of dungeon is known by. */
export interface Look {
  icon: string;
  color: string; // dark enough for white text
}

const BLUE = "#2b5fa8";

const ENEMIES: Record<string, Look> = {
  Morgana: { icon: "icon_static_dungeons_morgana_small", color: "#a32f45" },
  Keeper: { icon: "icon_static_dungeons_keeper_small", color: "#85601f" },
  Heretic: { icon: "icon_static_dungeons_heretic_small", color: "#a8501a" },
  Undead: { icon: "icon_static_dungeons_undead_small", color: "#137565" },
};

const KINDS: Record<string, Look> = {
  Avalon: { icon: "icon_avalon", color: "#85601f" },
  Corrupted: { icon: "hell_corrupted_dungeon", color: "#a33a1c" },
  HellGate: { icon: "icon_origin_hellgate", color: "#a82c20" },
  Expedition: { icon: "icon_expeditions", color: BLUE },
  Mists: { icon: "MIST_WALKER", color: "#5a3fc0" },
  MistsDungeon: { icon: "mist_dungeon", color: "#5a3fc0" },
};

const UNKNOWN: Look = { icon: "icon_origin_dungeon", color: BLUE };

const DIFFICULTIES: Record<string, string> = {
  Hunter: "icon_safety_cd_hunter",
  Stalker: "icon_safety_cd_stalker",
  Slayer: "icon_safety_cd_slayer",
};

export function dungeonLook(run: Pick<DungeonRunDTO, "mode" | "faction" | "difficulty">): Look {
  const look = KINDS[run.mode] ?? ENEMIES[run.faction] ?? UNKNOWN;
  const icon = run.mode === "Corrupted" ? DIFFICULTIES[run.difficulty] : undefined;
  return icon ? { ...look, icon } : look;
}

/** As the game colors the Mists. */
export const RARITIES: Record<string, string> = {
  Common: "text-fg",
  Uncommon: "text-loot",
  Rare: "text-zone",
  Epic: "text-respec",
  Legendary: "text-gold-bright",
};
