/** An option that stays on or off, unlike a button, which does something once. */
export default function Switch(props: {
  on: boolean;
  label: string;
  title?: string;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={props.on ? "true" : "false"}
      title={props.title}
      onClick={() => props.onClick()}
      class="flex shrink-0 items-center gap-2 rounded-full px-1 py-1 text-xs text-fg focus-visible:outline-2 focus-visible:outline-gold-bright"
    >
      <span
        aria-hidden="true"
        class={`flex h-5 w-9 items-center rounded-full border px-0.5 transition-colors ${
          props.on ? "justify-end border-gold bg-gold" : "justify-start border-mist bg-panel-2"
        }`}
      >
        <span class={`size-3.5 rounded-full ${props.on ? "bg-ink" : "bg-mist"}`} />
      </span>
      {props.label}
    </button>
  );
}
