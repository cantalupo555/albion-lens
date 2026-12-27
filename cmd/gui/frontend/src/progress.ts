import type { CharacterDTO, FameProfileDTO } from "./api";

type ProfileNumber = "pvp" | "pve" | "gathering" | "crafting" | "players_killed";

export type MetricId = "total" | ProfileNumber;

export const METRICS: { id: MetricId; label: string }[] = [
  { id: "total", label: "Total fame" },
  { id: "pvp", label: "PvP" },
  { id: "pve", label: "PvE" },
  { id: "gathering", label: "Gathering" },
  { id: "crafting", label: "Crafting" },
  { id: "players_killed", label: "Players killed" },
];

export const FAME_TYPES: MetricId[] = ["pvp", "pve", "gathering", "crafting"];

/** 0 stands for all days since the first one. */
export const PERIODS = [7, 30, 90, 0];

export type Mode = "gain" | "total";

export interface Choice {
  days: number;
  mode: Mode;
  shown: MetricId[];
}

/** Turns what was saved into a choice this version can show. */
export function parseChoice(saved: unknown): Choice {
  const s = (saved ?? {}) as Partial<Record<keyof Choice, unknown>>;
  const shown = Array.isArray(s.shown) ? s.shown : ["total", ...FAME_TYPES];
  return {
    days: PERIODS.find((days) => days === s.days) ?? 30,
    mode: s.mode === "total" ? "total" : "gain",
    shown: METRICS.map((m) => m.id).filter((id) => shown.includes(id)),
  };
}

/** One day of a chart. null is a day without data, unlike a day without gain. */
export interface Point {
  date: string;
  gain: number | null;
  total: number | null;
  /** The part of the gain earned while the app was not following. */
  away: number;
}

const DAY_MS = 86_400_000;

// Dates are local calendar days. Counting them in UTC keeps a change of
// daylight saving from skipping or repeating one.
const toDay = (date: string) => Date.parse(`${date}T00:00:00Z`) / DAY_MS;
const fromDay = (day: number) => new Date(day * DAY_MS).toISOString().slice(0, 10);

export function localDate(now: Date): string {
  return fromDay(Date.UTC(now.getFullYear(), now.getMonth(), now.getDate()) / DAY_MS);
}

/** Like "Dec 27". */
export function formatDay(date: string): string {
  return new Date(`${date}T00:00:00Z`).toLocaleDateString("en-US", {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  });
}

/**
 * The points of one metric for the last days up to today. A total is known on
 * every day after the first, since it only changes with play. The others are
 * known only on days with a profile, and what was gained in between belongs to
 * the next one.
 */
export function series(
  character: CharacterDTO,
  metric: MetricId,
  days: number,
  today: string,
): Point[] {
  const known = new Map<string, Omit<Point, "date">>();
  if (metric === "total") {
    for (const d of character.days) {
      known.set(d.date, { gain: d.gained + d.away, total: d.total, away: d.away });
    }
  } else {
    let before: number | undefined;
    for (const p of character.profiles) {
      const total = p[metric];
      known.set(p.date, { gain: before === undefined ? null : total - before, total, away: 0 });
      before = total;
    }
  }
  const dates = [...known.keys()];
  const first = dates[0] ?? today;
  const last = Math.max(toDay(today), toDay(dates.at(-1) ?? today)); // the clock may have gone back
  const from = days > 0 ? last - days + 1 : toDay(first);

  const points: Point[] = [];
  let total: number | null = null;
  for (let day = Math.min(from, toDay(first)); day <= last; day++) {
    const date = fromDay(day);
    const value = known.get(date);
    total = value?.total ?? total;
    if (day < from) {
      continue; // only to know the total before the period
    }
    if (value) {
      points.push({ date, ...value });
    } else if (metric === "total" && total !== null) {
      points.push({ date, gain: 0, total, away: 0 });
    } else {
      points.push({ date, gain: null, total: null, away: 0 });
    }
  }
  return points;
}

export function gainOf(points: Point[]): number {
  return points.reduce((sum, p) => sum + (p.gain ?? 0), 0);
}

/** The last two profiles, for the gain between them. */
export function lastProfiles(character: CharacterDTO): {
  last?: FameProfileDTO;
  before?: FameProfileDTO;
} {
  return { last: character.profiles.at(-1), before: character.profiles.at(-2) };
}
