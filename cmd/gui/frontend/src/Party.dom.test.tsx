// @vitest-environment jsdom

import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { PartyDTO } from "./api";
import { formatClock } from "./format";

const api = vi.hoisted(() => ({ getParty: vi.fn() }));
vi.mock("./api", () => api);

import Party, { averagePower, PICTURE_RETRY_MS, powerWarning, tierOf } from "./views/Party";

// Written by the backend's test, so that both sides agree on the format.
const read = (): PartyDTO =>
  JSON.parse(
    readFileSync(
      fileURLToPath(
        new URL("../../../../internal/gui/testdata/party.json", `file://${__filename}`),
      ),
      "utf8",
    ),
  );

let dispose: (() => void) | undefined;

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  dispose?.();
  dispose = undefined;
  document.body.replaceChildren();
  vi.useRealTimers();
  api.getParty.mockReset();
  localStorage.clear();
});

async function settle(ms = 0) {
  await vi.advanceTimersByTimeAsync(ms);
  flush();
}

async function open(data: PartyDTO) {
  api.getParty.mockResolvedValue(data);
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(() => <Party />, root);
  flush();
  await settle();
}

const text = () => document.body.textContent ?? "";
const rows = () =>
  [...document.querySelectorAll("#party-gear tbody tr")].map((tr) =>
    [...tr.children].map((cell) => cell.textContent?.replace("🎒", "").trim()),
  );
const titles = (row: number) =>
  [
    ...(document.querySelectorAll("#party-gear tbody tr")[row]?.querySelectorAll("[title]") ?? []),
  ].map((el) => el.getAttribute("title"));
const icons = (row: number) =>
  [...(document.querySelectorAll("#party-gear tbody tr")[row]?.querySelectorAll("img") ?? [])].map(
    (img) => img.getAttribute("src"),
  );

it("shows what each member wears, each item under its slot", async () => {
  await open(read());
  expect(
    [...document.querySelectorAll("#party-gear thead th")].map((th) => th.textContent),
  ).toEqual([
    "Player",
    "Item power",
    "Main hand",
    "Off hand",
    "Head",
    "Chest",
    "Shoes",
    "Cape",
    "Bag",
    "Mount",
    "Potion",
    "Food",
  ]);
  expect(rows()[0]).toEqual([
    "Hero (you)",
    "–",
    "Elder's Broadsword 8.1",
    "T4_OFF_SHIELD 4.0",
    "T4_HEAD_CLOTH_SET1 4.0",
    "T4_ARMOR_CLOTH_SET1 4.0",
    "T4_SHOES_CLOTH_SET1 4.0",
    "T4_CAPE 4.0",
    "T4_BAG 4.0",
    "T3_MOUNT_HORSE 3.0",
    "T4_POTION_HEAL 4.0",
    "T7_MEAL_OMELETTE@3 7.3",
  ]);
  expect(rows()[1]).toEqual([
    "Ann",
    `1,248at ${formatClock("2026-12-31T20:24:00Z")}`,
    "Master's Bow 6.2Multishot PASSIVE_BOW",
    "–",
    "Unknown item",
    "–",
    "–",
    "–",
    "–",
    "UNIQUE_MOUNT",
    "–",
    "–",
  ]);
  expect(titles(1)).toEqual([
    "Master's Bow",
    "Multishot",
    "PASSIVE_BOW",
    "Unknown item",
    "UNIQUE_MOUNT",
  ]);
  expect(icons(1)).toEqual([
    "/icons/T6_2H_BOW@2.png",
    "/spell-icons/MULTISHOT.png",
    "/spell-icons/PASSIVE_BOW.png",
    "/icons/UNIQUE_MOUNT.png",
  ]);
  expect(rows()[2]).toEqual([
    "Name not known yet",
    "–",
    "Shows when they come into your sight. To see it now, open it in the game's party finder.",
  ]);
});

it("follows the spells, and shows a sign for one without a picture", async () => {
  await open(read());
  const next = read();
  next.members[1].gear[0].spells = [
    { spell: "MULTISHOT", name: "Multishot" },
    { spell: "SPEEDSHOT", name: "Speed Shot" },
  ];
  api.getParty.mockResolvedValue(next);
  await settle(1000);
  expect(titles(1).slice(0, 4)).toEqual([
    "Master's Bow",
    "Multishot",
    "Speed Shot",
    "Unknown item",
  ]);
  const picture = document.querySelector('img[src="/spell-icons/SPEEDSHOT.png"]');
  picture?.dispatchEvent(new Event("error"));
  flush();
  expect(icons(1)).toEqual([
    "/icons/T6_2H_BOW@2.png",
    "/spell-icons/MULTISHOT.png",
    "/icons/UNIQUE_MOUNT.png",
  ]);
  expect(rows()[1][2]).toContain("✦Speed Shot");
  expect(titles(1)[2]).toBe("Speed Shot");
  const sign = [...document.querySelectorAll("#party-gear span")].find(
    (el) => el.textContent === "✦",
  );
  expect(sign?.getAttribute("aria-hidden")).toBe("true");

  // Being offline for a moment does not hide a picture for good.
  await settle(PICTURE_RETRY_MS - 1000);
  expect(icons(1)).not.toContain("/spell-icons/SPEEDSHOT.png");
  await settle(1000);
  expect(icons(1)).toContain("/spell-icons/SPEEDSHOT.png");

  // Another spell in the same place has its own picture.
  document
    .querySelector('img[src="/spell-icons/SPEEDSHOT.png"]')
    ?.dispatchEvent(new Event("error"));
  flush();
  const last = read();
  last.members[1].gear[0].spells = [
    { spell: "MULTISHOT", name: "Multishot" },
    { spell: "FROSTSHOT", name: "Frost Shot" },
  ];
  api.getParty.mockResolvedValue(last);
  await settle(1000);
  expect(icons(1)).toContain("/spell-icons/FROSTSHOT.png");
  expect(rows()[1][2]).not.toContain("✦");
});

it("waits as long as the backend for a picture, and stops when the page closes", async () => {
  expect(PICTURE_RETRY_MS).toBe(60_000);
  await open(read());
  document
    .querySelector('img[src="/spell-icons/MULTISHOT.png"]')
    ?.dispatchEvent(new Event("error"));
  flush();
  dispose?.();
  dispose = undefined;
  expect(vi.getTimerCount()).toBe(0);
});

it("fills the row of a member whose equipment is not known", async () => {
  await open(read());
  const message = document.querySelector<HTMLTableCellElement>("#party-gear td[colspan]");
  const columns = document.querySelectorAll("#party-gear thead th").length;
  expect(message?.colSpan).toBe(columns - 2);
});

it("follows what changes", async () => {
  const data = read();
  await open(data);
  const next = read();
  next.members = [
    { ...next.members[0], gear: [] },
    {
      ...next.members[1],
      gear: next.members[1].gear.map((g, i) =>
        i === 0 ? { item: "T4_2H_AXE", name: "Axe", spells: [] } : g,
      ),
    },
  ];
  api.getParty.mockResolvedValue(next);
  await settle(1000);
  expect(rows()[0]).toEqual([
    "Hero (you)",
    "–",
    "Choose another spell in your equipment, or change maps.",
  ]);
  expect(rows()[1][2]).toBe("Axe 4.0");
  expect(icons(1)[0]).toBe("/icons/T4_2H_AXE.png");
  expect(rows()).toHaveLength(2);
});

it("tells when there is no party and when it could not be read", async () => {
  await open({ members: [], unknown: false, error: "" });
  expect(text()).toContain("No party yet.");
  expect(text()).toContain("Create or join a party with Albion Lens open.");
  expect(document.querySelector("#party-gear")).toBeNull();
  api.getParty.mockRejectedValue(new Error("not started"));
  await settle(1000);
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("not started");
});

it("does not tell that there is no party before it is read", async () => {
  api.getParty.mockRejectedValueOnce(new Error("not started"));
  api.getParty.mockResolvedValue({ members: [], unknown: false, error: "" });
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(() => <Party />, root);
  flush();
  expect(text()).not.toContain("No party yet.");
  await settle();
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("not started");
  expect(text()).not.toContain("No party yet.");
  await settle(1000);
  expect(text()).toContain("No party yet.");
});

it("writes the tier as players do", () => {
  expect(["T8_MAIN_SWORD@1", "T4_BAG", "UNIQUE_MOUNT", "#77", ""].map(tierOf)).toEqual([
    "8.1",
    "4.0",
    "",
    "",
    "",
  ]);
});

it("tells a party with unknown members from no party", async () => {
  await open({ members: [], unknown: false, error: "" });
  expect(text()).toContain("No party yet.");
  api.getParty.mockResolvedValue({ members: [], unknown: true, error: "" });
  await settle(1000);
  expect(text()).not.toContain("No party yet.");
  expect(text()).toContain("You are in a party.");
  expect(text()).toContain("Open the game's party finder once");
});

it("compares the item power with the limits, and remembers them", async () => {
  const data = read();
  data.members[0].item_power = 1500;
  await open(data);
  const average = () => document.querySelector("#party-power")?.textContent;
  expect(average()).toBe("Average item power: 1,374 2 of 3 members");
  const limit = (id: string, value: string) => {
    const input = document.querySelector<HTMLInputElement>(id);
    if (input) {
      input.value = value;
      input.dispatchEvent(new Event("input", { bubbles: true }));
    }
    flush();
  };
  const warnings = () => rows().map((row) => /⚠ [^\d]*(?=at)/.exec(row[1] ?? "")?.[0] ?? "");
  expect(warnings()).toEqual(["", "", ""]);
  limit("#party-min", "1300");
  expect(warnings()).toEqual(["", "⚠ Below the minimum", ""]);
  limit("#party-max", "1400");
  expect(warnings()).toEqual(["⚠ Above the maximum", "⚠ Below the minimum", ""]);
  expect(document.querySelector('[role="alert"]')).toBeNull();
  limit("#party-max", "1200");
  expect(document.querySelector('[role="alert"]')?.textContent).toContain(
    "The minimum is above the maximum.",
  );

  dispose?.();
  document.body.replaceChildren();
  await open(data);
  expect(document.querySelector<HTMLInputElement>("#party-min")?.value).toBe("1300");
  limit("#party-max", "");
  expect(warnings()).toEqual(["", "⚠ Below the minimum", ""]);
  expect(document.querySelector('[role="alert"]')).toBeNull();
  limit("#party-min", "");
  limit("#party-max", "1499.5"); // the game shows no fractions
  expect(warnings()).toEqual(["⚠ Above the maximum", "", ""]);
  limit("#party-max", "-5");
  limit("#party-min", "9007199254740992"); // the first one that is not exact
  expect(warnings()).toEqual(["", "", ""]);

  api.getParty.mockResolvedValue({
    ...data,
    members: data.members.map((m) => ({ ...m, item_power: 0 })),
  });
  await settle(1000);
  expect(average()).toBe("Average item power: –");
});

it("knows what is inside the limits", () => {
  const limits = { min: 1200, max: 1400 };
  expect([0, 1199, 1200, 1400, 1401].map((power) => powerWarning(power, limits))).toEqual([
    "",
    "Below the minimum",
    "",
    "",
    "Above the maximum",
  ]);
  const [member] = read().members;
  expect(averagePower([])).toBe(0);
  expect(averagePower([1000, 0, 1501].map((item_power) => ({ ...member, item_power })))).toBe(1250);
});
