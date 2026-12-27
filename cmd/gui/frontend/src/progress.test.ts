import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
import type { CharacterDTO, FameProfileDTO, ProgressDTO } from "./api";
import {
  formatDay,
  gainOf,
  lastProfiles,
  localDate,
  PERIODS,
  parseChoice,
  series,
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

  it("shows the other numbers only on days with a profile", () => {
    expect(series(hero, "pve", 0, "2026-12-28")).toEqual([
      { date: "2026-12-25", gain: null, total: 1200, away: 0 },
      { date: "2026-12-26", gain: null, total: null, away: 0 },
      { date: "2026-12-27", gain: 300, total: 1500, away: 0 },
      { date: "2026-12-28", gain: null, total: null, away: 0 },
    ]);
    const last = (metric: Parameters<typeof series>[1]) =>
      series(hero, metric, 1, "2026-12-27").map((p) => [p.gain, p.total]);
    expect(last("pvp")).toEqual([[2, 12]]);
    expect(last("gathering")).toEqual([[0, 13]]);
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
  expect(gainOf(series(hero, "pve", 0, "2026-12-28"))).toBe(300);
});

it("finds the last two profiles", () => {
  expect(lastProfiles(hero)).toEqual({ last: hero.profiles[1], before: hero.profiles[0] });
  expect(lastProfiles(alt)).toEqual({ last: undefined, before: undefined });
  const [first, second] = hero.profiles as [FameProfileDTO, FameProfileDTO];
  const third = { ...second, date: "2026-12-28" };
  expect(lastProfiles({ ...hero, profiles: [first, second, third] })).toEqual({
    last: third,
    before: second,
  });
});

it("uses the local calendar day", () => {
  expect(localDate(new Date(2026, 11, 27, 0, 5))).toBe("2026-12-27");
  expect(localDate(new Date(2026, 11, 27, 23, 55))).toBe("2026-12-27");
  expect(formatDay("2026-12-27")).toBe("Dec 27");
});

it("keeps only the choices it knows", () => {
  const all = ["total", "pvp", "pve", "gathering", "crafting"];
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
