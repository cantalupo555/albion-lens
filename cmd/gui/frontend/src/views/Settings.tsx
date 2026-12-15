import { createSignal, Show } from "solid-js";
import { setDebug } from "../api";
import { saveDebugPreference } from "../settingsStorage";
import { applyDebugToggle, createPendingToggle, snapshot, toggleRevertValue } from "../store";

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

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <section aria-labelledby="settings-debug-heading">
        <h2
          id="settings-debug-heading"
          class="text-sm font-semibold uppercase tracking-wider text-mist"
        >
          Debug
        </h2>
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
          Enables handler debug output on the live backend. The choice is remembered when storage is
          available and re-applied on the next launch.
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

      <section aria-labelledby="settings-discovery-heading" class="mt-6">
        <h2
          id="settings-discovery-heading"
          class="text-sm font-semibold uppercase tracking-wider text-mist"
        >
          Discovery
        </h2>
        <p class="mt-3 text-sm">
          {snapshot().discovery ? "Enabled" : "Disabled"}{" "}
          <span class="text-mist">(set at launch with -discover)</span>
        </p>
      </section>
    </div>
  );
}
