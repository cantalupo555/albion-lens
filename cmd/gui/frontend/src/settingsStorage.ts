// Persisted frontend preferences (localStorage-backed, guarded).
// The debug preference is re-applied on launch through the existing
// setDebug binding; storage failures degrade to in-memory (session-only)
// and never throw into callers.

const KEY = "albion-lens.settings.v1";

let memoryFallback: string | null = null;
let storageBroken = false;

function readRaw(): string | null {
  if (storageBroken) {
    return memoryFallback;
  }
  try {
    return globalThis.localStorage?.getItem(KEY) ?? memoryFallback;
  } catch {
    return memoryFallback;
  }
}

function writeRaw(value: string): void {
  memoryFallback = value;
  try {
    globalThis.localStorage?.setItem(KEY, value);
    storageBroken = false;
  } catch {
    // Keep the in-memory copy; persistence is best-effort. Reads prefer
    // memory while storage is broken so a stale stored value cannot
    // shadow the latest save.
    storageBroken = true;
  }
}

export function loadDebugPreference(): boolean | undefined {
  const raw = readRaw();
  if (raw === "true") {
    return true;
  }
  if (raw === "false") {
    return false;
  }
  return undefined;
}

export function saveDebugPreference(enabled: boolean): void {
  writeRaw(enabled ? "true" : "false");
}

const SIDEBAR_KEY = "albion-lens.sidebar.v1";

export function loadSidebarCollapsed(): boolean {
  try {
    return globalThis.localStorage?.getItem(SIDEBAR_KEY) === "collapsed";
  } catch {
    return false;
  }
}

export function saveSidebarCollapsed(collapsed: boolean): void {
  try {
    globalThis.localStorage?.setItem(SIDEBAR_KEY, collapsed ? "collapsed" : "expanded");
  } catch {
    // The sidebar still changes, only for this run.
  }
}

const PROGRESS_KEY = "albion-lens.progress.v1";

// Set only while storage fails, so an older stored choice cannot replace it.
let unsavedProgress: string | undefined;

/** What was saved, unchecked: the page keeps only what it knows. */
export function loadProgressChoice(): unknown {
  try {
    return JSON.parse(unsavedProgress ?? globalThis.localStorage.getItem(PROGRESS_KEY) ?? "null");
  } catch {
    return null;
  }
}

export function saveProgressChoice(choice: unknown): void {
  const value = JSON.stringify(choice);
  try {
    globalThis.localStorage.setItem(PROGRESS_KEY, value);
    unsavedProgress = undefined;
  } catch {
    unsavedProgress = value; // for this run only
  }
}

const UPDATES_KEY = "albion-lens.updates.v1";

/** Looking for new versions is on until the user turns it off. */
export function loadUpdatesPreference(): boolean {
  try {
    return globalThis.localStorage.getItem(UPDATES_KEY) !== "off";
  } catch {
    return true;
  }
}

export function saveUpdatesPreference(enabled: boolean): void {
  try {
    globalThis.localStorage.setItem(UPDATES_KEY, enabled ? "on" : "off");
  } catch {
    // The choice still counts, only for this run.
  }
}

const DOLLARS_KEY = "albion-lens.dollars.v1";

/** Silver is also shown in dollars until the user turns it off. */
export function loadDollarsPreference(): boolean {
  try {
    return globalThis.localStorage.getItem(DOLLARS_KEY) !== "off";
  } catch {
    return true;
  }
}

export function saveDollarsPreference(on: boolean): void {
  try {
    globalThis.localStorage.setItem(DOLLARS_KEY, on ? "on" : "off");
  } catch {
    // The choice still counts, only for this run.
  }
}

const DAMAGE_RESET_KEY = "albion-lens.damage-reset.v1";

// Set only while storage fails, so an older stored choice cannot replace it.
let unsavedDamageReset: string | undefined;

/** The damage meter goes on over the maps until the user wants each one apart. */
export function loadDamageResetPreference(): boolean {
  try {
    return (unsavedDamageReset ?? globalThis.localStorage.getItem(DAMAGE_RESET_KEY)) === "on";
  } catch {
    return false;
  }
}

export function saveDamageResetPreference(on: boolean): void {
  const value = on ? "on" : "off";
  try {
    globalThis.localStorage.setItem(DAMAGE_RESET_KEY, value);
    unsavedDamageReset = undefined;
  } catch {
    unsavedDamageReset = value; // for this run only
  }
}

const ITEM_POWER_KEY = "albion-lens.item-power.v1";

/** The item power that the user wants in the party, 0 for no limit. */
export interface ItemPowerLimits {
  min: number;
  max: number;
}

// Set only while storage fails, so an older stored choice cannot replace it.
let unsavedItemPower: string | undefined;

export function loadItemPowerLimits(): ItemPowerLimits {
  const valid = (n: unknown) => (typeof n === "number" && Number.isInteger(n) && n > 0 ? n : 0);
  try {
    const saved = JSON.parse(
      unsavedItemPower ?? globalThis.localStorage.getItem(ITEM_POWER_KEY) ?? "null",
    );
    return { min: valid(saved?.min), max: valid(saved?.max) };
  } catch {
    return { min: 0, max: 0 };
  }
}

export function saveItemPowerLimits(limits: ItemPowerLimits): void {
  const value = JSON.stringify(limits);
  try {
    globalThis.localStorage.setItem(ITEM_POWER_KEY, value);
    unsavedItemPower = undefined;
  } catch {
    unsavedItemPower = value; // for this run only
  }
}

// Has a choice only while storage fails, so an older stored one cannot replace it.
const unsavedChoices = new Map<string, string>();

const choiceKey = (name: string) => `albion-lens.${name}.v1`;

/** The last of the options that was chosen, or the fallback without a known one. */
export function loadChoice<T extends string>(
  name: string,
  options: readonly { id: T }[],
  fallback: T,
): T {
  let saved: string | null | undefined = unsavedChoices.get(name);
  try {
    saved ??= globalThis.localStorage.getItem(choiceKey(name));
  } catch {
    // What was chosen in this run still counts, and without it the fallback.
  }
  return options.find((o) => o.id === saved)?.id ?? fallback;
}

export function saveChoice(name: string, id: string): void {
  try {
    globalThis.localStorage.setItem(choiceKey(name), id);
    unsavedChoices.delete(name);
  } catch {
    unsavedChoices.set(name, id); // for this run only
  }
}
