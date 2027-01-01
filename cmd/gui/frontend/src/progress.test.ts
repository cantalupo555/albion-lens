import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
import type { CharacterDTO, FameDayDTO, ProgressDTO } from "./api";
import {
  challengeNow,
  factionToday,
  formatDay,
  GROUPS,
  gainOf,
  gainSeen,
  gainToday,
  lastProfile,
  localDate,
  METRICS,
  PERIODS,
  parseChoice,
  STANDINGS,
  series,
  summarize,
} from "./progress";

// The Go tests compare their output with this file, so both sides agree on it.
const fixture = JSON.parse(
  readFileSync(
    fileURLToPath(new URL("../../../../internal/gui/testdata/progress.json", import.meta.url)),
    "utf8",
  ),
) as ProgressDTO;
const [hero, alt] = fixture.characters as [CharacterDTO, CharacterDTO];

// Behind UTC and with daylight saving, unlike the machines that run the checks.
beforeAll(() => {
  vi.stubEnv("TZ", "America/New_York");
  expect(new Date(2026, 6, 1).getTimezoneOffset()).toBe(240);
  expect(new Date(2026, 0, 1).getTimezoneOffset()).toBe(300);
});
afterAll(() => {
  vi.unstubAllEnvs();
});

const day = (date: string, more: Partial<FameDayDTO> = {}): FameDayDTO => ({
  date,
  total: 0,
  gained: 0,
  away: 0,
  pve: 0,
  gathering: 0,
  crafting: 0,
  fishing: 0,
  types: null,
  ...more,
});

describe("series", () => {
  it("fills the total of days without play and leaves days before the start empty", () => {
    expect(series(hero, "total", 5, "2026-12-28")).toEqual([
      { date: "2026-12-24", gain: null, total: null, away: 0 },
      { date: "2026-12-25", gain: 300, total: 1300, away: 0 },
      { date: "2026-12-26", gain: 0, total: 1300, away: 0 },
      { date: "2026-12-27", gain: 600, total: 1900, away: 400 },
      { date: "2026-12-28", gain: 0, total: 1900, away: 0 },
    ]);
  });

  it("knows the total before the period", () => {
    expect(series(hero, "total", 2, "2027-01-10")).toEqual([
      { date: "2027-01-09", gain: 0, total: 1900, away: 0 },
      { date: "2027-01-10", gain: 0, total: 1900, away: 0 },
    ]);
  });

  const values = (c: CharacterDTO, metric: Parameters<typeof series>[1], today: string) =>
    series(c, metric, 0, today).map((p) => [p.date.slice(8), p.gain, p.total]);

  it("fills days without play once the types are followed, but not for PvP", () => {
    // Followed since Dec 27.
    expect(values(hero, "crafting", "2026-12-29")).toEqual([
      ["25", null, 4],
      ["26", null, null],
      ["27", 10, 14],
      ["28", 0, 14],
      ["29", 0, 14],
    ]);
    expect(values(hero, "pvp", "2026-12-28").at(-1)).toEqual(["28", null, null]);
    expect(values(hero, "players_killed", "2026-12-28").at(-1)).toEqual(["28", null, null]);
  });

  it("has no data while a followed character has no total by type", () => {
    const c = {
      ...alt,
      types_since: "2026-12-25T10:00:00Z",
      days: [day("2026-12-25", { gained: 9 }), day("2026-12-26", { pve: 30 })],
    };
    expect(values(c, "pve", "2026-12-28")).toEqual([
      ["26", 30, null],
      ["27", null, null],
      ["28", null, null],
    ]);
  });

  it("starts to follow on the local day, and fills only the days after it", () => {
    // Dec 26, 21:00 in New York.
    const since = { ...hero, types_since: "2026-12-27T02:00:00Z" };
    expect(values(since, "fishing", "2026-12-28")).toEqual([
      ["26", 0, 0],
      ["27", 45, 45],
      ["28", 0, 45],
    ]);
    expect(gainToday(since, "fishing", "2026-12-27")).toBe(45);
    // Only Dec 25 is known: the first followed day still has no data.
    const c = { ...since, days: hero.days.slice(0, 1) };
    expect(values(c, "crafting", "2026-12-28")).toEqual([
      ["25", null, 4],
      ["26", null, null],
      ["27", 0, 4],
      ["28", 0, 4],
    ]);
  });

  it("shows the ReSpec left and the silver paid so far", () => {
    expect(values(hero, "respec", "2026-12-28")).toEqual([
      ["25", 100, 900],
      ["26", 0, 900],
      ["27", 50, 700], // some was spent
      ["28", 0, 700],
    ]);
    expect(values(hero, "respec_silver", "2026-12-28")).toEqual([
      ["25", 10, 10],
      ["26", 0, 10],
      ["27", 20, 30],
      ["28", 0, 30],
    ]);
    const later = {
      ...hero,
      respec: { since: "", total: 5, days: hero.respec?.days.slice(1) ?? [] },
    };
    expect(series(later, "respec", 3, "2026-12-27").map((p) => p.gain)).toEqual([null, null, 50]);
    for (const metric of ["respec", "respec_silver"] as const) {
      expect(values(alt, metric, "2026-12-28")).toEqual([["28", null, null]]);
      expect(gainToday(alt, metric, "2026-12-28")).toBe(0);
    }
  });

  it("adds up the Might seen, and shows the Favor left", () => {
    expect(values(hero, "might", "2026-12-28")).toEqual([
      ["25", 1.7596, 1.7596],
      ["26", 0, 1.7596],
      ["27", 23.4921, 25.2517],
      ["28", 0, 25.2517],
    ]);
    // Dec 25 had no total yet.
    expect(values(hero, "favor", "2026-12-28")).toEqual([
      ["25", 0.4636, null],
      ["26", null, null],
      ["27", 6.19, 45331.7895],
      ["28", 0, 45331.7895],
    ]);
    const later = { date: "2026-12-29", total: null, gained: 2 };
    const favor = hero.points.favor;
    const c = { ...hero, points: { favor: favor && { ...favor, days: [...favor.days, later] } } };
    expect(values(c, "favor", "2026-12-30").slice(3)).toEqual([
      ["28", 0, 45331.7895],
      ["29", 2, 45331.7895],
      ["30", 0, 45331.7895],
    ]);
    // Some of it was spent, then all of it.
    const spent = [
      { date: "2026-12-28", total: 300, gained: 0 },
      { date: "2026-12-29", total: 0, gained: 0 },
      { ...later, date: "2026-12-30" },
    ];
    const poor = { ...hero, points: { favor: favor && { ...favor, days: spent } } };
    expect(values(poor, "favor", "2026-12-30").slice(-3)).toEqual([
      ["28", 0, 300],
      ["29", 0, 0],
      ["30", 2, 0],
    ]);
    expect(values(hero, "challenge", "2026-12-28")).toEqual([
      ["27", 696.4651, 696.4651],
      ["28", 0, 696.4651],
    ]);
    expect(values(hero, "faction_points", "2026-12-28")).toEqual([
      ["27", 16.4202, 162851.6601],
      ["28", 0, 162851.6601],
    ]);
    expect(values(hero, "standing_brecilien", "2026-12-28")).toEqual([
      ["27", 11, 1323613.3323],
      ["28", 0, 1323613.3323],
    ]);
    expect(values(hero, "faction_standing", "2026-12-28")).toEqual([
      ["27", 4.7289, 1400724.7388],
      ["28", 0, 1400724.7388],
    ]);
    for (const metric of [
      "might",
      "favor",
      "challenge",
      "faction_points",
      "faction_standing",
      ...STANDINGS,
    ] as const) {
      expect(values(alt, metric, "2026-12-28")).toEqual([["28", null, null]]);
      expect(gainToday(alt, metric, "2026-12-28")).toBe(0);
    }
  });

  it("follows the points of the faction before it follows the types", () => {
    const untyped = { ...hero, types_since: null };
    for (const metric of ["faction_points", "faction_standing", "standing_brecilien"] as const) {
      const total = hero.points[metric]?.total;
      expect(values(untyped, metric, "2026-12-29").slice(1)).toEqual([
        ["28", 0, total],
        ["29", 0, total],
      ]);
    }
  });

  it("follows every standing and the infamy from their own first day", () => {
    for (const metric of [...STANDINGS, "infamy"] as const) {
      const points = {
        since: "",
        total: 50,
        days: [
          { date: "2026-12-27", total: 30, gained: 0 },
          { date: "2026-12-29", total: 50, gained: 20 },
        ],
        daily: null,
      };
      const one = { ...hero, types_since: null, points: { [metric]: points } };
      expect(values(one, metric, "2026-12-30")).toEqual([
        ["27", 0, 30],
        ["28", 0, 30],
        ["29", 20, 50],
        ["30", 0, 50],
      ]);
    }
  });

  it("starts the challenge again with the month of the game", () => {
    const challenge = (days: [string, number | null][], daily: string) => ({
      ...hero,
      types_since: null, // followed from its own first day
      points: {
        challenge: {
          since: "",
          total: null,
          days: days.map(([date, total]) => ({ date, total, gained: 5 })),
          daily: { day: daily, points: 5, checked: false },
        },
      },
    });
    const december = challenge([["2026-12-30", 900]], "2026-12-30");
    expect(values(december, "challenge", "2027-01-02")).toEqual([
      ["30", 5, 900],
      ["31", 0, 900],
      ["01", 0, 0],
      ["02", 0, 0],
    ]);
    // The month was over in UTC, but not yet here.
    const early = challenge([["2026-12-31", 5]], "2027-01-01");
    expect(values(early, "challenge", "2027-01-01")).toEqual([
      ["31", 5, 5],
      ["01", 0, 5],
    ]);
    // And the other way around, east of UTC.
    const late = challenge([["2027-01-01", 905]], "2026-12-31");
    expect(values(late, "challenge", "2027-01-02")).toEqual([
      ["01", 5, 905],
      ["02", 0, 0],
    ]);
    // A day without a total changes neither what is known nor its month.
    const untold = challenge(
      [
        ["2026-12-30", null],
        ["2026-12-31", 5],
        ["2027-01-01", null],
      ],
      "2027-01-01",
    );
    expect(values(untold, "challenge", "2027-01-02")).toEqual([
      ["30", 5, null],
      ["31", 5, 5],
      ["01", 5, 5],
      ["02", 0, 5],
    ]);
    const unknown = challenge([["2026-12-31", null]], "2026-12-31");
    expect(values(unknown, "challenge", "2027-01-01")).toEqual([
      ["31", 5, null],
      ["01", null, null],
    ]);
    // Only the last total is known to be from another month than its day.
    const played = challenge(
      [
        ["2026-12-31", 900],
        ["2027-01-02", 5],
      ],
      "2027-01-02",
    );
    expect(values(played, "challenge", "2027-01-03")).toEqual([
      ["31", 5, 900],
      ["01", 0, 0],
      ["02", 5, 5],
      ["03", 0, 5],
    ]);
  });

  it("knows the challenge of now in the time of the game", () => {
    const at = (c: CharacterDTO, now: string) => challengeNow(c, new Date(now));
    expect(at(hero, "2026-12-27T23:59:59Z")).toEqual({ total: 696.4651, daily: 696.4651 });
    expect(at(hero, "2026-12-28T00:00:00Z")).toEqual({ total: 696.4651, daily: 0 });
    expect(at(hero, "2027-01-01T00:00:00Z")).toEqual({ total: 0, daily: 0 });
    expect(at(alt, "2026-12-27T12:00:00Z")).toBeUndefined();
    const known = hero.points.challenge;
    // The first of the month, when the game tells that there is nothing yet.
    const empty = { total: 0, daily: { day: "2027-01-01", points: 0, checked: false } };
    const fresh = { ...hero, points: { challenge: known && { ...known, ...empty } } };
    expect(at(fresh, "2027-01-01T12:00:00Z")).toEqual({ total: 0, daily: 0 });
    for (const missing of [{ total: null }, { daily: null }]) {
      const c = { ...hero, points: { challenge: known && { ...known, ...missing } } };
      expect(at(c, "2026-12-27T12:00:00Z")).toBeUndefined();
    }
  });

  it("knows the faction points of today in the time of the game", () => {
    const at = (now: string) => factionToday(hero, new Date(now));
    expect(at("2026-12-27T23:59:59Z")).toMatchObject({ points: 16.4202, checked: true });
    expect(at("2026-12-28T00:00:00Z")).toEqual({ points: 0, checked: false });
    expect(factionToday(alt, new Date("2026-12-27T12:00:00Z"))).toEqual({
      points: 0,
      checked: false,
    });
  });

  it("counts fishing from the day it was first followed", () => {
    const c = { ...hero, days: [...hero.days, day("2026-12-29", { fishing: 5 })] };
    expect(values(c, "fishing", "2026-12-30")).toEqual([
      ["27", 45, 45],
      ["28", 0, 45],
      ["29", 5, 50],
      ["30", 0, 50],
    ]);
    const none = { ...hero, days: [] };
    expect(values(none, "fishing", "2026-12-28")).toEqual([
      ["27", 0, 0],
      ["28", 0, 0],
    ]);
    expect(values(alt, "fishing", "2026-12-28")).toEqual([["28", null, null]]);
  });

  it("shows what was seen before the first profile, and only that on its day", () => {
    const types = { pvp: 9, pve: 5000, gathering: 0, crafting: 0 };
    const c = {
      ...hero,
      types_since: "2026-12-25T10:00:00Z",
      days: [
        day("2026-12-25", { pve: 70 }),
        day("2026-12-26", { pve: 30, types }),
        day("2026-12-27", { types: { ...types, pve: 4900 } }), // corrected by a profile
      ],
    };
    expect(values(c, "pve", "2026-12-27")).toEqual([
      ["25", 70, null],
      ["26", 30, 5000],
      ["27", 0, 4900],
    ]);
    expect(values(c, "pvp", "2026-12-27")).toEqual([
      ["26", null, 9],
      ["27", 0, 9],
    ]);
  });

  it("shows types on days with a profile before they were followed", () => {
    expect(series(hero, "pve", 0, "2026-12-28")).toEqual([
      { date: "2026-12-25", gain: null, total: 1200, away: 0 },
      { date: "2026-12-26", gain: null, total: null, away: 0 },
      { date: "2026-12-27", gain: 360, total: 1560, away: 0 },
      { date: "2026-12-28", gain: 0, total: 1560, away: 0 },
    ]);
    const last = (metric: Parameters<typeof series>[1]) =>
      series(hero, metric, 1, "2026-12-27").map((p) => [p.gain, p.total]);
    expect(last("pvp")).toEqual([[2, 12]]);
    expect(last("gathering")).toEqual([[10, 23]]);
    expect(last("crafting")).toEqual([[10, 14]]);
    expect(last("players_killed")).toEqual([[1, 2]]);
  });

  it("copes with no data and with a clock that went back", () => {
    expect(series(alt, "total", 0, "2026-12-28")).toEqual([
      { date: "2026-12-28", gain: null, total: null, away: 0 },
    ]);
    expect(series(alt, "pvp", 7, "2026-12-28")).toHaveLength(7);
    expect(series(hero, "total", 1, "2026-12-01").map((p) => p.date)).toEqual(["2026-12-27"]);
  });

  it("has every day once across a change of daylight saving", () => {
    const dates = series(hero, "total", 0, "2027-12-25").map((p) => p.date);
    expect(dates).toHaveLength(366);
    expect(new Set(dates).size).toBe(366);
  });
});

it("adds up the gains", () => {
  expect(gainOf(series(hero, "total", 0, "2026-12-28"))).toBe(900);
  expect(gainOf(series(hero, "pve", 0, "2026-12-28"))).toBe(360);
});

it("tells what was gained today and since the start", () => {
  expect(gainToday(hero, "pve", "2026-12-27")).toBe(360);
  expect(gainToday(hero, "fishing", "2026-12-27")).toBe(45);
  expect(gainToday(hero, "pve", "2026-12-28")).toBe(0);
  expect(gainToday(hero, "pve", "2026-12-01")).toBe(0); // the clock went back
  expect(gainToday(alt, "pve", "2026-12-27")).toBe(0);
  expect(gainSeen(hero, "pve")).toBe(60);
  expect(gainSeen(hero, "fishing")).toBe(45);
  expect(gainSeen(hero, "pvp")).toBe(0);
});

describe("summarize", () => {
  const on = (date: string, gained: number, away = 0) => ({ ...day(date), gained, away });
  // Totals are filled in, since the series needs them.
  const player = (...days: ReturnType<typeof on>[]): CharacterDTO => {
    let total = 1000;
    const all = days.map((d) => {
      total += d.gained + d.away;
      return { ...d, total };
    });
    return { ...alt, days: all };
  };

  it("averages the days played and finds the best one", () => {
    const c = player(on("2026-12-21", 100), on("2026-12-24", 301), on("2026-12-26", 0));
    expect(summarize(c, 7, "2026-12-27")).toEqual({
      gain: 401,
      away: 0,
      played: 2,
      average: 201,
      best: { date: "2026-12-24", gain: 301 },
      before: null,
    });
  });

  it("leaves fame earned while not tracked out of the days, not out of the gain", () => {
    const c = player(on("2026-12-25", 0, 500), on("2026-12-26", 50), on("2026-12-27", 20, 9000));
    expect(summarize(c, 7, "2026-12-27")).toMatchObject({
      gain: 9570,
      away: 9500,
      played: 2,
      average: 35,
      best: { date: "2026-12-26", gain: 50 },
      before: null,
    });
  });

  it("reads exactly the asked days, however long the history is", () => {
    for (const first of ["2026-10-01", "2026-12-13", "2026-12-14", "2026-12-26"]) {
      const points = series(player(on(first, 10)), "total", 14, "2026-12-27");
      expect(points).toHaveLength(14);
      expect([points[0]?.date, points[6]?.date]).toEqual(["2026-12-14", "2026-12-20"]);
    }
  });

  it("takes the first of two equal days", () => {
    const c = player(on("2026-12-25", 50), on("2026-12-27", 50));
    expect(summarize(c, 7, "2026-12-27").best?.date).toBe("2026-12-25");
  });

  it("compares with the days before only when all were followed", () => {
    const from = (first: string) =>
      player(on(first, 10), on("2026-12-20", 200), on("2026-12-21", 300), on("2026-12-27", 1));
    // Dec 21 to 27, after Dec 14 to 20.
    expect(summarize(from("2026-12-14"), 7, "2026-12-27")).toMatchObject({
      gain: 301,
      before: 210,
    });
    expect(summarize(from("2026-12-13"), 7, "2026-12-27")).toMatchObject({
      gain: 301,
      before: 200,
    });
    expect(summarize(from("2026-12-15"), 7, "2026-12-27").before).toBeNull();
    expect(summarize(from("2026-12-13"), 0, "2026-12-27")).toMatchObject({
      gain: 511,
      before: null,
    });
  });

  it("copes with no play", () => {
    const nothing = { gain: 0, away: 0, played: 0, average: null, best: null };
    expect(summarize(alt, 7, "2026-12-27")).toEqual({ ...nothing, before: null });
    const c = player(on("2026-12-01", 10));
    expect(summarize(c, 7, "2026-12-27")).toEqual({ ...nothing, before: 0 });
  });
});

it("finds the last profile", () => {
  expect(lastProfile(hero)).toBe(hero.profiles[1]);
  expect(lastProfile(alt)).toBeUndefined();
});

it("uses the local calendar day", () => {
  expect(localDate(new Date(2026, 11, 27, 0, 5))).toBe("2026-12-27");
  expect(localDate(new Date(2026, 11, 27, 23, 55))).toBe("2026-12-27");
  expect(formatDay("2026-12-27")).toBe("Dec 27");
});

it("has every metric in one group, in the same order", () => {
  expect(GROUPS.flatMap((group) => group.ids)).toEqual(METRICS.map((m) => m.id));
});

it("keeps only the choices it knows", () => {
  const all = ["total", "pvp", "pve", "gathering", "crafting", "fishing", "respec"];
  for (const saved of [null, undefined, 5, "x", {}, { days: 8, mode: "x", shown: "total" }]) {
    expect(parseChoice(saved)).toEqual({ days: 30, mode: "gain", shown: all });
  }
  expect(parseChoice({ days: 0, mode: "total", shown: ["crafting", "gone", "total"] })).toEqual({
    days: 0,
    mode: "total",
    shown: ["total", "crafting"],
  });
  expect(parseChoice({ shown: ["players_killed", "total"] }).shown).toEqual([
    "total",
    "players_killed",
  ]);
  expect(parseChoice({ shown: [] }).shown).toEqual([]);
  expect(PERIODS).toEqual([7, 30, 90, 0]);
  expect(PERIODS.map((days) => parseChoice({ days }).days)).toEqual(PERIODS);
});
