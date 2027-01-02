import { afterEach, expect, it, vi } from "vitest";
import type { PlaySessionDTO } from "./api";
import { byDay } from "./playSession";

afterEach(() => {
  vi.unstubAllEnvs();
});

it("counts a session on the local day it began", () => {
  vi.stubEnv("TZ", "America/Sao_Paulo"); // where late evening is already tomorrow in UTC
  const session = (started_at: string, ended_at: string, fame: number) =>
    ({ started_at, ended_at, fame }) as PlaySessionDTO;
  const sessions = [
    session("2027-01-02T12:00:00Z", "2027-01-02T13:00:00Z", 1),
    session("2027-01-02T02:30:00Z", "2027-01-02T03:30:00Z", 10), // 23:30 to 00:30
    session("2027-01-01T12:00:00Z", "2027-01-01T13:00:00Z", 100),
    session("2026-12-31T12:00:00Z", "2026-12-31T13:00:00Z", 1000), // too long ago
  ];
  expect(byDay(sessions, "fame", 2, new Date("2027-01-02T23:00:00Z"))).toEqual([
    { date: "2027-01-01", value: 110 },
    { date: "2027-01-02", value: 1 },
  ]);
});
