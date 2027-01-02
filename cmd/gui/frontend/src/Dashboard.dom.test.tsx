// @vitest-environment jsdom

import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { DungeonRunDTO, LootDTO, LootRecordDTO, PlaySessionDTO } from "./api";

const api = vi.hoisted(() => ({ getLoot: vi.fn<() => Promise<LootDTO>>() }));
vi.mock("./api", () => api);

import { DOLLARS_HINT } from "./dollars";
import { activeView, applySnapshot, emptySnapshot, setActiveView, shownRun } from "./store";
import Dashboard from "./views/Dashboard";

let dispose: (() => void) | undefined;

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date(2027, 0, 2, 20));
  api.getLoot.mockReset().mockResolvedValue({ characters: [], error: "" });
});

afterEach(() => {
  dispose?.();
  document.body.replaceChildren();
  applySnapshot(emptySnapshot());
  flush();
  vi.useRealTimers();
});

const open = () => {
  dispose = render(() => <Dashboard />, document.body);
  flush();
};
const settle = async (ms = 0) => {
  await vi.advanceTimersByTimeAsync(ms);
  flush();
};
const blocks = () => [...document.querySelectorAll<HTMLButtonElement>("button[aria-pressed]")];
const played = (day: number, partial: Partial<PlaySessionDTO>): PlaySessionDTO => ({
  started_at: new Date(2027, 0, day, 15).toISOString(),
  ended_at: new Date(2027, 0, day, 17).toISOString(),
  active: false,
  server: "Europe",
  fame: 0,
  silver: 0,
  respec: 0,
  respec_silver: 0,
  kills: 0,
  deaths: 0,
  loot: 0,
  ...partial,
});

it("tells in dollars the silver of the session, by the prices of its server", () => {
  open();
  const hinted = (server: string, silver: number) => {
    applySnapshot({
      ...emptySnapshot(),
      server: { name: "Europe", known: true },
      dollars: {
        premium_usd: 14.95,
        premium_silver: 37_076_250,
        gold_price: 9887,
        seen_at: "2027-01-01T03:37:08Z",
      },
      play_sessions: [
        played(2, { active: true, server, fame: 1_000_000, silver, respec: 1_000_000 }),
      ],
    });
    flush();
    return [...document.querySelectorAll(`[title="${DOLLARS_HINT}"]`)].map(
      (e) => e.closest("button")?.textContent,
    );
  };
  expect(hinted("Europe", 1_000_000)).toEqual(["Silver1,000,000500,000 per hour≈ US$0.40"]);
  expect(hinted("Europe", 0)).toEqual([]);
  expect(hinted("Asia", 1_000_000)).toEqual([]);
});

it("charts the last days of the number that was clicked", () => {
  const heading = () => document.querySelector("#week-heading")?.textContent;
  const bars = () => [...document.querySelectorAll("ol li")].map((li) => li.textContent);
  const last = () => document.querySelectorAll<HTMLElement>("ol li:last-child span");
  const heights = () =>
    [...document.querySelectorAll<HTMLElement>("ol li span:nth-child(2)")].map(
      (bar) => bar.style.height,
    );
  applySnapshot({
    ...emptySnapshot(),
    play_sessions: [
      played(2, { active: true, fame: 1_000_000, silver: 10 }),
      played(2, { fame: 1_000_000 }),
      played(1, { fame: 500_000, silver: 1200 }),
      played(-4, { fame: 1_000_000 }), // December 27
      played(-5, { fame: 9_000_000 }), // too long ago
    ],
  });
  open();
  expect(heading()).toBe("Fame, last 7 days");
  expect(bars()).toEqual(["1MSun", "0Mon", "0Tue", "0Wed", "0Thu", "500KFri", "2MToday"]);
  expect(heights()).toEqual(["39%", "0%", "0%", "0%", "0%", "19.5%", "78%"]);
  const empty = document.querySelector<HTMLElement>("ol li:nth-child(2) span:nth-child(2)");
  expect(empty?.style.minHeight).toBe("2px"); // a day without any still has its place
  expect(last()[0]?.className).toContain("font-semibold");
  expect(last()[1]?.className).toContain("bg-fame-bar");
  expect(document.querySelector("ol li:last-child")?.getAttribute("title")).toBe(
    "2027-01-02: 2,000,000",
  );
  expect(blocks().map((b) => b.getAttribute("aria-pressed"))).toEqual(["true", "false", "false"]);
  blocks()[2]?.click();
  flush();
  expect(heading()).toBe("Silver, last 7 days");
  expect(bars().slice(-2)).toEqual(["1.2KFri", "10Today"]);
  expect(blocks().map((b) => b.getAttribute("aria-pressed"))).toEqual(["false", "false", "true"]);
  expect(last()[1]?.className).toContain("bg-silver-bar");
  blocks()[1]?.click();
  flush();
  expect(heading()).toBe("ReSpec, last 7 days");
  expect(bars()).toEqual([]);
  expect(document.body.textContent).toContain("What you gain each day appears here.");
  applySnapshot({
    ...emptySnapshot(),
    play_sessions: [played(2, { respec: 7, respec_silver: 9 })],
  });
  flush();
  expect(bars().at(-1)).toBe("7Today");
  expect(last()[1]?.className).toContain("bg-respec-bar");
});

it("shows the last items of the current character", async () => {
  const record = (item: string, partial: Partial<LootRecordDTO> = {}) =>
    ({
      item,
      item_name: item,
      amount: 1,
      quality: 0,
      value: 5,
      valued: true,
      black_market: 0,
      ...partial,
    }) as LootRecordDTO;
  const characters = (own: LootRecordDTO[]) =>
    [
      { current: false, records: [record("OTHER")] },
      { current: true, records: own },
    ] as LootDTO["characters"];
  api.getLoot.mockResolvedValue({
    characters: characters([
      record("BAG", { amount: 1200, quality: 2, value: 61300, black_market: 70000 }),
      ...["B", "C", "D", "E", "F"].map((item) => record(item)),
    ]),
    error: "",
  });
  const items = () =>
    [...document.querySelectorAll('[aria-labelledby="latest-loot-heading"] li')].map((li) =>
      [...li.querySelectorAll("p")].map((p) => p.textContent).join(" | "),
    );
  open();
  expect(items()).toEqual([]);
  await settle();
  expect(items()).toEqual([
    "1,200 × BAG | 61,300 | Good | Black Market: 70,000",
    "B | 5",
    "C | 5",
    "D | 5",
    "E | 5",
  ]);
  api.getLoot.mockResolvedValue({ characters: characters([record("NEW")]), error: "" });
  await settle(5000);
  expect(items()).toEqual(["NEW | 5"]);
});

it("shows the pictures of the game on the three main numbers", () => {
  applySnapshot({ ...emptySnapshot(), game_data: { folder: "game", items: 1 } });
  open();
  expect(
    blocks().map((b) => [
      b.querySelector("span")?.textContent,
      b.querySelector("img")?.getAttribute("src"),
    ]),
  ).toEqual([
    ["Fame", "/game-icons/HEADLINE_FAME_PVE.png"],
    ["ReSpec", "/game-icons/HEADLINE_FAMEPOINTS.png"],
    ["Silver", "/game-icons/icon_silver.png"],
  ]);
});

it("says when the loot cannot be read", async () => {
  api.getLoot.mockRejectedValue(new Error("denied"));
  open();
  await settle();
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("denied");
  expect(document.body.textContent).not.toContain("What you take appears here.");
});

it("lists the newest runs, and opens the one that was clicked", () => {
  setActiveView("dashboard");
  const run = (minute: number, partial: Partial<DungeonRunDTO> = {}) =>
    ({
      entered_at: new Date(2027, 0, 2, 19, minute).toISOString(),
      exited_at: new Date(2027, 0, 2, 19, minute + 1).toISOString(),
      mode: "Solo",
      faction: "",
      tier: -1,
      level: -1,
      status: "Done",
      rarity: "",
      difficulty: "",
      silver: 1000,
      loot_value: minute,
      fame: 0,
      ...partial,
    }) as DungeonRunDTO;
  const active = run(50, { status: "Active", mode: "Unknown", tier: 4, level: 2, fame: 1234 });
  const done = [1, 2, 3, 4, 5].map((minute) => run(minute));
  applySnapshot({ ...emptySnapshot(), active_dungeon: active, recent_runs: done });
  open();
  const rows = () => [
    ...document.querySelectorAll<HTMLButtonElement>(
      '[aria-labelledby="recent-runs-heading"] button',
    ),
  ];
  expect(rows().map((row) => row.textContent)).toEqual([
    "Type not known yetT5.2, 19:50, Active1,050 silver1,234 fame",
    "Solo Dungeon19:051,005 silver",
    "Solo Dungeon19:041,004 silver",
    "Solo Dungeon19:031,003 silver",
  ]);
  rows()[2]?.click();
  flush();
  expect(activeView()).toBe("dungeons");
  expect(shownRun()).toBe(done[3]?.entered_at);
  setActiveView("dashboard");
});
