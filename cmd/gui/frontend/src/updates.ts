import { createSignal } from "solid-js";
import { checkUpdate, type UpdateDTO } from "./api";
import { loadUpdatesPreference, saveUpdatesPreference } from "./settingsStorage";

const [enabled, setEnabled] = createSignal(loadUpdatesPreference());
const [found, setFound] = createSignal<UpdateDTO | null>(null);

// The same as enabled, to be read right after a change: Solid 2 gives the old
// value of a signal until the next flush.
let wanted = loadUpdatesPreference();

// Counts the changes, so that an answer to an older question is dropped.
let asked = 0;

export const updatesEnabled = enabled;

/** The release to tell about, null when there is none or it was hidden. */
export const newVersion = found;

/** Looks once. It says nothing when it fails, as without internet. */
export async function lookForUpdate(): Promise<void> {
  if (!wanted) {
    return;
  }
  const question = ++asked;
  try {
    const update = await checkUpdate();
    if (question === asked) {
      setFound(update);
    }
  } catch {
    // The next start looks again.
  }
}

/** Hides the notice until the app opens again. */
export function hideUpdate(): void {
  setFound(null);
}

export function setUpdatesEnabled(on: boolean): void {
  wanted = on;
  asked++;
  setEnabled(on);
  saveUpdatesPreference(on);
  if (on) {
    void lookForUpdate();
  } else {
    hideUpdate();
  }
}
