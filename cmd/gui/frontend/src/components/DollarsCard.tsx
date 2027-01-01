import type { DollarsDTO } from "../api";
import { formatDollars } from "../dollars";
import { formatDateTime, formatInt } from "../format";

/** The silver of the character in dollars, and how much of a Premium it pays. */
export default function DollarsCard(props: { silver: number; prices: DollarsDTO }) {
  const missing = () => props.prices.premium_silver - props.silver;
  const percent = () => Math.floor((props.silver / props.prices.premium_silver) * 100);
  return (
    <section
      aria-labelledby="dollars-heading"
      class="mt-6 rounded-xl border border-white/10 bg-panel p-4"
    >
      <h3 id="dollars-heading" class="text-xs uppercase tracking-wider text-mist">
        Your silver in dollars
      </h3>
      <div class="mt-1 flex flex-wrap items-baseline gap-x-3">
        <span class="text-3xl font-semibold">{formatDollars(props.silver, props.prices)}</span>
        <span class="text-sm text-gold-bright">
          {missing() > 0
            ? `${percent()}% of 30 days of Premium · ${formatInt(missing())} silver missing`
            : "Enough for 30 days of Premium"}
        </span>
      </div>
      <p class="mt-2 text-xs text-mist">
        {`Just for fun: what this silver would cost in the shop, where 30 days of Premium are US$${props.prices.premium_usd} (${formatInt(props.prices.premium_silver)} silver in the game). 1 gold was ${formatInt(props.prices.gold_price)} silver on ${formatDateTime(props.prices.seen_at)}.`}
      </p>
    </section>
  );
}
