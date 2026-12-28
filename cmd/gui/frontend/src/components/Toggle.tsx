/** One choice of a group, which stays pressed while it is on. */
export default function Toggle(props: { on: boolean; label: string; onClick: () => void }) {
  return (
    <button
      type="button"
      aria-pressed={props.on ? "true" : "false"}
      onClick={() => props.onClick()}
      class={`rounded-full border px-3 py-1 text-xs focus-visible:outline-2 focus-visible:outline-gold-bright ${
        props.on
          ? "border-gold bg-gold/15 font-medium text-gold-bright"
          : "border-white/15 text-mist hover:text-fg"
      }`}
    >
      {props.label}
    </button>
  );
}
