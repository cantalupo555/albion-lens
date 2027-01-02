process.env.TZ = "America/New_York";

import { describe, expect, it, vi } from "vitest";
import {
  formatAmount,
  formatClock,
  formatDateTime,
  formatElapsedMs,
  formatInt,
  formatTime,
  formatUptime,
  tierLabel,
} from "./format";

describe("formatAmount", () => {
  it("leaves fractions out, except in a small amount", () => {
    expect(
      [45331.7895, 1234567, 25.99, 10.5, 10, 9.999, 0.8798, 0.23999, 0].map(formatAmount),
    ).toEqual(["45,331", "1,234,567", "25", "10", "10", "9.99", "0.87", "0.23", "0"]);
  });

  it("is not misled by the sum of fractions", () => {
    expect(0.7 + 0.1).toBeLessThan(0.8);
    expect(formatAmount(0.7 + 0.1)).toBe("0.8");
    expect(formatAmount(29.999999999999996)).toBe("30");
  });
});

describe("formatInt", () => {
  it("groups thousands", () => {
    expect(formatInt(0)).toBe("0");
    expect(formatInt(1234567)).toBe("1,234,567");
    expect(formatInt(-999)).toBe("-999");
  });

  it("rounds fractional input to an integer", () => {
    expect(formatInt(1234.567)).toBe("1,235");
    expect(formatInt(1234.4)).toBe("1,234");
    expect(formatInt(1234.5)).toBe("1,235");
  });
});

describe("formatDateTime", () => {
  it("shows zero-padded local date and time", () => {
    expect(formatDateTime("2026-03-05T06:07:08")).toBe("2026-03-05 06:07");
    expect(formatDateTime("2026-01-10T02:30:00Z")).toBe("2026-01-09 21:30");
  });

  it("falls back on invalid input", () => {
    expect(formatDateTime("garbage")).toBe("—");
  });
});

describe("formatClock", () => {
  it("zero-pads local time components", () => {
    expect(formatClock(new Date(2026, 11, 6, 5, 4, 3))).toBe("05:04:03");
    expect(formatClock(new Date(2026, 11, 6, 15, 4, 5))).toBe("15:04:05");
  });

  it("accepts the ISO string shape the wire sends", () => {
    expect(formatClock("2026-12-06T05:04:03")).toBe("05:04:03");
    expect(formatClock("2026-12-06T05:04:03Z")).toBe("00:04:03");
  });

  it("renders a placeholder for invalid input", () => {
    expect(formatClock("not-a-date")).toBe("--:--:--");
    expect(formatClock(new Date("not-a-date"))).toBe("--:--:--");
  });
});

describe("formatUptime", () => {
  it("renders minutes and seconds under an hour", () => {
    expect(formatUptime(0)).toBe("00m 00s");
    expect(formatUptime(65)).toBe("01m 05s");
    expect(formatUptime(120)).toBe("02m 00s");
    expect(formatUptime(3599)).toBe("59m 59s");
    expect(formatUptime(3723)).toBe("1h 02m");
  });

  it("clamps negative and fractional seconds", () => {
    expect(formatUptime(-65)).toBe("00m 00s");
    expect(formatUptime(65.9)).toBe("01m 05s");
  });

  it("renders a placeholder for non-finite input", () => {
    expect(formatUptime(Number.NaN)).toBe("--:--");
    expect(formatUptime(Number.POSITIVE_INFINITY)).toBe("--:--");
    expect(formatUptime(Number.NEGATIVE_INFINITY)).toBe("--:--");
  });

  it("renders hours and minutes at or past an hour", () => {
    expect(formatUptime(3661)).toBe("1h 01m");
    expect(formatUptime(3600)).toBe("1h 00m");
    expect(formatUptime(3599.9)).toBe("59m 59s");
    expect(formatUptime(3600.9)).toBe("1h 00m");
  });
});

describe("formatElapsedMs", () => {
  it.each([
    [-5000, "0s"],
    [0, "0s"],
    [12000, "12s"],
    [59000, "59s"],
    [60000, "1m 0s"],
    [65000, "1m 5s"],
    [3599000, "59m 59s"],
    [3600000, "1h 0m 0s"],
    [3665000, "1h 1m 5s"],
    [12001, "12s"],
    [59999, "59s"],
    [Number.NaN, "0s"],
    [Number.POSITIVE_INFINITY, "0s"],
  ])("formats %sms as %s", (ms, want) => {
    expect(formatElapsedMs(ms)).toBe(want);
  });
});

describe("formatTime", () => {
  it("leaves out the seconds", () => {
    expect(formatTime("2026-12-06T05:04:03")).toBe("05:04");
    vi.stubEnv("TZ", "America/Sao_Paulo");
    expect(formatTime("2026-12-06T05:04:03Z")).toBe("02:04"); // in the time of the player
    vi.unstubAllEnvs();
    expect(formatTime("not-a-date")).toBe("--:--");
  });
});

describe("tierLabel", () => {
  it("tells the tier and the level that are known", () => {
    expect(tierLabel({ tier: 4, level: 2 })).toBe("T5.2");
    expect(tierLabel({ tier: 3, level: 0 })).toBe("T4.0");
    expect(tierLabel({ tier: 0, level: -1 })).toBe("T1");
    expect(tierLabel({ tier: -1, level: -1 })).toBe("");
  });
});
