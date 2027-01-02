import type { PlaySessionDTO, StatValues } from "./api";
import { formatInt } from "./format";
import { lastDays, localDate } from "./progress";

const HOUR_MS = 3_600_000;
const MINUTE_MS = 60_000;

export function sessionMs(session: PlaySessionDTO): number {
  return Date.parse(session.ended_at) - Date.parse(session.started_at);
}

/** What was gained per hour of the session, as text. */
export function perHour(amount: number, session: PlaySessionDTO | undefined): string {
  const ms = session ? sessionMs(session) : 0;
  // Under a minute the rate says nothing: one kill would read as millions.
  return ms >= MINUTE_MS ? formatInt((amount * HOUR_MS) / ms) : "—";
}

/** What the sessions of each of the last days gave. Each one counts on the day it began. */
export function byDay(
  sessions: PlaySessionDTO[],
  key: keyof StatValues,
  days: number,
  now: Date,
): { date: string; value: number }[] {
  const sums = new Map(lastDays(localDate(now), days).map((date) => [date, 0]));
  for (const session of sessions) {
    const date = localDate(new Date(session.started_at));
    const sum = sums.get(date);
    if (sum !== undefined) {
      sums.set(date, sum + session[key]);
    }
  }
  return [...sums].map(([date, value]) => ({ date, value }));
}
