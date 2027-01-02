import { expect, it } from "vitest";
import { dungeonLook } from "./dungeonLook";

const look = (mode: string, faction = "", difficulty = "") =>
  dungeonLook({ mode, faction, difficulty });

it("gives each kind of dungeon the picture of the game", () => {
  for (const [icon, ...run] of [
    ["icon_static_dungeons_morgana_small", "Solo", "Morgana"],
    ["icon_static_dungeons_keeper_small", "Group", "Keeper"],
    ["icon_static_dungeons_heretic_small", "Solo", "Heretic"],
    ["icon_static_dungeons_undead_small", "Static", "Undead"],
    ["icon_avalon", "Avalon"],
    ["icon_origin_hellgate", "HellGate"],
    ["icon_expeditions", "Expedition"],
    ["MIST_WALKER", "Mists", "Morgana"], // the kind says more than the enemies
    ["mist_dungeon", "MistsDungeon"],
    ["hell_corrupted_dungeon", "Corrupted"],
    ["icon_safety_cd_hunter", "Corrupted", "", "Hunter"],
    ["icon_safety_cd_stalker", "Corrupted", "", "Stalker"],
    ["icon_safety_cd_slayer", "Corrupted", "", "Slayer"],
    ["icon_origin_dungeon", "Solo"],
    ["icon_origin_dungeon", "Later"],
    ["icon_origin_dungeon", "Abyssal", "", "Trio"],
  ] as [string, string, string?, string?][]) {
    expect(look(...run).icon, run.join(" ")).toBe(icon);
  }
  expect(look("Corrupted", "", "Slayer").color).toBe(look("Corrupted").color);
});

it("keeps white text readable on every color", () => {
  const light = (hex: string) => {
    const [r = 0, g = 0, b = 0] = [1, 3, 5].map((at) => {
      const c = Number.parseInt(hex.slice(at, at + 2), 16) / 255;
      return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  const kinds = ["Avalon", "Corrupted", "HellGate", "Expedition", "Mists", "MistsDungeon", "Solo"];
  const enemies = ["Morgana", "Keeper", "Heretic", "Undead"];
  for (const { color } of [...kinds.map((k) => look(k)), ...enemies.map((e) => look("Solo", e))]) {
    expect(1.05 / (light(color) + 0.05), color).toBeGreaterThanOrEqual(4.5);
  }
});
