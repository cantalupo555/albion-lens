// @vitest-environment jsdom

import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { DamageDTO } from "./api";

const api = vi.hoisted(() => ({
  copyText: vi.fn(),
  getDamage: vi.fn(),
  resetDamage: vi.fn(),
  setDamageResetOnMap: vi.fn(),
}));
vi.mock("./api", () => api);

import { applySnapshot, emptySnapshot } from "./store";
import Damage, { summary } from "./views/Damage";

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

const ready = { mid_map: false, self: false, party: false, waiting: [] };

let dispose: (() => void) | undefined;

beforeEach(() => {
  vi.useFakeTimers();
  api.resetDamage.mockResolvedValue(undefined);
  api.copyText.mockResolvedValue(undefined);
  api.setDamageResetOnMap.mockResolvedValue(undefined);
  const saved = new Map<string, string>();
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => saved.get(key) ?? null,
    setItem: (key: string, value: string) => saved.set(key, value),
  });
});

afterEach(() => {
  press("Damage"); // the choice outlives the page
  dispose?.();
  dispose = undefined;
  document.body.replaceChildren();
  vi.useRealTimers();
  api.getDamage.mockReset();
  api.resetDamage.mockReset();
  api.copyText.mockReset();
  api.setDamageResetOnMap.mockReset();
  vi.unstubAllGlobals();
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
    [...tr.querySelectorAll("td")].map((td) => td.textContent?.replace("⚔️", "").trim()),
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
  await open({ fighters: [], setup: ready, error: "" });
  expect(text()).toContain("No fights yet.");
  api.getDamage.mockResolvedValue(read());
  await settle(1000); // more often than the histories
  expect(rows()).toHaveLength(4);
  expect(text()).not.toContain("No fights yet.");
});

it("lists the party before a fight", async () => {
  const none = { damage: 0, healing: 0, overhealing: 0, dps: 0, hps: 0, combat_ms: 0 };
  const data = read();
  data.fighters = data.fighters.slice(0, 2).map((f) => ({ ...f, ...none }));
  await open(data);
  expect(rows()).toEqual([
    ["Hero (you)", "00.0%", "–", "00.0%", "–", "0", "0s"],
    ["Ally", "00.0%", "–", "00.0%", "–", "0", "0s"],
  ]);
  expect(bars().map(([width]) => width)).toEqual(["0%", "0%"]);
  expect(text()).not.toContain("No fights yet.");
  const copy = [...document.querySelectorAll("button")].find(
    (b) => b.textContent === "Copy summary",
  );
  expect(copy?.disabled).toBe(true);
});

it("starts again from zero", async () => {
  await open(read());
  api.getDamage.mockResolvedValue({ fighters: [], setup: ready, error: "" });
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

it("shows the weapon of each player, and follows a change", async () => {
  const data = read();
  await open(data);
  const icons = () =>
    [...document.querySelectorAll("#damage-meter tbody tr")].map((tr) => [
      tr.querySelector("[title]")?.getAttribute("title"),
      tr.querySelector("img")?.getAttribute("src"),
    ]);
  expect(icons()).toEqual([
    ["Elder's Broadsword", "/icons/T8_MAIN_SWORD@1.png"],
    ["Weapon not known yet", undefined],
    ["Weapon not known yet", undefined],
    ["T4_NEW_WEAPON", "/icons/T4_NEW_WEAPON.png"], // has no name yet
  ]);
  document.querySelector("#damage-meter img")?.dispatchEvent(new Event("error"));
  flush();
  expect(icons()[0]?.[1]).toBeUndefined(); // no picture of it
  expect(document.querySelector("#damage-meter tbody td")?.textContent).toContain("⚔️");
  const next = read();
  next.fighters = next.fighters.map((f) => ({ ...f, weapon: "T4_2H_BOW", weapon_name: "Bow" }));
  api.getDamage.mockResolvedValue(next);
  await settle(1000);
  expect(icons()[0]).toEqual(["Bow", "/icons/T4_2H_BOW.png"]);
});

it("sums up the fight in one line", () => {
  const { fighters } = read();
  const [hero, ally] = fighters as [(typeof fighters)[0], (typeof fighters)[0]];
  expect(summary(fighters, "damage")).toBe(
    "Damage: 1. Hero 6,000 (60.0%, 150 DPS) | 2. Ally 3,000 (30.0%, 300 DPS) | 3. Unknown 1,000 (10.0%, 1,000 DPS)",
  );
  expect(summary([hero, ally], "dps")).toBe(
    "Damage: 1. Ally 3,000 (33.3%, 300 DPS) | 2. Hero 6,000 (66.7%, 150 DPS)",
  );
  expect(summary([hero, ally], "healing")).toBe(
    "Healing: 1. Ally 1,505 (93.8%, 151 HPS) | 2. Hero 100 (6.2%, 3 HPS)",
  );
  expect(summary([hero, ally], "hps")).toContain("Healing: 1. Ally");
  expect(summary([{ ...hero, combat_ms: 0 }], "damage")).toBe("Damage: 1. Hero 6,000 (100.0%)");
  // The shares are of everyone, not only of those in the line.
  expect(summary(Array(8).fill(hero), "damage")).toBe(
    `Damage: ${[1, 2, 3, 4, 5].map((n) => `${n}. Hero 6,000 (12.5%, 150 DPS)`).join(" | ")}`,
  );
  expect(summary([{ ...hero, healing: 0 }], "healing")).toBe("");
});

it("copies what the bars show", async () => {
  await open({ fighters: [], setup: ready, error: "" });
  const button = () =>
    [...document.querySelectorAll("button")].find((b) => b.textContent?.startsWith("Cop"));
  expect(button()?.disabled).toBe(true);
  await open(read());
  expect(button()?.disabled).toBe(false);
  press("Healing");
  press("Copy summary");
  await settle();
  expect(api.copyText.mock.calls).toEqual([[summary(read().fighters, "healing")]]);
  expect(button()?.textContent).toBe("Copied");
  await settle(2000);
  expect(button()?.textContent).toBe("Copy summary");
  api.copyText.mockRejectedValueOnce(new Error("no clipboard"));
  press("Copy summary");
  await settle();
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("no clipboard");
  expect(button()?.textContent).toBe("Copy summary");
  press("Copy summary");
  await settle();
  expect(document.querySelector('[role="alert"]')).toBeNull();
  await settle(1500);
  press("Copied"); // again, which starts the two seconds anew
  await settle(1500);
  expect(button()?.textContent).toBe("Copied");
  await settle(500);
  expect(button()?.textContent).toBe("Copy summary");
});

it("resets on each map only when it is chosen, and remembers it", async () => {
  const label = "Reset on map change";
  const on = () =>
    [...document.querySelectorAll('[role="switch"]')]
      .find((b) => b.textContent === label)
      ?.getAttribute("aria-checked");
  await open(read());
  expect(on()).toBe("false");
  api.setDamageResetOnMap.mockRejectedValueOnce(new Error("not started"));
  press(label);
  await settle();
  expect(on()).toBe("false");
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("not started");
  await open(read());
  expect(on()).toBe("false"); // what was refused is not remembered
  api.setDamageResetOnMap.mockRejectedValueOnce(new Error("not started"));
  press(label);
  await settle();
  press(label);
  press(label); // a double click is one choice
  await settle();
  expect(on()).toBe("true");
  expect(document.querySelector('[role="alert"]')).toBeNull();
  await open(read());
  expect(on()).toBe("true");
  press(label);
  await settle();
  expect(on()).toBe("false");
  expect(api.setDamageResetOnMap.mock.calls).toEqual([[true], [true], [true], [false]]);
});

it("hints at what is missing, by what is known so far", async () => {
  const box = () => document.querySelector("#damage-hints");
  const hint = () => document.querySelector("#damage-hints p")?.textContent;
  const says = (what: string) => `To count everyone's damage: ${what} Or change maps together.`;
  const game = (online: boolean) => {
    applySnapshot({ ...emptySnapshot(), online });
    flush();
  };
  const setup = async (more: Partial<DamageDTO["setup"]>) => {
    api.getDamage.mockResolvedValue({ ...read(), setup: { ...ready, mid_map: true, ...more } });
    await settle(1000);
  };
  const profile = "Open your profile in the game.";
  const party = "If you are in a party, open the game's party finder.";

  await open(read());
  await setup({});
  expect(box()).toBeNull(); // the game is closed
  game(true);
  expect(box()?.parentElement?.getAttribute("role")).toBe("status");
  expect(hint()).toBe(says(`${profile} ${party}`));
  await setup({ party: true, waiting: ["Ally"] });
  expect(hint()).toBe(says(profile)); // one thing at a time
  await setup({ self: true });
  expect(hint()).toBe(says(party));
  await setup({ self: true, party: true, waiting: ["Ally"] });
  expect(hint()).toBe(says("Get close to Ally."));
  await setup({ self: true, party: true, waiting: ["Ally", "Bob"] });
  expect(hint()).toBe(says("Get close to Ally, Bob."));
  await setup({ self: true, party: true });
  expect(box()).toBeNull(); // nothing is missing
  await setup({ mid_map: false });
  expect(box()).toBeNull(); // a map loaded
  await setup({});
  expect(hint()).toBe(says(`${profile} ${party}`));
  press("Hide");
  expect(box()).toBeNull();
  await open(read()); // after a look at another page
  await setup({});
  expect(box()).toBeNull();
  applySnapshot(emptySnapshot());
});
