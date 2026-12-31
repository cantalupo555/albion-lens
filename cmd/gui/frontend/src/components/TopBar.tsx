import { Show } from "solid-js";
import { formatInt } from "../format";
import { snapshot } from "../store";
import PartyMenu from "./PartyMenu";

/** Who is playing and where, in sight on every page. */
export default function TopBar() {
  const item = (label: string, value: () => string, known: () => boolean) => (
    <div class="min-w-0">
      <dt class="text-xs text-mist">{label}</dt>
      <dd class={`truncate text-sm ${known() ? "" : "text-mist"}`} title={value()}>
        {value()}
      </dd>
    </div>
  );
  return (
    <header class="sticky top-0 z-10 flex h-15 items-center gap-6 border-b border-white/10 bg-ink px-6">
      <dl class="flex min-w-0 flex-1 gap-8">
        {item(
          "Character",
          () => snapshot().player || "Not detected yet",
          () => snapshot().player !== "",
        )}
        {item(
          "Server",
          () => (snapshot().server.known ? snapshot().server.name : "Unknown"),
          () => snapshot().server.known,
        )}
        {item(
          "Zone",
          () =>
            snapshot().zone.display ||
            (snapshot().online ? "Change maps to see it" : "Not detected yet"),
          () => snapshot().zone.display !== "",
        )}
        <Show when={snapshot().party.length > 1}>
          <PartyMenu />
        </Show>
        <Show when={snapshot().balance}>
          {(balance) => (
            <>
              {item(
                "Silver",
                () => formatInt(balance().silver),
                () => true,
              )}
              {item(
                "Gold",
                () => formatInt(balance().gold),
                () => true,
              )}
            </>
          )}
        </Show>
      </dl>
      <Show when={snapshot().version}>
        <span
          title="Version of Albion Lens"
          class="-mr-3 shrink-0 rounded-full border border-gold px-3 py-1 text-xs font-medium text-gold-bright"
        >
          {snapshot().version === "dev" ? "Dev build" : `v${snapshot().version}`}
        </span>
      </Show>
      <span
        role="status"
        class="flex shrink-0 items-center gap-2 rounded-full border border-white/10 bg-panel px-3 py-1 text-xs"
      >
        <span class={`h-2 w-2 rounded-full ${snapshot().online ? "bg-emerald-400" : "bg-mist"}`} />
        {snapshot().online ? "Online" : "Offline"}
      </span>
    </header>
  );
}
