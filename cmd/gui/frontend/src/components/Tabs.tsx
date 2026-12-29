import { For } from "solid-js";

/** Shows one of several panels. The one with the id `${id}-panel` belongs to them. */
export default function Tabs<T extends string>(props: {
  id: string;
  label: string;
  tabs: { id: T; label: string }[];
  selected: T;
  onPick: (id: T) => void;
}) {
  const onKeyDown = (e: KeyboardEvent & { currentTarget: HTMLElement }) => {
    const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
    if (!step || e.altKey || e.ctrlKey || e.metaKey) {
      return;
    }
    e.preventDefault();
    const count = props.tabs.length;
    const next = (props.tabs.findIndex((t) => t.id === props.selected) + step + count) % count;
    const tab = props.tabs[next];
    if (tab) {
      props.onPick(tab.id);
      (e.currentTarget.children[next] as HTMLElement).focus();
    }
  };
  return (
    <div
      role="tablist"
      aria-label={props.label}
      class="mb-4 flex gap-2 border-b border-white/10"
      onKeyDown={onKeyDown}
    >
      <For each={props.tabs}>
        {(t) => (
          <button
            type="button"
            role="tab"
            id={`${props.id}-${t.id}`}
            aria-controls={`${props.id}-panel`}
            aria-selected={props.selected === t.id ? "true" : "false"}
            tabindex={props.selected === t.id ? 0 : -1}
            onClick={() => props.onPick(t.id)}
            class={`-mb-px border-b-2 px-3 py-2 text-sm focus-visible:outline-2 focus-visible:outline-gold-bright ${
              props.selected === t.id
                ? "border-gold font-medium text-gold-bright"
                : "border-transparent text-mist hover:text-fg"
            }`}
          >
            {t.label}
          </button>
        )}
      </For>
    </div>
  );
}
