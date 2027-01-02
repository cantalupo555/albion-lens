import type {
  CharacterDTO,
  FameDayDTO,
  FameProfileDTO,
  FameTypesDTO,
  PointKind,
  StandingKind,
} from "./api";
import { formatAmount } from "./format";

export type FameType = keyof FameTypesDTO;

export type MetricId =
  "total" | FameType | "fishing" | "respec" | "respec_silver" | PointKind | "players_killed";

export const METRICS: { id: MetricId; label: string }[] = [
  { id: "total", label: "Total fame" },
  { id: "pvp", label: "PvP" },
  { id: "pve", label: "PvE" },
  { id: "gathering", label: "Gathering" },
  { id: "crafting", label: "Crafting" },
  { id: "fishing", label: "Fishing" },
  { id: "respec", label: "ReSpec" },
  { id: "respec_silver", label: "Silver spent on ReSpec" },
  { id: "might", label: "Might" },
  { id: "favor", label: "Favor" },
  { id: "challenge", label: "Challenge" },
  { id: "infamy", label: "Infamy" },
  { id: "faction_points", label: "Faction Points" },
  { id: "faction_standing", label: "Faction Standing" },
  { id: "standing_brecilien", label: "Brecilien Standing" },
  { id: "standing_smugglers", label: "Smuggler Standing" },
  { id: "standing_antiquarian", label: "Antiquarian Standing" },
  { id: "standing_dragons", label: "Draconic Insight" },
  { id: "players_killed", label: "Players killed" },
];

/** The standings outside the factions, in the order of the game. */
export const STANDINGS: StandingKind[] = [
  "standing_brecilien",
  "standing_smugglers",
  "standing_antiquarian",
  "standing_dragons",
];

/** How the page groups the metrics to choose from. */
export const GROUPS: { label: string; ids: MetricId[] }[] = [
  { label: "Fame", ids: ["total", "pvp", "pve", "gathering", "crafting", "fishing"] },
  { label: "ReSpec", ids: ["respec", "respec_silver"] },
  {
    label: "Points",
    ids: ["might", "favor", "challenge", "infamy", "faction_points", "faction_standing"],
  },
  { label: "Standings", ids: STANDINGS },
  { label: "Kills", ids: ["players_killed"] },
];

/** The types the game's profile shows. It has none for fishing. */
export const FAME_TYPES: FameType[] = ["pvp", "pve", "gathering", "crafting"];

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
  const shown = Array.isArray(s.shown) ? s.shown : ["total", ...FAME_TYPES, "fishing", "respec"];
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

/** The local days up to last, the oldest first. */
export function lastDays(last: string, count: number): string[] {
  return Array.from({ length: count }, (_, i) => fromDay(toDay(last) - count + 1 + i));
}

/** Like "Dec 27". */
export function formatDay(date: string): string {
  return new Date(`${date}T00:00:00Z`).toLocaleDateString("en-US", {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  });
}

type Known = Omit<Point, "date">;

function totalByDay(character: CharacterDTO): Map<string, Known> {
  return new Map(
    character.days.map((d) => [d.date, { gain: d.gained + d.away, total: d.total, away: d.away }]),
  );
}

function killsByDay(character: CharacterDTO): Map<string, Known> {
  const known = new Map<string, Known>();
  let before: number | undefined;
  for (const p of character.profiles) {
    const total = p.players_killed;
    known.set(p.date, { gain: before === undefined ? null : total - before, total, away: 0 });
    before = total;
  }
  return known;
}

/** PvP is only known from the profile. */
function seen(day: FameDayDTO, type: FameType): number {
  return type === "pvp" ? 0 : day[type];
}

function typeByDay(character: CharacterDTO, type: FameType): Map<string, Known> {
  const known = new Map<string, Known>();
  let before: number | undefined;
  for (const d of character.days) {
    const total = d.types?.[type];
    if (total !== undefined) {
      const gain = before === undefined ? seen(d, type) || null : Math.max(0, total - before);
      known.set(d.date, { gain, total, away: 0 });
      before = total;
    } else if (before === undefined && seen(d, type) > 0) {
      known.set(d.date, { gain: seen(d, type), total: null, away: 0 });
    }
  }
  return known;
}

function fishingByDay(character: CharacterDTO): Map<string, Known> {
  const since = sinceDay(character);
  const known = new Map<string, Known>();
  let total = 0;
  if (since) {
    known.set(since, { gain: 0, total, away: 0 });
  }
  for (const d of character.days) {
    if (d.fishing > 0) {
      total += d.fishing;
      known.set(d.date, { gain: d.fishing, total, away: 0 });
    }
  }
  return known;
}

/** The total of ReSpec is what the character has, and that of silver is all it paid. */
function reSpecByDay(character: CharacterDTO, metric: "respec" | "respec_silver") {
  let paid = 0;
  return new Map<string, Known>(
    character.respec?.days.map((d) => {
      paid += d.silver;
      const known =
        metric === "respec" ? { gain: d.gained, total: d.total } : { gain: d.silver, total: paid };
      return [d.date, { ...known, away: 0 }];
    }),
  );
}

/** Might has no total in the game, so its total is all that was seen being gained. */
function pointsByDay(character: CharacterDTO, kind: PointKind): Map<string, Known> {
  let gained = 0;
  return new Map(
    character.points[kind]?.days.map((d) => {
      gained += d.gained;
      return [d.date, { gain: d.gained, total: kind === "might" ? gained : d.total, away: 0 }];
    }),
  );
}

/**
 * The challenge as it is now. The game starts the month and the daily bonus
 * again at midnight UTC, which the history only knows after the next gain.
 */
export function challengeNow(
  character: CharacterDTO,
  now: Date,
): { total: number; daily: number } | undefined {
  const points = character.points.challenge;
  if (points?.total == null || !points.daily) {
    return undefined;
  }
  const today = now.toISOString().slice(0, 10);
  const { day, points: daily } = points.daily;
  return {
    total: day.slice(0, 7) === today.slice(0, 7) ? points.total : 0,
    daily: day === today ? daily : 0,
  };
}

/**
 * The faction points of the current day of the game, which begins at midnight
 * UTC. They are checked once the game told them.
 */
export function factionToday(
  character: CharacterDTO,
  now: Date,
): { points: number; checked: boolean } {
  const daily = character.points.faction_points?.daily;
  return daily?.day === now.toISOString().slice(0, 10) ? daily : { points: 0, checked: false };
}

/**
 * Tells the month of the game that the challenge total of a local day belongs
 * to. The game counts in UTC, and tells the exact day of the last total only.
 */
function challengeMonths(character: CharacterDTO): (date: string) => string {
  const points = character.points.challenge;
  const last = points?.days.filter((d) => d.total !== null).at(-1)?.date;
  return (date) => (date === last && points?.daily ? points.daily.day : date).slice(0, 7);
}

/** The local day Albion Lens began to tell the types. */
export function sinceDay(character: CharacterDTO): string | undefined {
  return character.types_since ? localDate(new Date(character.types_since)) : undefined;
}

function byDay(character: CharacterDTO, metric: MetricId): Map<string, Known> {
  switch (metric) {
    case "total":
      return totalByDay(character);
    case "players_killed":
      return killsByDay(character);
    case "fishing":
      return fishingByDay(character);
    case "respec":
    case "respec_silver":
      return reSpecByDay(character, metric);
    case "might":
    case "favor":
    case "challenge":
    case "infamy":
    case "faction_points":
    case "faction_standing":
    case "standing_brecilien":
    case "standing_smugglers":
    case "standing_antiquarian":
    case "standing_dragons":
      return pointsByDay(character, metric);
    default:
      return typeByDay(character, metric);
  }
}

/** The first day after which a day without a record is a day without gain. */
function followedFrom(character: CharacterDTO, metric: MetricId): string | undefined {
  switch (metric) {
    case "total":
      return character.days[0]?.date;
    case "players_killed":
    case "pvp":
      return undefined; // only a profile tells
    case "respec":
    case "respec_silver":
      return character.respec?.days[0]?.date;
    case "might":
    case "favor":
    case "challenge":
    case "infamy":
    case "faction_points":
    case "faction_standing":
    case "standing_brecilien":
    case "standing_smugglers":
    case "standing_antiquarian":
    case "standing_dragons":
      return character.points[metric]?.days[0]?.date;
    default:
      return sinceDay(character);
  }
}

/**
 * The points of one metric for the last days up to today. Days without play
 * keep the total once Albion Lens follows the metric, except that the challenge
 * starts again every month. Before that, and for what
 * only the profile shows, they have no data, and what was gained in between
 * belongs to the next day that has.
 */
export function series(
  character: CharacterDTO,
  metric: MetricId,
  days: number,
  today: string,
): Point[] {
  const known = byDay(character, metric);
  const followed = followedFrom(character, metric);
  const dates = [...known.keys()];
  const first = dates[0] ?? today;
  const last = Math.max(toDay(today), toDay(dates.at(-1) ?? today)); // the clock may have gone back
  const from = days > 0 ? last - days + 1 : toDay(first);

  const monthOf = challengeMonths(character);
  const points: Point[] = [];
  let total: number | null = null;
  let month = "";
  for (let day = Math.min(from, toDay(first)); day <= last; day++) {
    const date = fromDay(day);
    const value = known.get(date);
    if (metric === "challenge" && total !== null && date.slice(0, 7) > month) {
      total = 0;
    }
    if (value && value.total !== null) {
      total = value.total;
      month = monthOf(date);
    }
    if (day < from) {
      continue; // only to know the total before the period
    }
    if (value) {
      points.push({ date, ...value, total });
    } else if (followed && date > followed && total !== null) {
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

export interface Summary {
  /** Total fame gained in the period, with what was earned while not tracked. */
  gain: number;
  /** The part of the gain earned while not tracked. */
  away: number;
  /** Days on which a gain was seen. */
  played: number;
  /** What was seen being gained on such a day. null without one. */
  average: number | null;
  best: { date: string; gain: number } | null;
  /** The gain of as many days before. null when they were not all followed. */
  before: number | null;
}

/**
 * Sums up the total fame of a period. Fame earned while not tracked is booked
 * on the day it was found, so it counts for no day in the average and the best.
 */
export function summarize(character: CharacterDTO, days: number, today: string): Summary {
  const points = series(character, "total", days, today);
  const seen = points
    .map((p) => ({ date: p.date, gain: (p.gain ?? 0) - p.away }))
    .filter((d) => d.gain > 0);
  const sum = seen.reduce((total, d) => total + d.gain, 0);
  // All days have no period before them.
  const earlier = days > 0 ? series(character, "total", days * 2, today).slice(0, days) : [];
  return {
    gain: gainOf(points),
    away: points.reduce((total, p) => total + p.away, 0),
    played: seen.length,
    average: seen.length ? Math.round(sum / seen.length) : null,
    best: seen.reduce<Summary["best"]>((a, b) => (a && a.gain >= b.gain ? a : b), null),
    before: earlier.length && earlier[0]?.total !== null ? gainOf(earlier) : null,
  };
}

/** Infamy can also be lost, so a gain may be below zero. */
export function formatGain(gain: number): string {
  return `${gain < 0 ? "−" : "+"}${formatAmount(Math.abs(gain))}`;
}

/** What was gained today, 0 when nothing is known. */
export function gainToday(character: CharacterDTO, metric: MetricId, today: string): number {
  return gainOf(series(character, metric, 1, today).filter((p) => p.date === today));
}

/** What was seen being gained in a type since Albion Lens began to tell them. */
export function gainSeen(character: CharacterDTO, metric: FameType | "fishing"): number {
  return character.days.reduce(
    (sum, d) => sum + (metric === "fishing" ? d.fishing : seen(d, metric)),
    0,
  );
}

export function lastProfile(character: CharacterDTO): FameProfileDTO | undefined {
  return character.profiles.at(-1);
}
