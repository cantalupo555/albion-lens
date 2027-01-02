// @vitest-environment jsdom

import { render } from "@solidjs/web";
import { flush, Show } from "solid-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ChestCountDTO, DungeonRunDTO, RunChestDTO, Snapshot } from "./api";

const api = vi.hoisted(() => ({
  getRunChests: vi.fn(),
  getLoot: vi.fn(async () => ({ characters: [], error: "" })),
}));
vi.mock("./api", () => api);

import { dungeonLook } from "./dungeonLook";
import { formatDateTime } from "./format";
import { activeView, applySnapshot, emptySnapshot, setActiveView, setShownRun } from "./store";
import Dashboard from "./views/Dashboard";
import Dungeons from "./views/Dungeons";

const NEVER = "0001-01-01T00:00:00Z";

function run(partial: Partial<DungeonRunDTO>): DungeonRunDTO {
  return {
    entered_at: "2026-12-06T15:00:00Z",
    exited_at: "2026-12-06T15:30:00Z",
    mode: "Solo",
    faction: "",
    tier: -1,
    level: -1,
    status: "Done",
    close_at: "2026-12-06T15:01:30Z",
    fame: 0,
    silver: 0,
    respec: 0,
    respec_silver: 0,
    kills: 0,
    deaths: 0,
    loot: 0,
    loot_value: 0,
    loot_unvalued: 0,
    black_market_gain: 0,
    party_loot: null,
    greater: false,
    rarity: "",
    difficulty: "",
    dungeon: "",
    map: "",
    floors: 0,
    party: 1,
    points: [],
    chests: [],
    ...partial,
  };
}

const active = (partial: Partial<DungeonRunDTO>) =>
  run({ status: "Active", exited_at: NEVER, ...partial });

let dispose: (() => void) | undefined;

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime("2026-12-06T15:10:00Z");
});

afterEach(() => {
  dispose?.();
  dispose = undefined;
  document.body.innerHTML = "";
  vi.useRealTimers();
  api.getRunChests.mockReset();
});

function show(partial: Partial<Snapshot>, view = Dungeons) {
  dispose?.();
  document.body.innerHTML = "";
  setShownRun("");
  applySnapshot({ ...emptySnapshot(), ...partial });
  dispose = render(view, document.body);
  flush();
}

const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, " ").trim();
const card = () => document.querySelector("article") as HTMLElement;
const title = () => text(card().querySelector("h3"));
const time = () => text(card().querySelector("h3 + span"));
const rows = () => [...document.querySelectorAll<HTMLButtonElement>("li button")];
const names = () => rows().map((row) => text(row.querySelector("span.block")));
const open = (row: number) => {
  rows()[row]?.click();
  flush();
};
/** Runs that began one after the other, the last one first in the list. */
const inOrder = (runs: Partial<DungeonRunDTO>[]) =>
  runs.map((partial, i) =>
    run({ ...partial, entered_at: new Date(Date.UTC(2026, 11, 6, 15, 0, i)).toISOString() }),
  );

/** The numbers of the open run by their label, each with its note. */
const stats = () =>
  Object.fromEntries(
    [...card().querySelectorAll("dl > div")].map((stat) => [
      text(stat.querySelector("dt")),
      [...stat.querySelectorAll("dd")].map(text).join(" | "),
    ]),
  );

const PRICES = {
  premium_usd: 14.95,
  premium_silver: 37_076_250,
  gold_price: 9887,
  seen_at: "2027-01-01T03:37:08Z",
};

describe("Dungeons view", () => {
  it("tells in dollars what a run and a chest gave", async () => {
    const big = run({
      silver: 400_000,
      loot: 3,
      loot_value: 9_600_000,
      party: 2,
      party_loot: { items: 9, value: 45_000_000, unvalued: 0 },
      chests: [{ name: "Chest", rarity: "Epic", boss: false, count: 1 }],
    });
    api.getRunChests.mockResolvedValue([
      {
        name: "Chest",
        rarity: "Epic",
        boss: false,
        items: [
          {
            item: "T8_BAG",
            item_name: "Bag",
            quality: 1,
            amount: 1,
            value: 595_633,
            valued: true,
            black_market: 0,
          },
        ],
      },
    ]);
    const server = { name: "Americas", known: true };
    show({ recent_runs: [big], dollars: PRICES, server });
    expect(stats()).toMatchObject({
      "Total value": "10,000,000 | ≈ US$4.03 | 20,000,000 per hour (≈ US$8.06)",
      Silver: "400,000",
      "Loot value": "9,600,000 | 3 items",
      "Party loot": "45,000,000 | ≈ US$18.15 | 9 items",
      Fame: "0 | 0 per hour",
    });
    await vi.advanceTimersByTimeAsync(0);
    flush();
    expect(text(card().querySelector("section header"))).toContain("595,633 silver≈ US$0.24");

    show({ recent_runs: [big], dollars: PRICES }); // the server is not known yet
    expect(text(document.body)).not.toContain("US$");
  });

  it("shows what a run gave, and how much of it per hour", () => {
    show({
      recent_runs: [
        run({ fame: 12345, silver: 1000, respec: 678, loot: 4, loot_value: 500, tier: 4 }),
      ],
    });
    expect(Object.entries(stats())).toEqual([
      ["Fame", "12,345 | 24,690 per hour"],
      ["ReSpec", "678 | 1,356 per hour"],
      ["Total value", "1,500 | 3,000 per hour"],
      ["Silver", "1,000"],
      ["Loot value", "500 | 4 items"],
    ]);
    expect(text(card().querySelector("header"))).toBe(
      `Solo Dungeon T530m 0sDone · ${formatDateTime("2026-12-06T15:00:00Z")}`,
    );
    expect(text(rows()[0])).toBe(
      `Solo DungeonT5, ${formatDateTime("2026-12-06T15:00:00Z").slice(-5)}1,500 silver12,345 fame`,
    );
  });

  it("shows points, kills and deaths only when there are some", () => {
    show({
      active_dungeon: active({
        kills: 2,
        deaths: 1,
        points: [
          { name: "Might", gained: 41.98 },
          { name: "Fort Sterling Points", gained: 16.4202 },
          { name: "Fort Sterling Standing", gained: 4.7289 },
        ],
      }),
    });
    expect(Object.entries(stats()).slice(5)).toEqual([
      ["Might", "41"],
      ["Fort Sterling Points", "16"],
      ["Fort Sterling Standing", "4.72"],
      ["Player kills", "2"],
      ["Deaths", "1"],
    ]);
  });

  it("has no rate for a run whose end was not seen", () => {
    show({ recent_runs: [run({ status: "Incomplete", fame: 100, respec: 40, silver: 7 })] });
    expect(stats()).toMatchObject({ Fame: "100", ReSpec: "40", "Total value": "7" });
  });

  it("does not pass off the silver as the whole value", () => {
    show({ recent_runs: [run({ silver: 1000, loot: 5, loot_unvalued: 5 })] });
    expect(stats()["Total value"]).toBe("1,000 | without the loot");
    show({ recent_runs: [run({ silver: 1000, loot: 5, loot_unvalued: 4, loot_value: 10 })] });
    expect(stats()["Total value"]).toBe("1,010 | 2,020 per hour");
  });

  it("shows what the whole party took, apart from the own loot", () => {
    const party = (partial: Partial<DungeonRunDTO>) => {
      show({ recent_runs: [run({ silver: 100, loot: 2, loot_value: 50, party: 2, ...partial })] });
      expect(stats()).toMatchObject({ "Loot value": "50 | 2 items" });
      expect(stats()["Total value"]).toContain("150 | "); // the player's own
      return stats()["Party loot"];
    };
    expect(party({ party_loot: { items: 9, value: 1500, unvalued: 0 } })).toBe("1,500 | 9 items");
    expect(party({ party_loot: { items: 9, value: 1500, unvalued: 4 } })).toBe(
      "1,500 | 9 items, 4 without a value",
    );
    expect(party({ party_loot: null })).toBeUndefined(); // from an older version
    expect(
      party({ party: 1, party_loot: { items: 2, value: 50, unvalued: 0 } }), // the same as the own
    ).toBeUndefined();
  });

  it("shows a single kill and a single death", () => {
    show({ recent_runs: [run({ kills: 1, deaths: 1 })] });
    expect(stats()).toMatchObject({ "Player kills": "1", Deaths: "1" });
  });

  it("goes on with each snapshot while it is open", () => {
    const update = (time: string, fame: number) => {
      vi.setSystemTime(time);
      applySnapshot({
        ...emptySnapshot(),
        active_dungeon: active({ fame }),
        recent_runs: [run({ fame })],
      });
      flush();
    };
    show({ active_dungeon: active({ fame: 1 }), recent_runs: [run({ fame: 1 })] });
    update("2026-12-06T15:01:00Z", 10);
    expect(text(card())).toContain("Entrance closes in 30s");
    expect(time()).toBe("1m 0s");
    expect(stats().Fame).toBe("10 | 600 per hour");
    update("2026-12-06T15:30:00Z", 100);
    expect(text(card())).toContain("Entrance closed");
    expect(time()).toBe("30m 0s");
    expect(stats().Fame).toBe("100 | 200 per hour");
  });

  it("tells what the loot value leaves out", () => {
    const loot = (loot: number, loot_value: number, loot_unvalued: number) => {
      show({ recent_runs: [run({ loot, loot_value, loot_unvalued })] });
      return stats()["Loot value"];
    };
    expect(loot(1, 9, 0)).toBe("9 | 1 item");
    expect(loot(5, 44, 2)).toBe("44 | 5 items, 2 without a value");
    expect(loot(3, 0, 3)).toBe("Unknown | 3 items");
    expect(loot(3, 0, 0)).toBe("0 | 3 items"); // worth less than one
    expect(loot(3, 0, 2)).toBe("0 | 3 items, 2 without a value");
    expect(loot(0, 0, 0)).toBe("0 | 0 items");
    show({
      recent_runs: [
        run({
          loot: 5,
          loot_value: 44,
          loot_unvalued: 2,
          black_market_gain: 3051,
          party: 2,
          party_loot: { items: 9, value: 1500, unvalued: 0 },
        }),
      ],
    });
    expect(stats()).toMatchObject({
      "Loot value": "44 | 5 items, 2 without a value, +3,051 on the Black Market",
      "Party loot": "1,500 | 9 items",
    });
  });

  it("tells the enemies, the entrance and the party that are known", () => {
    const details = (partial: Partial<DungeonRunDTO>) => {
      show({ recent_runs: [run(partial)] });
      return text(card().querySelector("header p:nth-of-type(2)"));
    };
    expect(details({ faction: "Morgana", map: "Skysand Ridge", floors: 2, party: 3 })).toBe(
      "Morgana enemies · Entrance in Skysand Ridge · 2 floors · Party of 3",
    );
    expect(details({ map: "Skysand Ridge" })).toBe("Entrance in Skysand Ridge");
    expect(details({ party: 1 })).toBeUndefined();
    expect(details({ floors: 1 })).toBeUndefined();
    expect(details({ party: 0 })).toBeUndefined(); // from an older version
  });

  it("leaves out what only random dungeons have", () => {
    show({ active_dungeon: active({ mode: "Mists", close_at: NEVER }) });
    expect(text(card())).not.toMatch(/entrance|tells the type/i);
    expect(title()).toBe("Mists");
    const others = [
      "Corrupted",
      "HellGate",
      "Abyssal",
      "Expedition",
      "MistsDungeon",
      "AncientLands",
    ];
    for (const mode of others) {
      show({ active_dungeon: active({ mode, close_at: "2026-12-07T15:00:00Z" }) });
      expect(text(card())).toContain("This map closes in");
      expect(text(card())).not.toMatch(/entrance (closes|closed|stays)/i);
    }
    show({ active_dungeon: active({ mode: "Mists", close_at: NEVER, tier: 5 }) });
    expect(title()).toBe("Mists T6");
    for (const mode of ["Unknown", "Solo", "Group", "Avalon"]) {
      show({ active_dungeon: active({ mode }) });
      expect(text(card())).toContain("Entrance closed");
      expect(text(card())).not.toContain("This map");
      show({ recent_runs: [run({ mode })] });
      expect(text(card())).not.toMatch(/entrance closed/i);
    }
  });

  it("counts down to the end of a map of the Mists", () => {
    const at = (time: string) => {
      vi.setSystemTime(time);
      show({ active_dungeon: active({ mode: "Mists", close_at: "2026-12-06T15:14:38Z" }) });
      const line = [...card().querySelectorAll("p")].find((p) => text(p)?.includes("This map"));
      return `${text(line ?? null)} ${line?.className.includes("font-semibold")}`;
    };
    expect(at("2026-12-06T15:00:08Z")).toBe("This map closes in 14m 30s false");
    expect(at("2026-12-06T15:12:37Z")).toBe("This map closes in 2m 1s false");
    expect(at("2026-12-06T15:12:38Z")).toBe("This map closes in 2m 0s true");
    expect(at("2026-12-06T15:14:38Z")).toBe("This map is closing true");
    show({ recent_runs: [run({ mode: "Mists", close_at: "2026-12-06T15:14:38Z" })] });
    expect(text(card())).not.toContain("This map");
    show({ active_dungeon: active({ mode: "Mists", close_at: NEVER }) });
    expect(text(card())).not.toContain("This map");
  });

  it("goes on after the entrance closed", () => {
    const at = (time: string, partial: Partial<DungeonRunDTO> = {}) => {
      vi.setSystemTime(time);
      show({ active_dungeon: active({ fame: 100, ...partial }) });
      return text(card());
    };
    expect(at("2026-12-06T15:01:29Z")).toContain("Entrance closes in 1s");
    expect(at("2026-12-06T15:01:30Z")).toContain("Entrance closed");
    expect(at("2026-12-06T15:30:00Z")).toContain("30m 0s");
    expect(stats().Fame).toBe("100 | 200 per hour");
    const open = at("2026-12-06T15:30:00Z", { mode: "Avalon", close_at: NEVER });
    expect(open).toContain("The entrance stays open");
    // The app was opened inside.
    expect(at("2026-12-06T15:30:00Z", { close_at: NEVER })).not.toMatch(/entrance (stays|close)/i);
  });

  it("has no rate in the first minute", () => {
    vi.setSystemTime("2026-12-06T15:00:59Z");
    show({ active_dungeon: active({ fame: 100 }) });
    expect(stats().Fame).toBe("100");
    vi.setSystemTime("2026-12-06T15:01:00Z");
    show({ active_dungeon: active({ fame: 100 }) });
    expect(stats().Fame).toBe("100 | 6,000 per hour");
  });

  it("says why the type is not there yet", () => {
    const hint = "The first enemy in sight tells the type.";
    const runs = (mode: string) => ({
      active_dungeon: active({ mode }),
      recent_runs: [run({ mode })],
    });
    show(runs("Unknown"));
    expect(names()).toEqual(["Type not known yet", "Not identified"]);
    expect(title()).toBe("Type not known yet");
    expect(text(card())).toContain(hint);
    show({ recent_runs: [run({ mode: "Unknown" })] });
    expect(title()).toBe("Not identified");
    expect(text(card())).not.toContain(hint);
    show(runs("Solo"));
    expect(names()).toEqual(["Solo Dungeon", "Solo Dungeon"]);
    expect(text(document.body)).not.toContain(hint);
    show(runs("Unknown"), Dashboard);
    expect(names()).toEqual(["Type not known yet", "Not identified"]);
  });

  it("names each kind of dungeon, the newest first", () => {
    const modes = [
      "Solo",
      "Group",
      "Avalon",
      "Corrupted",
      "HellGate",
      "Abyssal",
      "Expedition",
      "Mists",
      "MistsDungeon",
      "AncientLands",
      "Static",
      "Later",
    ];
    show({ recent_runs: modes.map((mode) => run({ mode })) });
    expect(names().reverse()).toEqual([
      "Solo Dungeon",
      "Group Dungeon",
      "Avalonian Dungeon",
      "Corrupted",
      "Hellgate",
      "Abyssal Depths",
      "Expedition",
      "Mists",
      "Knightfall Abbey",
      "Ancient Lands",
      "Static Dungeon",
      "Later",
    ]);
  });

  it("calls a static dungeon by its name", () => {
    const dungeon = { mode: "Static", dungeon: "Deepwood Enclave", tier: 4, close_at: NEVER };
    show({ active_dungeon: active({ ...dungeon, faction: "Keeper", map: "Cairn Camain" }) });
    expect(title()).toBe("Deepwood Enclave T5");
    expect(text(card())).toContain("Static Dungeon · Keeper enemies · Entrance in Cairn Camain");
    expect(text(card())).not.toMatch(/stays open|closes|closed/);
  });

  it("tells the difficulty and the tier of a Corrupted Dungeon", () => {
    const corrupted = (partial: Partial<DungeonRunDTO>) =>
      run({ mode: "Corrupted", level: -1, ...partial });
    show({
      recent_runs: [corrupted({ tier: 4, difficulty: "Hunter" }), corrupted({ tier: -1 })],
    });
    expect(names()).toEqual(["Corrupted", "Corrupted · Hunter"]);
    expect(text(rows()[0])).not.toContain("T5");
    expect(text(rows()[1])).toContain("T5");
    show({ recent_runs: [run({ mode: "Abyssal", difficulty: "Trio" })] });
    expect(names()).toEqual(["Abyssal Depths · Trio"]);
  });

  it("tells which Mists they were", () => {
    const mists = (partial: Partial<DungeonRunDTO>) => run({ mode: "Mists", ...partial });
    show({
      recent_runs: [
        mists({ greater: true, rarity: "Rare" }),
        mists({ rarity: "Epic" }),
        mists({ greater: true }),
        mists({}),
      ],
    });
    expect(names()).toEqual(["Mists", "Greater Mists", "Mists · Epic", "Greater Mists · Rare"]);
    const color = (i: number) => rows()[i]?.querySelector("span.block")?.className;
    expect(color(3)).toContain("text-zone");
    expect(color(2)).toContain("text-respec");
    expect(color(1)).not.toMatch(/text-(zone|respec|fg)/);
  });

  it("shows the tier and the level that are known", () => {
    show({
      recent_runs: [
        run({ tier: -1, level: 2 }),
        run({ tier: 0 }),
        run({ tier: 3, level: 0 }),
        run({ tier: 4, level: 2 }),
      ],
    });
    const tiers = rows().map((row) => text(row.querySelector("span.text-mist.block")));
    expect(tiers.map((line) => line?.replace(/(, )?\d\d:\d\d$/, ""))).toEqual([
      "T5.2",
      "T4.0",
      "T1",
      "",
    ]);
  });

  it("does not count time backwards", () => {
    show({ recent_runs: [run({ exited_at: "2026-12-06T14:00:00Z", fame: 5 })] });
    expect(time()).toBe("0s");
    expect(stats().Fame).toBe("5");
  });

  it("shows more runs when asked", () => {
    show({ recent_runs: inOrder(Array.from({ length: 45 }, (_, i) => ({ fame: i }))) });
    const more = () => document.querySelector<HTMLButtonElement>("ul + button");
    expect(rows()).toHaveLength(20);
    expect(stats().Fame).toMatch(/^44 /);
    more()?.click();
    flush();
    expect(rows()).toHaveLength(40);
    more()?.click();
    flush();
    expect(rows()).toHaveLength(45);
    expect(more()).toBeNull();
  });

  it("shows the run with the picture and the color of its kind", () => {
    const runs = inOrder([{ mode: "Solo", faction: "Morgana" }, { mode: "Mists" }]);
    show({ recent_runs: runs, game_data: { folder: "game", items: 1 } });
    const look = () => [
      card().querySelector("header img")?.getAttribute("src"),
      card().querySelector<HTMLElement>("div")?.getAttribute("style"),
    ];
    for (const [row, kind] of [...runs].reverse().entries()) {
      open(row);
      const { icon, color } = dungeonLook(kind);
      const [source, style] = look();
      expect(source).toBe(`/game-icons/${icon}.png`);
      const rgb = [1, 3, 5].map((at) => Number.parseInt(color.slice(at, at + 2), 16)).join(", ");
      expect(style?.includes(color) || style?.includes(rgb), style ?? "no style").toBe(true);
    }
  });

  it("opens the newest run, or the one that was clicked", () => {
    const [first, second, third] = inOrder([{ fame: 1 }, { fame: 2 }, { fame: 3 }]);
    const marked = () => rows().map((row) => row.getAttribute("aria-current"));
    show({ recent_runs: [first, second] });
    expect(stats().Fame).toMatch(/^2 /);
    expect(marked()).toEqual(["true", null]);
    applySnapshot({ ...emptySnapshot(), recent_runs: [first, second, third] });
    flush();
    expect(stats().Fame).toMatch(/^3 /); // it follows the newest
    open(1);
    expect(stats().Fame).toMatch(/^2 /);
    expect(marked()).toEqual([null, "true", null]);
    applySnapshot({
      ...emptySnapshot(),
      active_dungeon: active({ entered_at: "2026-12-06T15:09:00Z", fame: 9 }),
      recent_runs: [first, second, third],
    });
    flush();
    expect(stats().Fame).toMatch(/^2 /); // and stays when one was chosen
    expect(marked()).toEqual([null, null, "true", null]);
    open(0);
    expect(stats().Fame).toMatch(/^9 /);
    open(3);
    expect(stats().Fame).toMatch(/^1 /);
    applySnapshot({ ...emptySnapshot(), recent_runs: [second, third] });
    flush();
    expect(stats().Fame).toMatch(/^3 /); // the chosen one is no longer kept
  });

  it("is opened by a run of the overview", () => {
    setActiveView("dashboard");
    const runs = inOrder([1, 2, 3, 4, 5].map((fame) => ({ fame })));
    show({ active_dungeon: active({ fame: 9 }), recent_runs: runs }, Dashboard);
    expect(rows().map((row) => text(row)?.match(/\d+ fame/)?.[0])).toEqual([
      "9 fame",
      "5 fame",
      "4 fame",
      "3 fame",
    ]);
    open(2);
    expect(activeView()).toBe("dungeons");
    dispose?.();
    dispose = render(Dungeons, document.body);
    flush();
    expect(stats().Fame).toMatch(/^4 /);
    setActiveView("dashboard");
  });

  it("tells when there is nothing to show", () => {
    show({});
    expect(text(document.body)).toContain("No dungeon runs yet.");
    show({ active_dungeon: active({}) });
    expect(text(document.body)).not.toContain("No dungeon runs yet.");
  });
});

describe("chests", () => {
  const kind = { name: "Common Chest", rarity: "Common", boss: false };
  const chests: ChestCountDTO[] = [
    { ...kind, count: 2 },
    { name: "Rare Chest", rarity: "Rare", boss: true, count: 1 },
    { name: "Treasure", rarity: "Legendary", boss: false, count: 1 },
    { name: "Sack", rarity: "", boss: false, count: 1 },
  ];
  const item = { item: "T4_BAG", item_name: "Adept's Bag", quality: 2, amount: 1 };
  const opened: RunChestDTO[] = [
    {
      ...kind,
      opened_at: "2026-12-06T15:03:00Z",
      items: [
        { ...item, value: 20143, valued: true, black_market: 23015 },
        {
          ...item,
          item: "T4_SOUL",
          item_name: "Soul",
          quality: 0,
          amount: 1200,
          value: 155,
          valued: true,
          black_market: 0,
        },
        {
          ...item,
          item: "T4_RUNE",
          item_name: "Rune",
          quality: 0,
          amount: 3,
          value: 0,
          valued: false,
          black_market: 0,
        },
      ],
    },
    {
      name: "Rare Chest",
      rarity: "Rare",
      boss: true,
      opened_at: "2026-12-06T15:04:00Z",
      items: [],
    },
  ];
  const settle = async (ms = 0) => {
    await vi.advanceTimersByTimeAsync(ms);
    flush();
  };
  const list = () =>
    [...card().querySelectorAll("section")].map((chest) => ({
      title: text(chest.querySelector("header")),
      items: [...chest.querySelectorAll("li")].map((li) =>
        [...li.querySelectorAll("p")].map(text).join(" | "),
      ),
      text: text(chest),
    }));

  const counts = () => [...card().querySelectorAll("li")].filter((li) => !li.closest("section"));

  it("counts the opened ones by kind when their items are not stored", async () => {
    api.getRunChests.mockResolvedValue([]);
    show({ recent_runs: [run({})] });
    await settle();
    expect(counts()).toEqual([]);
    expect(api.getRunChests).not.toHaveBeenCalled();
    show({ recent_runs: [run({ chests })] });
    await settle();
    expect(counts().map(text)).toEqual([
      "2 × Common Chest",
      "1 × Rare Chest (boss)",
      "1 × Treasure (legendary)",
      "1 × Sack",
    ]);
    expect(counts()[1].className).toContain("text-respec");
  });

  it("shows the items of the open run", async () => {
    api.getRunChests.mockImplementation(async (entered: string) =>
      entered === "2026-12-06T15:00:00Z" ? opened : opened.slice(1),
    );
    const first = run({ entered_at: "2026-12-06T15:00:00Z", chests });
    const last = run({ entered_at: "2026-12-06T16:00:00Z", chests });
    show({ recent_runs: [first, last] });
    await settle();
    expect(api.getRunChests.mock.calls).toEqual([["2026-12-06T16:00:00Z"]]);
    expect(list().map((chest) => chest.title)).toEqual(["Rare Chest (boss)"]);
    open(1);
    expect(list()).toEqual([]); // not the ones of the other run
    await settle();
    expect(api.getRunChests).toHaveBeenLastCalledWith("2026-12-06T15:00:00Z");
    expect(counts()).toEqual([]);
    const headings = [...card().querySelectorAll("h4")].map((heading) => heading.className);
    expect(headings[0]).toContain("text-loot");
    expect(headings[1]).toContain("text-respec");
    expect(list()).toEqual([
      {
        title: "Common Chest20,298 silver",
        items: [
          "Adept's Bag | 20,143 | Good | Black Market: 23,015",
          "1,200 × Soul | 155",
          "3 × Rune | Unknown value",
        ],
        text: expect.any(String),
      },
      { title: "Rare Chest (boss)", items: [], text: "Rare Chest (boss)You took nothing from it." },
    ]);
    expect(card().querySelector("section img")?.getAttribute("src")).toBe("/icons/T4_BAG.png");
  });

  it("opens the run that was chosen on the overview", async () => {
    api.getRunChests.mockResolvedValue(opened);
    const first = run({ chests });
    setActiveView("dashboard");
    show({ recent_runs: [first, run({ entered_at: "2026-12-06T16:00:00Z", chests })] }, () => (
      <Show when={activeView() === "dungeons"} fallback={<Dashboard />}>
        <Dungeons />
      </Show>
    ));
    document.querySelectorAll<HTMLButtonElement>("li button")[1]?.click();
    flush();
    await settle();
    expect(api.getRunChests.mock.calls).toEqual([[first.entered_at]]);
    expect(rows()[1]?.getAttribute("aria-current")).toBe("true");
    setActiveView("dashboard");
    setShownRun("");
  });

  it("marks what is worth more on the Black Market", async () => {
    const values = [
      { value: 20143, valued: true, black_market: 23015 },
      { value: 20143, valued: true, black_market: 20143 },
      { value: 20143, valued: true, black_market: 9000 },
      { value: 0, valued: false, black_market: 9000 },
    ];
    const items = values.map((v, quality) => ({ ...item, ...v, quality }));
    api.getRunChests.mockResolvedValue([{ ...opened[0], items }]);
    show({ recent_runs: [run({ chests })] });
    await settle();
    const lines = [...card().querySelectorAll("section li p:last-child")];
    expect(lines.map((l) => [text(l), l.className.includes("gold")])).toEqual([
      ["Black Market: 23,015", true],
      ["Black Market: 20,143", false],
      ["Black Market: 9,000", false],
      ["Black Market: 9,000", false],
    ]);
  });

  it("shows each chest with the picture and the color of the game", async () => {
    const kinds = ["Common", "Uncommon", "Rare", "Legendary", ""];
    api.getRunChests.mockResolvedValue(kinds.map((rarity) => ({ ...opened[1], rarity })));
    show({ recent_runs: [run({ chests })], game_data: { folder: "game", items: 1 } });
    await settle();
    const headers = [...card().querySelectorAll("section header")];
    expect(
      headers.map((header) => [
        header
          .querySelector("img")
          ?.getAttribute("src")
          ?.replace("/game-icons/treasure_chest_", ""),
        header.querySelector("h4")?.className.match(/text-\S+/)?.[0],
      ]),
    ).toEqual([
      ["castle_standard_unlocked.png", "text-loot"],
      ["castle_uncommon_unlocked.png", "text-zone"],
      ["castle_rare_unlocked.png", "text-respec"],
      ["castle_legendary_unlocked.png", "text-gold-bright"],
      ["solo.png", undefined],
    ]);
  });

  it("does not tell a value that is not known", async () => {
    api.getRunChests.mockResolvedValue([{ ...opened[0], items: opened[0].items.slice(2) }]);
    show({ recent_runs: [run({ chests })] });
    await settle();
    expect(list()[0]).toMatchObject({ title: "Common Chest", items: ["3 × Rune | Unknown value"] });
  });

  it("goes on with the active run", async () => {
    api.getRunChests.mockResolvedValue(opened.slice(1));
    show({ active_dungeon: active({ chests }) });
    await settle();
    expect(list().map((chest) => chest.text)).toEqual(["Rare Chest (boss)Nothing taken yet."]);
    api.getRunChests.mockResolvedValue(opened);
    applySnapshot({ ...emptySnapshot(), active_dungeon: active({ chests }) });
    flush();
    expect(list()).toHaveLength(1);
    await settle(5000);
    expect(list()).toHaveLength(2);
    expect(api.getRunChests).toHaveBeenCalledTimes(2);

    api.getRunChests.mockRejectedValue("gone");
    await settle(5000);
    expect(text(card())).toContain("Could not read the history: gone");
    expect(list()).toHaveLength(2);
  });
});
