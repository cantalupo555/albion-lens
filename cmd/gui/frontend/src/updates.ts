import { createSignal } from "solid-js";
import { checkUpdate, type UpdateDTO } from "./api";
import { loadUpdatesPreference, saveUpdatesPreference } from "./settingsStorage";

const [enabled, setEnabled] = createSignal(loadUpdatesPreference());
const [found, setFound] = createSignal<UpdateDTO | null>(null);

// Read right after a change, when the signal may still have the old value.
let wanted = loadUpdatesPreference();

export const updatesEnabled = enabled;

/** The release to tell about, null when there is none or it was hidden. */
export const newVersion = found;

/** Looks once. It says nothing when it fails, as without internet. */
export async function lookForUpdate(): Promise<void> {
  if (!wanted) {
    return;
  }
  try {
    const update = await checkUpdate();
    if (wanted) {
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
  setEnabled(on);
  saveUpdatesPreference(on);
  if (on) {
    void lookForUpdate();
  } else {
    hideUpdate();
  }
}
