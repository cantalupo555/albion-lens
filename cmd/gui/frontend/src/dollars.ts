import { createSignal } from "solid-js";
import { type DollarsDTO, setDollars } from "./api";
import { loadDollarsPreference, saveDollarsPreference } from "./settingsStorage";
import { snapshot } from "./store";

const [shown, setShown] = createSignal(loadDollarsPreference());

/** Whether the user wants to see dollars. */
export const dollarsShown = shown;

/** Tells the backend, which forgets the choice between runs. */
export function startDollars(): void {
  void setDollars(loadDollarsPreference()).catch(() => {});
}

export function setDollarsShown(on: boolean): void {
  setShown(on);
  saveDollarsPreference(on);
  void setDollars(on).catch(() => {}); // it still hides or shows what is known
}

const USD = new Intl.NumberFormat("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 });

/** What an amount of silver would cost in the shop, by the price of Premium there. */
export function formatDollars(silver: number, prices: DollarsDTO): string {
  const dollars = (silver / prices.premium_silver) * prices.premium_usd;
  return dollars > 0 && dollars < 0.01 ? "< US$0.01" : `≈ US$${USD.format(dollars)}`;
}

/**
 * The same with the last prices, or nothing without silver or when they are hidden or
 * not known. They are of the server in use, so silver of another one has none.
 */
export function dollarsOn(server: string, silver: number): string | undefined {
  const { dollars, server: inUse } = snapshot();
  return silver > 0 && shown() && dollars && inUse.known && inUse.name === server
    ? formatDollars(silver, dollars)
    : undefined;
}

/** The same for what was gained on the server in use, such as the dungeon runs. */
export const dollarsHere = (silver: number) => dollarsOn(snapshot().server.name, silver);

/** Goes with the dollars of a page that has no room to explain them. */
export const DOLLARS_HINT = "Just for fun, by the price of 30 days of Premium in the shop";
