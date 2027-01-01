import { createSignal, Show } from "solid-js";
import { chooseGameFolder, setDebug } from "../api";
import PageHeader from "../components/PageHeader";
import { dollarsShown, setDollarsShown } from "../dollars";
import { saveDebugPreference } from "../settingsStorage";
import {
  applyDebugToggle,
  createPendingToggle,
  setActiveView,
  snapshot,
  toggleRevertValue,
} from "../store";
import { setUpdatesEnabled, updatesEnabled } from "../updates";

// The folder dialog stays open while the user looks at other views, so its state
// and error outlive this one. It has its own, to not block the other controls meanwhile.
let choosing = false;
const [choosingShown, setChoosingShown] = createSignal(false);
const [folderError, setFolderError] = createSignal("");

export default function Settings() {
  const [error, setError] = createSignal("");
  const toggle = createPendingToggle();

  const onToggle = async (event: Event) => {
    const target = event.currentTarget as HTMLInputElement;
    if (!toggle.begin()) {
      target.checked = snapshot().debug;
      return;
    }
    setError("");
    const enabled = target.checked;
    await applyDebugToggle(enabled, {
      setDebug,
      saveDebugPreference,
      onError: setError,
    });
    toggle.finish();
    const revert = toggleRevertValue(error(), snapshot().debug);
    if (revert !== undefined) {
      target.checked = revert;
    }
  };

  const onChooseFolder = async () => {
    if (choosing) {
      return;
    }
    choosing = true;
    setChoosingShown(true);
    setFolderError("");
    try {
      await chooseGameFolder();
    } catch (err: unknown) {
      setFolderError(err instanceof Error ? err.message : String(err));
    } finally {
      choosing = false;
      setChoosingShown(false);
    }
  };

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <PageHeader title="Settings" />
      <section aria-labelledby="settings-game-heading" class="mb-6">
        <h3 id="settings-game-heading" class="section-title">
          Game data
        </h3>
        <Show
          when={snapshot().game_data.folder}
          fallback={
            <p class="mt-3 text-sm">
              Albion Online was not found, so loot and maps show numbers. Choose the folder where
              the game is installed.
            </p>
          }
        >
          <p class="mt-3 text-sm">
            {snapshot().game_data.items.toLocaleString("en-US")} items read from
          </p>
          <p class="mt-1 break-all font-mono text-xs text-mist">{snapshot().game_data.folder}</p>
        </Show>
        <button
          type="button"
          onClick={onChooseFolder}
          aria-disabled={choosingShown() ? "true" : undefined}
          aria-busy={choosingShown() ? "true" : undefined}
          class="mt-3 rounded-full border border-gold px-3 py-1 text-xs text-gold-bright focus-visible:outline-2 focus-visible:outline-gold-bright"
        >
          Choose folder…
        </button>
        <Show when={folderError()}>
          <p
            role="alert"
            class="mt-3 rounded-xl border border-red-400/40 bg-panel-2 p-4 text-sm text-red-200"
          >
            {folderError()}
          </p>
        </Show>
      </section>

      <section aria-labelledby="settings-updates-heading" class="mb-6">
        <h3 id="settings-updates-heading" class="section-title">
          Version
        </h3>
        <Show when={snapshot().version}>
          <p class="mt-3 text-sm">
            <Show
              when={snapshot().version !== "dev"}
              fallback="This is a development build, without a version number."
            >
              You are using Albion Lens{" "}
              <span class="font-medium text-gold-bright">{snapshot().version}</span>
            </Show>
          </p>
        </Show>
        <label class="mt-3 flex min-h-6 items-center gap-2 text-sm">
          <input
            id="settings-updates-toggle"
            type="checkbox"
            checked={updatesEnabled()}
            aria-describedby="settings-updates-help"
            onChange={(event) => setUpdatesEnabled(event.currentTarget.checked)}
            class="focus-visible:outline-2 focus-visible:outline-gold-bright"
          />
          <span>Tell me about new versions</span>
        </label>
        <p id="settings-updates-help" class="mt-1 text-xs text-mist">
          Asks GitHub when the app opens. Nothing about you or your character is sent, and nothing
          is installed.
        </p>
      </section>

      <section aria-labelledby="settings-dollars-heading" class="mb-6">
        <h3 id="settings-dollars-heading" class="section-title">
          Silver in dollars
        </h3>
        <label class="mt-3 flex min-h-6 items-center gap-2 text-sm">
          <input
            id="settings-dollars-toggle"
            type="checkbox"
            checked={dollarsShown()}
            aria-describedby="settings-dollars-help"
            onChange={(event) => setDollarsShown(event.currentTarget.checked)}
            class="focus-visible:outline-2 focus-visible:outline-gold-bright"
          />
          <span>Show silver in dollars</span>
        </label>
        <p id="settings-dollars-help" class="mt-1 text-xs text-mist">
          Based on the price of 30 days of Premium. Asks the Albion Online Data Project, made by
          players, for the gold price of your server, up to once an hour. Nothing about you or your
          character is sent.
        </p>
      </section>

      <section aria-labelledby="settings-debug-heading">
        <h3 id="settings-debug-heading" class="section-title">
          Debug
        </h3>
        <label class="mt-3 flex min-h-6 items-center gap-2 text-sm">
          <input
            id="settings-debug-toggle"
            type="checkbox"
            checked={snapshot().debug}
            aria-describedby={
              error() ? "settings-debug-help settings-debug-error" : "settings-debug-help"
            }
            aria-invalid={error() ? "true" : undefined}
            aria-disabled={toggle.pending() ? "true" : undefined}
            aria-busy={toggle.pending() ? "true" : undefined}
            onChange={onToggle}
            class="focus-visible:outline-2 focus-visible:outline-gold-bright"
          />
          <span>Debug events</span>
        </label>
        <p id="settings-debug-help" class="mt-1 text-xs text-mist">
          Shows the names of the game events that Albion Lens uses, in Diagnostics. Never what they
          carry, nor the ones that tell what is around you.
        </p>
        <Show when={error()}>
          <p
            id="settings-debug-error"
            role="alert"
            class="mt-3 rounded-xl border border-red-400/40 bg-panel-2 p-4 text-sm text-red-200"
          >
            {error()}
          </p>
        </Show>
      </section>

      <section aria-labelledby="settings-diagnostics-heading" class="mt-6">
        <h3 id="settings-diagnostics-heading" class="section-title">
          Diagnostics
        </h3>
        <p class="mt-3 text-sm">
          Event log, debug filter and packet counters, to find out why something is not working.
        </p>
        <button
          type="button"
          onClick={() => setActiveView("eventlog")}
          class="mt-3 rounded-full border border-gold px-3 py-1 text-xs text-gold-bright focus-visible:outline-2 focus-visible:outline-gold-bright"
        >
          Open diagnostics
        </button>
      </section>
    </div>
  );
}
