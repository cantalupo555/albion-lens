import { Show } from "solid-js";
import { formatInt } from "../format";
import { snapshot } from "../store";
import GameIcon from "./GameIcon";
import PartyMenu from "./PartyMenu";

/** Who is playing and where, in sight on every page. */
export default function TopBar() {
  // Without a label in sight, so an unknown value has to say what it is.
  const item = (label: string, value: () => string, known: () => boolean, place: string) => (
    <div class={`min-w-0 ${place}`}>
      <dt class="sr-only">{label}</dt>
      <dd class={`truncate ${known() ? "" : "text-mist"}`} title={value()}>
        {value()}
      </dd>
    </div>
  );
  const amount = (label: string, icon: string, value: () => number) => (
    <div class="row-span-2 ml-7 flex items-center gap-2">
      <dt>
        <GameIcon
          name={icon}
          alt={label}
          class="size-8"
          fallback={<span class="text-xs text-mist">{label}</span>}
        />
      </dt>
      <dd class="text-lg font-semibold tabular-nums">{formatInt(value())}</dd>
    </div>
  );
  return (
    <header class="sticky top-0 z-10 flex h-18 items-center gap-6 bg-ink px-6">
      <dl class="grid min-w-0 flex-1 grid-flow-col grid-cols-[auto_minmax(0,1fr)] grid-rows-[auto_auto] items-center">
        {item(
          "Character",
          () => snapshot().player || "Character not detected yet",
          () => snapshot().player !== "",
          "col-span-2 col-start-1 row-start-1 text-xl leading-tight font-bold",
        )}
        {item(
          "Server",
          () => (snapshot().server.known ? snapshot().server.name : "Server unknown"),
          () => snapshot().server.known,
          "col-start-1 row-start-2 mr-3 text-xs",
        )}
        {item(
          "Zone",
          () =>
            snapshot().zone.display ||
            (snapshot().online ? "Change maps to see the map" : "Map not detected yet"),
          () => snapshot().zone.display !== "",
          "col-start-2 row-start-2 text-xs",
        )}
        <Show when={snapshot().party.length > 1}>
          <PartyMenu />
        </Show>
        <Show when={snapshot().balance}>
          {(balance) => (
            <>
              {amount("Silver", "icon_silver", () => balance().silver)}
              {amount("Gold", "icon_gold", () => balance().gold)}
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
