// @vitest-environment jsdom

import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { DamageDTO } from "./api";

const api = vi.hoisted(() => ({ getDamage: vi.fn(), resetDamage: vi.fn() }));
vi.mock("./api", () => api);

import Damage from "./views/Damage";

// Written by the backend's test, so that both sides agree on the format.
const read = (): DamageDTO =>
  JSON.parse(
    readFileSync(
      fileURLToPath(
        new URL("../../../../internal/gui/testdata/damage.json", `file://${__filename}`),
      ),
      "utf8",
    ),
  );

let dispose: (() => void) | undefined;

beforeEach(() => {
  vi.useFakeTimers();
  api.resetDamage.mockResolvedValue(undefined);
});

afterEach(() => {
  press("Damage"); // the choice outlives the page
  dispose?.();
  dispose = undefined;
  document.body.replaceChildren();
  vi.useRealTimers();
  api.getDamage.mockReset();
  api.resetDamage.mockReset();
});

async function settle(ms = 0) {
  await vi.advanceTimersByTimeAsync(ms);
  flush();
}

async function open(data: DamageDTO) {
  dispose?.();
  document.body.replaceChildren();
  api.getDamage.mockResolvedValue(data);
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(() => <Damage />, root);
  flush();
  await settle();
}

const text = () => document.body.textContent ?? "";
const press = (label: string) => {
  [...document.querySelectorAll("button")].find((b) => b.textContent === label)?.click();
  flush();
};
const rows = () =>
  [...document.querySelectorAll("#damage-meter tbody tr")].map((tr) =>
    [...tr.querySelectorAll("td")].map((td) => td.textContent?.trim()),
  );
const bars = () =>
  [...document.querySelectorAll<HTMLElement>("#damage-meter [style]")].map((bar) => [
    bar.style.width,
    bar.className.includes("bg-kill") ? "damage" : "healing",
  ]);

it("shows what each player did", async () => {
  await open(read());
  expect(rows()).toEqual([
    ["Hero (you)", "6,00060.0%", "150", "1006.2%", "3", "0", "40s"],
    ["Ally", "3,00030.0%", "300", "1,50593.8%", "151", "495", "10s"],
    ["Unknown", "1,00010.0%", "1,000", "00.0%", "0", "0", "0s"],
    ["Poison", "00.0%", "–", "00.0%", "–", "0", "0s"],
  ]);
});

it("orders the players and draws the bars by what is chosen", async () => {
  await open(read());
  const names = () => rows().map(([name]) => name);
  expect(names()).toEqual(["Hero (you)", "Ally", "Unknown", "Poison"]);
  expect(bars()).toEqual([
    ["100%", "damage"],
    ["50%", "damage"],
    ["16.6667%", "damage"],
    ["0%", "damage"],
  ]);
  press("DPS");
  expect(names()).toEqual(["Unknown", "Ally", "Hero (you)", "Poison"]);
  expect(bars()[1]).toEqual(["30%", "damage"]);
  press("Healing");
  expect(names()).toEqual(["Ally", "Hero (you)", "Unknown", "Poison"]);
  expect(bars()[0]).toEqual(["100%", "healing"]);
  press("HPS");
  expect(names()).toEqual(["Ally", "Hero (you)", "Unknown", "Poison"]);
  expect(bars().map(([, kind]) => kind)).toEqual(["healing", "healing", "healing", "healing"]);
  expect(Number.parseFloat(bars()[1]?.[0] ?? "")).toBeCloseTo((100 * 3) / 151, 2);
  await open(read()); // after a look at another page
  expect(names()[0]).toBe("Ally");
  expect(document.querySelector('[aria-pressed="true"]')?.textContent).toBe("HPS");
});

it("draws no bars when nobody healed", async () => {
  const data = read();
  data.fighters = data.fighters.map((f) => ({ ...f, healing: 0 }));
  await open(data);
  press("Healing");
  expect(bars().map(([width]) => width)).toEqual(["0%", "0%", "0%", "0%"]);
  expect(text()).not.toContain("NaN");
});

it("follows the fight", async () => {
  await open({ fighters: [], error: "" });
  expect(text()).toContain("No fights yet.");
  api.getDamage.mockResolvedValue(read());
  await settle(1000); // more often than the histories
  expect(rows()).toHaveLength(4);
  expect(text()).not.toContain("No fights yet.");
});

it("starts again from zero", async () => {
  await open(read());
  api.getDamage.mockResolvedValue({ fighters: [], error: "" });
  press("Reset");
  expect(api.resetDamage).toHaveBeenCalledTimes(1);
  await settle(1000);
  expect(text()).toContain("No fights yet.");
  api.resetDamage.mockRejectedValueOnce(new Error("not started"));
  press("Reset");
  await settle();
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("not started");
  press("Reset");
  await settle();
  expect(document.querySelector('[role="alert"]')).toBeNull();
});

it("tells when the meter could not be read", async () => {
  api.getDamage.mockRejectedValueOnce(new Error("not started"));
  api.getDamage.mockResolvedValue(read());
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(() => <Damage />, root);
  flush();
  expect(text()).not.toContain("No fights yet."); // nothing was read so far
  await settle();
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("not started");
  expect(text()).not.toContain("No fights yet.");
  await settle(1000);
  expect(document.querySelector('[role="alert"]')).toBeNull();
  expect(rows()).toHaveLength(4);
});
