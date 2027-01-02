import { expect, it } from "vitest";
import { dungeonLook } from "./dungeonLook";

const look = (mode: string, faction = "", difficulty = "") =>
  dungeonLook({ mode, faction, difficulty });

it("gives each kind of dungeon the picture of the game", () => {
  expect(look("Solo", "Morgana").icon).toBe("icon_static_dungeons_morgana_small");
  expect(look("Static", "Undead").icon).toBe("icon_static_dungeons_undead_small");
  expect(look("Solo").icon).toBe("icon_origin_dungeon");
  expect(look("Later").icon).toBe("icon_origin_dungeon");
  expect(look("Mists", "Morgana").icon).toBe("MIST_WALKER"); // the kind says more
  expect(look("Corrupted").icon).toBe("hell_corrupted_dungeon");
  expect(look("Corrupted", "", "Slayer")).toEqual({
    ...look("Corrupted"),
    icon: "icon_safety_cd_slayer",
  });
  expect(look("Abyssal", "", "Trio").icon).toBe("icon_origin_dungeon");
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
