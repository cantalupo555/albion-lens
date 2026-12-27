import type { PlaySessionDTO } from "./api";
import { formatInt } from "./format";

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
