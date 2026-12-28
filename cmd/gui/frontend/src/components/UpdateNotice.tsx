import { createSignal, Show } from "solid-js";
import { openUpdatePage, type UpdateDTO } from "../api";
import { hideUpdate, newVersion } from "../updates";

const FOCUS = "focus-visible:outline-2 focus-visible:outline-gold-bright";

export default function UpdateNotice() {
  // The outer element is always there, so that screen readers read what appears in it.
  return (
    <div role="status">
      <Show when={newVersion()}>{(update) => <Notice update={update()} />}</Show>
    </div>
  );
}

// A new one each time it is shown, so an old error does not come back with it.
function Notice(props: { update: UpdateDTO }) {
  const [failed, setFailed] = createSignal(false);

  let opening = false;

  const open = async () => {
    if (opening) {
      return; // a double click would open two pages
    }
    opening = true;
    setFailed(false);
    try {
      await openUpdatePage();
    } catch {
      setFailed(true);
    } finally {
      opening = false;
    }
  };

  return (
    <div class="mx-6 mt-4 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-xl border border-gold/50 bg-panel-2 px-4 py-3 text-sm">
      <p class="min-w-0 flex-1">
        <span class="font-medium text-gold-bright">
          Version {props.update.version} is available.
        </span>{" "}
        <span class="text-mist">You have {props.update.current}.</span>
        <Show when={failed()}>
          <span class="mt-1 block text-red-200">
            The browser could not be opened. The page is
            github.com/cantalupo555/albion-lens/releases/latest
          </span>
        </Show>
      </p>
      <button
        type="button"
        onClick={open}
        class={`rounded-full border border-gold px-3 py-1 text-xs text-gold-bright ${FOCUS}`}
      >
        See what's new
      </button>
      <button
        type="button"
        onClick={hideUpdate}
        class={`rounded-lg px-2 py-1 text-xs text-mist hover:text-fg ${FOCUS}`}
      >
        Later
      </button>
    </div>
  );
}
