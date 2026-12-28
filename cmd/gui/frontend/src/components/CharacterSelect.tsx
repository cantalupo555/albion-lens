import { For, Show } from "solid-js";

interface Named {
  name: string;
  server: string;
}

/** Tells characters apart, also those with the same name on two servers. */
export const characterKey = (c: Named) => `${c.server}/${c.name}`;

/** Chooses one of the characters. With only one there is nothing to choose. */
export default function CharacterSelect(props: {
  characters: Named[];
  selected: Named | undefined;
  onPick: (key: string) => void;
}) {
  // By name, since a select shows the wrong option when the chosen one moves.
  const options = () =>
    props.characters
      .map((c) => ({ key: characterKey(c), label: `${c.name} (${c.server})` }))
      .sort((a, b) => a.label.localeCompare(b.label));
  return (
    <Show when={props.characters.length > 1}>
      <label class="flex shrink-0 items-center gap-2 text-xs text-mist">
        Character
        <select
          class="rounded-lg border border-white/15 bg-panel-2 px-2 py-1 text-sm text-fg focus-visible:outline-2 focus-visible:outline-gold-bright"
          onChange={(e) => props.onPick(e.currentTarget.value)}
        >
          <For each={options()} keyed={(o) => o.key}>
            {(o) => (
              <option
                value={o().key}
                selected={o().key === (props.selected && characterKey(props.selected))}
              >
                {o().label}
              </option>
            )}
          </For>
        </select>
      </label>
    </Show>
  );
}
