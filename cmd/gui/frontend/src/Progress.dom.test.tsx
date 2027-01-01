// @vitest-environment jsdom

import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { CharacterDTO, ProgressDTO } from "./api";

const api = vi.hoisted(() => ({ getProgress: vi.fn() }));
vi.mock("./api", () => api);

import { REFRESH_MS } from "./history";
import { applySnapshot, emptySnapshot } from "./store";
import Progress from "./views/Progress";

const profile = (date: string, pve: number) => ({
  date,
  read_at: `${date}T12:00:00`,
  pvp: 10,
  pve,
  gathering: 30,
  crafting: 40,
  players_killed: 1,
});

const day = (date: string, total: number, gained: number, away: number, pve?: number) => ({
  date,
  total,
  gained,
  away,
  pve: 0,
  gathering: 0,
  crafting: 0,
  fishing: 0,
  types: pve === undefined ? null : { pvp: 10, pve, gathering: 30, crafting: 40 },
});

function hero(more: Partial<CharacterDTO> = {}): CharacterDTO {
  return {
    name: "Hero",
    server: "Europe",
    current: true,
    started_at: "2026-12-25T09:00:00",
    start_total: 1000,
    total: 2900,
    days: [day("2026-12-25", 1300, 300, 0, 1200), day("2026-12-27", 2900, 600, 1000, 2700)],
    profiles: [profile("2026-12-25", 1200), profile("2026-12-27", 2700)],
    types: { pvp: 10, pve: 2700, gathering: 30, crafting: 40 },
    untyped: 0,
    types_since: null,
    respec: null,
    faction: "",
    rank: null,
    standing_ranks: {},
    points: {},
    ...more,
  };
}

let dispose: (() => void) | undefined;
let saved: Map<string, string>;

beforeEach(() => {
  vi.useFakeTimers({ now: new Date(2026, 11, 27, 15) });
  saved = new Map();
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => saved.get(key) ?? null,
    setItem: (key: string, value: string) => saved.set(key, value),
  });
});

function close() {
  dispose?.();
  dispose = undefined;
  document.body.replaceChildren();
}

afterEach(() => {
  close();
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  vi.useRealTimers();
  api.getProgress.mockReset();
});

async function settle(ms = 0) {
  await vi.advanceTimersByTimeAsync(ms);
  flush();
}

async function open(progress?: Partial<ProgressDTO>) {
  close();
  if (progress) {
    const nothing = { characters: [], error: "", challenge: null, faction_daily: [] };
    api.getProgress.mockResolvedValue({ ...nothing, ...progress });
  }
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(() => <Progress />, root);
  flush();
  await settle();
}

const text = () => document.body.textContent ?? "";
const alert = () => document.querySelector('[role="alert"]')?.textContent;
const button = (label: string) =>
  [...document.querySelectorAll("button")].find((b) => b.textContent === label);
const click = (label: string) => {
  button(label)?.click();
  flush();
};
const pressed = () =>
  [...document.querySelectorAll('button[aria-pressed="true"]')].map((b) => b.textContent);
const charts = () =>
  [...document.querySelectorAll("svg")].map((svg) => svg.getAttribute("aria-label"));

it("shows the total, its start, and the fame by type", async () => {
  await open({ characters: [hero()] });
  expect(text()).toContain("2,900+1,900 since the start");
  expect(text()).toContain("Started at 1,000 on 2026-12-25 09:00");
  expect(text()).toContain("Profile last read on 2026-12-27 12:00.");
  expect(text()).toContain("PvE2,700+1,500 today");
  expect(text()).toContain("Gathering30Crafting40Fishing0Not counted yet"); // no gain, no line
  expect(text()).not.toContain("has no type yet");
  expect(document.querySelector("select")).toBeNull();
});

it("follows the types and fishing during play", async () => {
  const today = { ...day("2026-12-27", 2900, 600, 0, 2700), pve: 100, fishing: 45 };
  const before = { ...day("2026-12-26", 2300, 300, 0, 2600), pve: 50, fishing: 20 };
  await open({
    characters: [
      hero({ days: [before, today], types_since: "2026-12-26T08:00:00", untyped: 1234 }),
    ],
  });
  expect(text()).toContain("PvE2,700+100 today");
  expect(text()).toContain("Fishing65+45 todaySince Dec 26");
  expect(text()).toContain("1,234 fame has no type yet.");
});

it("shows what was seen when no profile was read", async () => {
  const today = { ...day("2026-12-27", 2900, 600, 0), pve: 100, gathering: 9 };
  const before = { ...day("2026-12-26", 2300, 300, 0), pve: 50, gathering: 1 };
  await open({
    characters: [
      hero({
        days: [before, today],
        profiles: [],
        types: null,
        types_since: "2026-12-26T08:00:00",
      }),
    ],
  });
  expect(text()).toContain("Only what was gained with Albion Lens open.");
  expect(text()).toContain("PvP–PvE150+100 todayGathering10+9 todayCrafting0Fishing0Since Dec 26");
  const table = [...document.querySelectorAll("section")].find(
    (s) => s.getAttribute("aria-label") === "PvE by day",
  );
  expect(table?.querySelector("tbody")?.textContent).toBe("Dec 27+100no dataDec 26+50no data");
});

const summary = () =>
  [
    ...(document.querySelectorAll('[aria-label="Total fame in this period"] .grid > div') ?? []),
  ].map((card) => [...card.querySelectorAll("p")].map((p) => p.textContent));

it("sums up the period", async () => {
  const days = [
    day("2026-12-13", 1100, 100, 0),
    day("2026-12-20", 1300, 200, 0),
    day("2026-12-26", 1500, 200, 0),
    day("2026-12-27", 1525, 25, 0),
  ];
  await open({ characters: [hero({ days })] });
  expect(summary()).toEqual([
    ["Average per day played", "131", "4 days played"],
    ["Best day", "200", "Dec 20"],
    ["Compared with the 30 days before", "–", "Needs 60 days of history"],
  ]);
  expect(text()).not.toContain("leave out");
  click("7 days");
  expect(summary()).toEqual([
    ["Average per day played", "113", "2 days played"],
    ["Best day", "200", "Dec 26"],
    ["Compared with the 7 days before", "+13%", "225 now, 200 before"],
  ]);
  click("All");
  expect(summary()[2]).toEqual(["Compared with before", "–", "Choose a shorter period to compare"]);
});

it("sums up a period with less play, or none", async () => {
  const start = day("2026-12-01", 1100, 100, 0);
  await open({
    characters: [
      hero({ days: [start, day("2026-12-18", 1500, 400, 0), day("2026-12-27", 1600, 100, 0)] }),
    ],
  });
  click("7 days");
  expect(summary()[0]?.[2]).toBe("1 day played");
  expect(summary()[2]).toEqual(["Compared with the 7 days before", "-75%", "100 now, 400 before"]);
  await open({ characters: [hero({ days: [start] })] });
  expect(summary()).toEqual([
    ["Average per day played", "0", "0 days played"],
    ["Best day", "0", "No fame in this period"],
    ["Compared with the 7 days before", "–", "0 now, 0 before"],
  ]);
});

it("shows no sign when the period equals the one before", async () => {
  const days = [
    day("2026-12-14", 1100, 100, 0),
    day("2026-12-20", 1300, 200, 0),
    day("2026-12-27", 1600, 300, 0),
  ];
  await open({ characters: [hero({ days })] });
  click("7 days");
  expect(summary()[2]).toEqual(["Compared with the 7 days before", "0%", "300 now, 300 before"]);
});

it("tells what the average leaves out", async () => {
  await open({ characters: [hero()] });
  expect(summary()[1]).toEqual(["Best day", "600", "Dec 27"]);
  expect(text()).toContain("leave out 1,000 fame earned while not tracked.");
});

it("draws the chosen numbers and remembers the choice", async () => {
  await open({ characters: [hero()] });
  expect(pressed()).toEqual([
    "30 days",
    "Gain per day",
    "Total fame",
    "PvP",
    "PvE",
    "Gathering",
    "Crafting",
    "Fishing",
    "ReSpec",
  ]);
  expect(charts()).toEqual([
    "Total fame: +1,900 in 30 days",
    "PvP: +0 in 30 days",
    "PvE: +1,500 in 30 days",
    "Gathering: +0 in 30 days",
    "Crafting: +0 in 30 days",
  ]);
  expect(document.querySelector("svg")?.querySelectorAll("rect")).toHaveLength(30);

  for (const label of [
    "PvP",
    "Gathering",
    "Crafting",
    "Fishing",
    "ReSpec",
    "All",
    "Total",
    "Players killed",
  ]) {
    click(label);
  }
  for (let i = 0; i < 2; i++) {
    expect(pressed()).toEqual(["All", "Total", "Total fame", "PvE", "Players killed"]);
    expect(charts()).toEqual([
      "Total fame: +1,900 in 3 days",
      "PvE: +1,500 in 3 days",
      "Players killed: +0 in 3 days",
    ]);
    expect(document.querySelectorAll("svg path")).toHaveLength(3);
    await open(); // as in the next start
  }
  for (const label of ["Total fame", "PvE", "Players killed"]) {
    click(label);
  }
  expect(charts()).toEqual([]);
  expect(text()).toContain("Nothing selected.");
});

it("scales the bars and marks days without data", async () => {
  await open({ characters: [hero()] });
  click("7 days");
  const bars = (chart: number) =>
    [...(document.querySelectorAll("svg")[chart]?.querySelectorAll("rect") ?? [])].map((bar) => [
      bar.getAttribute("class"),
      Math.round(Number(bar.getAttribute("height"))),
    ]);
  const none = ["fill-mist/50", 3];
  // 300, nothing, 1600: the highest one takes the full height.
  expect(bars(0)).toEqual([
    none,
    none,
    none,
    none,
    ["fill-gold", 25],
    ["fill-gold", 0],
    ["fill-gold", 134],
  ]);
  expect(bars(2)).toEqual([none, none, none, none, none, none, ["fill-gold", 134]]);
});

it("draws totals from the lowest to the highest, over the missing days", async () => {
  const shape = (chart: number) => {
    const path = document.querySelectorAll("svg")[chart]?.querySelector("path")?.getAttribute("d");
    return path
      ?.slice(1)
      .split(" L")
      .map((point) => point.split(" ").map((n) => Math.round(Number(n))));
  };
  await open({ characters: [hero()] });
  click("7 days");
  click("Total");
  // Dec 25, 26 and 27 are the last three of seven columns.
  expect(shape(0)).toEqual([
    [643, 146],
    [786, 146],
    [929, 12],
  ]);
  expect(shape(2)).toEqual([
    [643, 146],
    [929, 12],
  ]);
  const days = [day("2026-12-25", 1300, 300, 0, 1200), day("2026-12-27", 2900, 600, 0, 1200)];
  await open({ characters: [hero({ days })] });
  expect(shape(2)).toEqual([
    [643, 146],
    [929, 146],
  ]);
});

it("starts with the usual choice when the stored one cannot be read", async () => {
  saved.set("albion-lens.progress.v1", "{bad");
  await open({ characters: [hero()] });
  expect(pressed().slice(0, 2)).toEqual(["30 days", "Gain per day"]);
  vi.stubGlobal("localStorage", {
    getItem: () => {
      throw new Error("denied");
    },
  });
  await open();
  expect(pressed().slice(0, 2)).toEqual(["30 days", "Gain per day"]);
});

it("keeps the choice for this run when it cannot be stored", async () => {
  await open({ characters: [hero()] });
  click("90 days");
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => saved.get(key) ?? null,
    setItem: () => {
      throw new Error("full");
    },
  });
  click("7 days");
  await open();
  expect(pressed()).toContain("7 days"); // not the stored 90
  vi.stubGlobal("localStorage", undefined);
  click("All");
  await open();
  expect(pressed()).toContain("All");
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => saved.get(key) ?? null,
    setItem: (key: string, value: string) => saved.set(key, value),
  });
  click("30 days");
  await open();
  expect(pressed()).toContain("30 days");
});

it("tells the value of the day under the pointer", async () => {
  await open({ characters: [hero()] });
  click("7 days");
  const svg = document.querySelector("svg") as SVGSVGElement;
  svg.getBoundingClientRect = () => ({ left: 100, width: 700 }) as DOMRect;
  const value = () => svg.parentElement?.querySelector("p")?.textContent;
  const point = (x: number) => {
    svg.dispatchEvent(new MouseEvent("pointermove", { clientX: x, bubbles: true }));
    flush();
    return value();
  };
  expect(value()).toBe("+1,900 in 7 days");
  expect(point(790)).toBe("Dec 27: +1,600 (1,000 while not tracked)");
  expect(point(900)).toBe("Dec 27: +1,600 (1,000 while not tracked)");
  expect(point(650)).toBe("Dec 26: +0");
  expect(point(0)).toBe("Dec 21: no data");
  svg.dispatchEvent(new MouseEvent("pointerleave"));
  flush();
  expect(value()).toBe("+1,900 in 7 days");
  click("Total");
  expect(point(790)).toBe("Dec 27: 2,900");
  expect(point(650)).toBe("Dec 26: 1,300");
});

it("lists the values by day, newest first", async () => {
  await open({ characters: [hero()] });
  const rows = (chart: number) =>
    [...(document.querySelectorAll("table")[chart]?.querySelectorAll("tbody tr") ?? [])].map((r) =>
      [...r.children].map((cell) => cell.textContent),
    );
  expect(rows(0)).toEqual([
    ["Dec 27", "+1,600 (1,000 while not tracked)", "2,900"],
    ["Dec 26", "+0", "1,300"],
    ["Dec 25", "+300", "1,300"],
  ]);
  expect(rows(2)).toEqual([
    ["Dec 27", "+1,500", "2,700"],
    ["Dec 25", "first reading", "1,200"],
  ]);
});

it("shows the ReSpec the character has and what it cost", async () => {
  const days = [
    { date: "2026-12-25", total: 900, gained: 100, silver: 70 },
    { date: "2026-12-27", total: 700, gained: 50, silver: 20 },
  ];
  await open({ characters: [hero({ respec: { since: "", total: 700, days } })] });
  expect(text()).toContain("ReSpec700+50 today20 silver spent on it today");
  expect(charts()).toContain("ReSpec: +150 in 30 days");
  click("Silver spent on ReSpec");
  expect(charts()).toContain("Silver spent on ReSpec: +90 in 30 days");
  const rows = [...document.querySelectorAll("table")]
    .slice(-2)
    .map((table) =>
      [...table.querySelectorAll("tbody tr")].map((r) =>
        [...r.children].map((cell) => cell.textContent),
      ),
    );
  expect(rows).toEqual([
    [
      ["Dec 27", "+50", "700"],
      ["Dec 26", "+0", "900"],
      ["Dec 25", "+100", "900"],
    ],
    [
      ["Dec 27", "+20", "90"],
      ["Dec 26", "+0", "70"],
      ["Dec 25", "+70", "70"],
    ],
  ]);
  await open({ characters: [hero()] });
  expect(text()).toContain("ReSpec–Change maps in the game to see it.");
});

it("shows the points gained and the Favor the character has", async () => {
  const points = {
    might: {
      since: "",
      total: null,
      days: [
        { date: "2026-12-25", total: null, gained: 18.239 },
        { date: "2026-12-27", total: null, gained: 0.8798 },
      ],
      daily: null,
    },
    favor: {
      since: "",
      total: 45331.7895,
      days: [{ date: "2026-12-27", total: 45331.7895, gained: 12.75 }],
      daily: null,
    },
  };
  await open({ characters: [hero({ points })] });
  expect(text()).toContain("PointsMight19+0.87 todayGained since Dec 25");
  expect(text()).toContain("Favor45,331+12 todayWhat you have now");
  expect(pressed()).not.toContain("Might");
  click("Might");
  click("Favor");
  expect(charts()).toContain("Might: +19 in 30 days");
  expect(charts()).toContain("Favor: +12 in 30 days");
  const rows = (label: string) =>
    [...document.querySelectorAll(`section[aria-label="${label} by day"] tbody tr`)].map((row) =>
      [...row.children].map((cell) => cell.textContent),
    );
  expect(rows("Might")).toEqual([
    ["Dec 27", "+0.87", "19"],
    ["Dec 26", "+0", "18"],
    ["Dec 25", "+18", "18"],
  ]);
  expect(rows("Favor")).toEqual([["Dec 27", "+12", "45,331"]]);

  await open({ characters: [hero()] });
  expect(text()).toContain("Might–Defeat a mob to see it.");
  expect(text()).toContain("Favor–Change maps in the game to see it.");
  // Only fights so far, and a file that lost its days.
  const fights = [{ date: "2026-12-27", total: null, gained: 3 }];
  const partial = {
    might: { since: "", total: null, days: [], daily: null },
    favor: { since: "", total: null, days: fights, daily: null },
  };
  await open({ characters: [hero({ points: partial })] });
  expect(text()).toContain("Might–Defeat a mob to see it.");
  expect(text()).toContain("Favor–+3 todayChange maps in the game to see it.");
  // Nothing left is not the same as not known.
  await open({
    characters: [hero({ points: { favor: { since: "", total: 0, days: [], daily: null } } })],
  });
  expect(text()).toContain("Favor0What you have now");
});

it("shows the challenge of the month and its daily bonus", async () => {
  // Behind UTC, so the game's day ends in the evening.
  vi.stubEnv("TZ", "America/New_York");
  expect(new Date(2026, 11, 27).getTimezoneOffset()).toBe(300);
  const challenge = {
    since: "",
    total: 9696.4651,
    days: [{ date: "2026-12-27", total: 9696.4651, gained: 86.2 }],
    daily: { day: "2026-12-27", points: 696.4651, checked: false },
  };
  const at = async (when: string, points = challenge, goals = { daily: 1200, total: 600000 }) => {
    vi.setSystemTime(new Date(when));
    await open({ characters: [hero({ points: { challenge: points } })], challenge: goals });
  };
  await at("2026-12-27T15:00:00Z");
  expect(text()).toContain("Challenge9,696 / 600,000+86 todayDaily bonus: 696 / 1,200");
  click("Challenge");
  expect(charts()).toContain("Challenge: +86 in 30 days");
  await at("2026-12-28T00:00:00Z");
  expect(text()).toContain("Challenge9,696 / 600,000+86 todayDaily bonus: 0 / 1,200");
  await at("2027-01-01T00:00:00Z");
  expect(text()).toContain("Challenge0 / 600,000");
  await at("2026-12-27T15:00:00Z", {
    ...challenge,
    daily: { day: "2026-12-27", points: 1200, checked: false },
  });
  expect(text()).toContain("Daily bonus: done");

  // The installed game was not found.
  await open({ characters: [hero({ points: { challenge } })] });
  expect(text()).toContain("Challenge9,696+86 todayDaily bonus: 696");
  expect(text()).not.toContain("Daily bonus: 696 /");
  // Only fights so far.
  const fights = [{ date: "2026-12-27", total: null, gained: 3 }];
  const partial = { challenge: { since: "", total: null, days: fights, daily: null } };
  const goals = { daily: 1200, total: 600000 };
  await open({ characters: [hero({ points: partial })], challenge: goals });
  expect(text()).toContain("Challenge–+3 todayChange maps in the game to see it.");
  await open({ characters: [hero()], challenge: goals });
  expect(text()).toContain("Challenge–Change maps in the game to see it.");
});

it("shows the points and the standing of the faction", async () => {
  const kind = (total: number, gained: number) => ({
    since: "",
    total,
    days: [{ date: "2026-12-27", total, gained }],
    daily: null,
  });
  const points = {
    faction_points: kind(162851.6601, 16.4202),
    faction_standing: kind(1400724.7388, 4.7289),
  };
  await open({ characters: [hero({ faction: "Fort Sterling", points })] });
  expect(text()).toContain("Faction Points162,851+16 todayFort Sterling");
  expect(text()).toContain("Faction Standing1,400,724+4.72 todayFort Sterling");
  click("Faction Points");
  click("Faction Standing");
  expect(charts()).toContain("Faction Points: +16 in 30 days");
  expect(charts()).toContain("Faction Standing: +4.72 in 30 days");

  const ranked = async (title: string, next: string, next_at: number) => {
    const rank = { title, next, next_at };
    await open({ characters: [hero({ faction: "Fort Sterling", points, rank })] });
  };
  await ranked("Paladin", "Paragon", 2000000);
  expect(text()).toContain("162,851+16 todayFort Sterling");
  expect(text()).toContain(
    "1,400,724 / 2,000,000+4.72 todayFort Sterling · Paladin\nNext: Paragon",
  );
  // The goal stays whole, and the next rank has its own line.
  const classOf = (tag: string, start: string) =>
    [...document.querySelectorAll(tag)].find((e) => e.textContent?.startsWith(start))?.className;
  expect(classOf("span", "/ 2,000,000")).toContain("whitespace-nowrap");
  expect(classOf("p", "Fort Sterling · Paladin")).toContain("whitespace-pre-line");
  await ranked("Archon on the Mountain", "", 0);
  expect(text()).toContain(
    "1,400,724+4.72 todayFort Sterling · Archon on the Mountain\nHighest rank",
  );
  await ranked("Paladin", "", 2000000); // the game has no title for the next one
  expect(text()).toContain("1,400,724 / 2,000,000+4.72 todayFort Sterling · PaladinStandings");

  // A new faction, before its first points.
  await open({ characters: [hero({ faction: "Martlock" })] });
  expect(text()).toContain("Faction Points–Martlock");
  expect(text()).toContain("Faction Standing–Martlock");
  await open({ characters: [hero()] });
  expect(text()).toContain("Faction Points–Join a faction and change maps to see it.");
  expect(text()).toContain("Faction Standing–Join a faction and change maps to see it.");
});

it("shows the standings outside the factions", async () => {
  await open({ characters: [hero()] });
  const unknown = "–Change maps in the game to see it.";
  expect(text()).toContain(
    `StandingsBrecilien Standing${unknown}Smuggler Standing${unknown}Antiquarian Standing${unknown}Draconic Insight${unknown}By day`,
  );
  const kind = (total: number, gained: number) => ({
    since: "",
    total,
    days: [{ date: "2026-12-27", total, gained }],
    daily: null,
  });
  const points = {
    standing_brecilien: kind(1323613.3323, 11),
    standing_smugglers: kind(10000000, 0),
    standing_antiquarian: kind(4312.6666, 0),
    standing_dragons: kind(0, 0),
  };
  const standing_ranks = {
    standing_brecilien: { title: "Honored", next: "Esteemed", next_at: 1800000 },
    standing_smugglers: { title: "Venerated", next: "", next_at: 0 },
    standing_dragons: { title: "Novice", next: "", next_at: 50000 }, // no title for the next one
  };
  await open({ characters: [hero({ points, standing_ranks })] });
  expect(text()).toContain(
    "Brecilien Standing1,323,613 / 1,800,000+11 todayHonored\nNext: Esteemed" +
      "Smuggler Standing10,000,000Venerated\nHighest rank" +
      "Antiquarian Standing4,312" +
      "Draconic Insight0 / 50,000NoviceBy day",
  );
  click("Brecilien Standing");
  expect(charts()).toContain("Brecilien Standing: +11 in 30 days");
});

it("shows what was gained and lost of the infamy", async () => {
  await open({ characters: [hero()] });
  expect(text()).toContain("Infamy–Change maps in the game to see it.");
  const infamy = (today: number) => ({
    infamy: {
      since: "",
      total: 27400,
      days: [
        { date: "2026-12-26", total: 27400 - today, gained: 100 },
        { date: "2026-12-27", total: 27400, gained: today },
      ],
      daily: null,
    },
  });
  const todayClass = () =>
    [...document.querySelectorAll("p")].find((p) => /^[+−]\d+ today$/.test(p.textContent ?? ""))
      ?.className;
  const bars = () =>
    [...document.querySelectorAll("svg[aria-label^=Infamy] rect")].slice(-2).map((bar) => ({
      top: Number(bar.getAttribute("y")),
      bottom: Number(bar.getAttribute("y")) + Number(bar.getAttribute("height")),
      lost: bar.getAttribute("class") === "fill-red-400",
    }));
  await open({ characters: [hero({ points: infamy(-160) })] });
  expect(text()).toContain("Infamy27,400−160 todayWhat you have now");
  expect(todayClass()).toContain("text-red-200");
  click("Infamy");
  expect(charts()).toContain("Infamy: −60 in 30 days");
  const [gain, loss] = bars();
  expect(gain?.bottom).toBeCloseTo(loss?.top ?? 0); // both start at the line of zero
  expect([gain?.lost, loss?.lost]).toEqual([false, true]);
  expect(loss?.bottom).toBeCloseTo(146);
  expect((loss?.bottom ?? 0) - (loss?.top ?? 0)).toBeCloseTo(
    1.6 * ((gain?.bottom ?? 0) - (gain?.top ?? 0)),
  );
  expect(text()).toContain("Dec 27−16027,400");

  await open({ characters: [hero({ points: infamy(6) })] });
  expect(text()).toContain("Infamy27,400+6 todayWhat you have now");
  expect(todayClass()).toContain("text-gold-bright");
  expect(bars().map((bar) => [bar.bottom, bar.lost])).toEqual([
    [146, false],
    [146, false],
  ]);
});

it("shows the daily reward of the faction", async () => {
  const note = async (points: number | null, checked = true, day = "2026-12-27") => {
    const daily = points === null ? null : { day, points, checked };
    const faction_points = { since: "", total: 9, days: [], daily };
    await open({
      characters: [hero({ faction: "Fort Sterling", points: { faction_points } })],
      faction_daily: [1250, 2500, 5000],
    });
    return [...document.querySelectorAll("p")].find((p) => p.textContent?.startsWith("Fort Ster"))
      ?.textContent;
  };
  const hint = "\nOpen the faction window in the game to check it.";
  expect(await note(16.4202)).toBe("Fort Sterling\nDaily reward: 16 / 1,250");
  expect(await note(16.4202, false)).toBe(`Fort Sterling\nDaily reward: 16 / 1,250${hint}`);
  expect(await note(1249.9)).toContain("1,249 / 1,250");
  expect(await note(1250)).toContain("1,250 / 2,500");
  expect(await note(4000)).toContain("4,000 / 5,000");
  expect(await note(5000, false)).toBe("Fort Sterling\nDaily rewards: done");
  expect(await note(16, true, "2026-12-26")).toBe(`Fort Sterling\nDaily reward: 0 / 1,250${hint}`);
  expect(await note(null)).toBe(`Fort Sterling\nDaily reward: 0 / 1,250${hint}`);
  await open({ characters: [hero({ faction: "Fort Sterling" })] }); // the game did not tell the goals
  expect(text()).toContain("Faction Points–Fort Sterling");
  expect(text()).not.toContain("Daily reward");
  await open({ characters: [hero()], faction_daily: [1250] });
  expect(text()).not.toContain("Daily reward");
  expect(text()).toContain("Faction Points–Join a faction and change maps to see it.");
});

it("groups what can be shown", async () => {
  await open({ characters: [hero()] });
  const groups = [...document.querySelectorAll("fieldset")].slice(2);
  expect(
    groups.map((group) => [
      group.querySelector("legend")?.textContent,
      ...[...group.querySelectorAll("button")].map((b) => b.textContent),
    ]),
  ).toEqual([
    ["Fame", "Total fame", "PvP", "PvE", "Gathering", "Crafting", "Fishing"],
    ["ReSpec", "ReSpec", "Silver spent on ReSpec"],
    ["Points", "Might", "Favor", "Challenge", "Infamy", "Faction Points", "Faction Standing"],
    [
      "Standings",
      "Brecilien Standing",
      "Smuggler Standing",
      "Antiquarian Standing",
      "Draconic Insight",
    ],
    ["Kills", "Players killed"],
  ]);
});

it("explains what is missing", async () => {
  await open({ characters: [] });
  expect(text()).toContain("No progress yet.");
  expect(text()).toContain("gain some fame or open your profile in the game.");
  expect(text()).not.toContain("change maps");
  applySnapshot({ ...emptySnapshot(), online: true });
  flush();
  expect(text()).not.toContain("does not know yet"); // the notice is above every page
  applySnapshot(emptySnapshot());
  await open({ characters: [hero({ profiles: [], types: null })] });
  expect(text()).toContain("No fame by type yet.");
  const days = [day("2026-12-25", 1300, 300, 0), day("2026-12-27", 2900, 600, 1000, 5)];
  await open({ characters: [hero({ days, profiles: [profile("2026-12-27", 5)] })] });
  expect(text()).not.toContain("No fame by type yet.");
  expect(charts()).toEqual(["Total fame: +1,900 in 30 days"]);
  expect(text().match(/Not enough days yet\./g)).toHaveLength(6);
});

it("needs two days to draw a total", async () => {
  const days = [day("2026-12-27", 2900, 1900, 0)];
  await open({ characters: [hero({ days, profiles: [], types: null })] });
  expect(charts()).toEqual(["Total fame: +1,900 in 30 days"]);
  click("Total");
  expect(charts()).toEqual([]);
  expect(text().match(/Not enough days yet\./g)).toHaveLength(7);
});

it("shows another character on request", async () => {
  const alt = hero({ name: "Alt", server: "Americas", current: false, total: 7777 });
  await open({ characters: [hero(), alt] });
  const select = document.querySelector("select") as HTMLSelectElement;
  expect([...select.options].map((o) => o.textContent)).toEqual([
    "Alt (Americas)",
    "Hero (Europe)",
  ]);
  expect(select.value).toBe("Europe/Hero");
  select.value = "Americas/Alt";
  select.dispatchEvent(new Event("change", { bubbles: true }));
  flush();
  expect(text()).toContain("7,777");
  // The pick stays when the order changes.
  api.getProgress.mockResolvedValue({ characters: [alt, hero()], error: "" });
  await settle(REFRESH_MS);
  expect(text()).toContain("7,777");
  expect(select.value).toBe("Americas/Alt");
});

it("follows who is playing until one is picked", async () => {
  const alt = hero({ name: "Alt", server: "Americas", total: 7777 });
  await open({ characters: [hero(), alt] });
  const select = document.querySelector("select") as HTMLSelectElement;
  expect(select.value).toBe("Europe/Hero");
  api.getProgress.mockResolvedValue({ characters: [alt, hero()], error: "" });
  await settle(REFRESH_MS);
  expect(text()).toContain("7,777");
  expect(select.value).toBe("Americas/Alt");
});

it("follows the game while open, and stops when closed", async () => {
  await open({ characters: [hero()] });
  api.getProgress.mockResolvedValue({ characters: [hero({ total: 3000 })], error: "" });
  await settle(REFRESH_MS);
  expect(text()).toContain("3,000");
  const calls = api.getProgress.mock.calls.length;
  close();
  await settle(REFRESH_MS * 3);
  expect(api.getProgress.mock.calls.length).toBe(calls);
});

it("ignores an answer that comes after it was closed", async () => {
  let answer: (progress: ProgressDTO) => void = () => {};
  let fail: (err: Error) => void = () => {};
  api.getProgress.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        answer = resolve;
      }),
  );
  await open();
  close();
  answer({ characters: [hero()], error: "", challenge: null, faction_daily: [] });
  await settle(REFRESH_MS * 2);
  api.getProgress.mockImplementationOnce(
    () =>
      new Promise((_, reject) => {
        fail = reject;
      }),
  );
  await open();
  close();
  fail(new Error("late"));
  await settle(REFRESH_MS * 2);
  expect(api.getProgress).toHaveBeenCalledTimes(2); // no refresh was scheduled
});

it("reports what could not be read and recovers", async () => {
  await open({ characters: [hero()], error: "Asia: bad file" });
  expect(alert()).toBe("Some histories could not be read. Asia: bad file");
  expect(text()).toContain("2,900");
  api.getProgress.mockRejectedValueOnce(new Error("boom"));
  await settle(REFRESH_MS);
  expect(alert()).toContain("boom");
  expect(text()).toContain("2,900");
  api.getProgress.mockResolvedValue({ characters: [hero()], error: "" });
  await settle(REFRESH_MS);
  expect(alert()).toBeUndefined();
});
