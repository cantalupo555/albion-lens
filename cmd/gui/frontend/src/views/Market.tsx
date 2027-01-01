import { createEffect, createMemo, createSignal, For, onCleanup, onSettled, Show } from "solid-js";
import {
  type CategoryDTO,
  type FoundItemDTO,
  type FoundItemsDTO,
  getMarketCategories,
  getMarketPrices,
  type MarketPriceDTO,
  type OfferDTO,
  searchItems,
} from "../api";
import EmptyState from "../components/EmptyState";
import ItemIcon from "../components/ItemIcon";
import PageHeader from "../components/PageHeader";
import Toggle from "../components/Toggle";
import { formatInt, QUALITIES } from "../format";
import { snapshot } from "../store";

const SERVERS = ["Americas", "Europe", "Asia"];
const TIERS = [1, 2, 3, 4, 5, 6, 7, 8];
const ENCHANTMENTS = [0, 1, 2, 3, 4];

/** An older price is shown, but never as the best one. */
export const RECENT_MS = 24 * 3_600_000;
export const TYPING_MS = 250;
export const RETRY_MS = 3000;

const BLACK_MARKET = "Black Market";
const SELECT =
  "rounded-lg border border-white/15 bg-panel-2 px-2 py-1 text-sm text-fg focus-visible:outline-2 focus-visible:outline-gold-bright";

const message = (err: unknown) => (err instanceof Error ? err.message : String(err));

const age = (offer: OfferDTO, now: number) => Math.max(0, now - Date.parse(offer.at));
/** A rough age, since a price is not exact either. */
export function ageText(ms: number): string {
  const minutes = Math.floor(ms / 60_000);
  if (minutes < 60) {
    return `${minutes} min ago`;
  }
  const hours = Math.floor(minutes / 60);
  return hours < 48 ? `${hours} h ago` : `${Math.floor(hours / 24)} days ago`;
}

const recent = (offer: OfferDTO | null, now: number): offer is OfferDTO =>
  offer !== null && age(offer, now) <= RECENT_MS;

/** The best recent price of each side, or undefined without one. */
export function bestPrices(prices: MarketPriceDTO[], now: number) {
  // Nobody can buy on the Black Market.
  const sell = prices
    .filter((p) => p.place !== BLACK_MARKET && recent(p.sell, now))
    .map((p) => p.sell?.silver ?? 0);
  const buy = prices.filter((p) => recent(p.buy, now)).map((p) => p.buy?.silver ?? 0);
  return {
    sell: sell.length > 0 ? Math.min(...sell) : undefined,
    buy: buy.length > 0 ? Math.max(...buy) : undefined,
  };
}

function Offer(props: { offer: OfferDTO | null; best: number | undefined; now: number }) {
  return (
    <td class="num">
      <Show when={props.offer} fallback="–">
        {(offer) => {
          const fresh = () => recent(offer(), props.now);
          return (
            <>
              <span
                class={
                  fresh()
                    ? offer().silver === props.best
                      ? "font-medium text-gold-bright"
                      : ""
                    : "text-mist"
                }
              >
                {formatInt(offer().silver)}
              </span>
              <span class="block text-xs text-mist">
                {`${ageText(age(offer(), props.now))}${fresh() ? "" : ", old"}`}
              </span>
            </>
          );
        }}
      </Show>
    </td>
  );
}

function PriceTable(props: { prices: MarketPriceDTO[]; now: number }) {
  const [picked, setPicked] = createSignal(0);
  const qualities = createMemo(() =>
    [...new Set(props.prices.map((p) => p.quality))].sort((a, b) => a - b),
  );
  // Each answer makes a new table, so the chosen one is always there.
  const quality = () => picked() || qualities()[0];
  const shown = () => props.prices.filter((p) => p.quality === quality());
  const best = () => bestPrices(shown(), props.now);
  return (
    <>
      <Show when={qualities().length > 1}>
        <fieldset class="mt-3 flex flex-wrap gap-2">
          <legend class="sr-only">Quality</legend>
          <For each={qualities()}>
            {(q) => (
              <Toggle
                on={quality() === q}
                label={QUALITIES[q - 1] ?? String(q)}
                onClick={() => setPicked(q)}
              />
            )}
          </For>
        </fieldset>
      </Show>
      <table class="data-table mt-3">
        <thead>
          <tr>
            <th scope="col">City</th>
            <th scope="col" class="num">
              Cheapest for sale
            </th>
            <th scope="col" class="num">
              Best buy order
            </th>
          </tr>
        </thead>
        <tbody>
          <For each={shown()} keyed={(p) => p.place}>
            {(p) => (
              <tr>
                <td>{p().place}</td>
                <Offer
                  offer={p().sell}
                  best={p().place === BLACK_MARKET ? undefined : best().sell}
                  now={props.now}
                />
                <Offer offer={p().buy} best={best().buy} now={props.now} />
              </tr>
            )}
          </For>
        </tbody>
      </table>
      <p class="mt-3 text-xs text-mist">
        In silver, before taxes. Gold marks the best price of the last 24 hours. Sell at once to the
        best buy order, or offer yours near the cheapest one for sale.
      </p>
    </>
  );
}

/** The prices of one item. They are asked again when the item or the server changes. */
function ItemPrices(props: { item: FoundItemDTO; server: string }) {
  const [answer, setAnswer] = createSignal<{ prices: MarketPriceDTO[]; now: number }>();
  const [error, setError] = createSignal("");
  const [attempt, setAttempt] = createSignal(0);
  createEffect(
    () => ({ item: props.item.item, server: props.server, attempt: attempt() }),
    ({ item, server }) => {
      let current = true;
      setAnswer(undefined);
      setError("");
      getMarketPrices(server, item).then(
        (prices) => current && setAnswer({ prices, now: Date.now() }),
        (err: unknown) => current && setError(message(err)),
      );
      return () => {
        current = false;
      };
    },
  );
  return (
    <section aria-labelledby="market-item" class="rounded-xl border border-white/10 bg-panel p-4">
      <h3 id="market-item" class="flex items-center gap-2 text-lg font-semibold">
        <ItemIcon name={props.item.item} />
        {props.item.name}
      </h3>
      <Show when={error()}>
        <div role="alert" class="mt-3 text-sm text-red-200">
          <p>{error()}</p>
          <button
            type="button"
            onClick={() => setAttempt((n) => n + 1)}
            class="mt-2 rounded-full border border-gold px-3 py-1 text-xs text-gold-bright focus-visible:outline-2 focus-visible:outline-gold-bright"
          >
            Try again
          </button>
        </div>
      </Show>
      <Show when={!error() && !answer()}>
        <p role="status" class="mt-3 text-sm text-mist">
          Looking for prices…
        </p>
      </Show>
      <Show when={answer()}>
        {(a) => (
          <Show
            when={a().prices.length > 0}
            fallback={
              <EmptyState
                title="No known price."
                hint="No player shared one on this server, or the item cannot be sold."
              />
            }
          >
            <PriceTable prices={a().prices} now={a().now} />
          </Show>
        )}
      </Show>
    </section>
  );
}

/** The menu of the market. The chosen category shows the ones below it. */
function Categories(props: {
  categories: CategoryDTO[];
  chosen: string;
  onPick: (id: string) => void;
  level?: number;
}) {
  const open = (id: string) => props.chosen === id || props.chosen.startsWith(`${id}/`);
  return (
    <ul class={props.level ? "ml-3 border-l border-white/10 pl-1" : ""}>
      <For each={props.categories} keyed={(c) => c.id}>
        {(c) => (
          <li>
            <button
              type="button"
              aria-current={props.chosen === c().id ? "true" : undefined}
              aria-expanded={c().subs.length > 0 ? (open(c().id) ? "true" : "false") : undefined}
              onClick={() =>
                // The chosen one closes, which goes back to the one above it.
                props.onPick(
                  props.chosen === c().id ? c().id.split("/").slice(0, -1).join("/") : c().id,
                )
              }
              class={`flex w-full items-center gap-2 rounded-lg px-2 py-1 text-left text-sm focus-visible:outline-2 focus-visible:outline-gold-bright ${
                props.chosen === c().id
                  ? "bg-panel-2 font-medium text-gold-bright"
                  : open(c().id)
                    ? "text-fg"
                    : "text-mist hover:bg-panel-2/60 hover:text-fg"
              }`}
            >
              <span class="flex-1">{c().name}</span>
              <Show when={c().subs.length > 0}>
                <span aria-hidden="true">{open(c().id) ? "▾" : "▸"}</span>
              </Show>
            </button>
            <Show when={c().subs.length > 0 && open(c().id)}>
              <Categories
                categories={c().subs}
                chosen={props.chosen}
                onPick={props.onPick}
                level={(props.level ?? 0) + 1}
              />
            </Show>
          </li>
        )}
      </For>
    </ul>
  );
}

export default function Market() {
  const [text, setText] = createSignal("");
  const [categories, setCategories] = createSignal<CategoryDTO[]>([]);
  const [category, setCategory] = createSignal("");
  const [tier, setTier] = createSignal(0);
  const [enchantment, setEnchantment] = createSignal(-1);
  const [picked, setPicked] = createSignal("");
  const [found, setFound] = createSignal<FoundItemsDTO>();
  const [error, setError] = createSignal("");
  const [item, setItem] = createSignal<FoundItemDTO>();
  const server = () =>
    picked() || (snapshot().server.known ? snapshot().server.name : "") || SERVERS[0];

  let timer: ReturnType<typeof setTimeout> | undefined;
  let last = 0;
  const search = (wait = TYPING_MS) => {
    clearTimeout(timer);
    setError("");
    const mine = ++last;
    timer = setTimeout(async () => {
      if (!text().trim() && !category()) {
        setFound(undefined);
        return;
      }
      try {
        const answer = await searchItems(text(), category(), tier(), enchantment());
        if (mine === last) {
          setFound(answer);
        }
      } catch (err: unknown) {
        if (mine === last) {
          setFound(undefined);
          setError(message(err));
        }
      }
    }, wait);
  };
  const pickCategory = (id: string) => {
    setCategory(id);
    setText("");
    search(0);
  };
  // The game may still be read when the page opens.
  onSettled(() => {
    let closed = false;
    let retry: ReturnType<typeof setTimeout>;
    const load = async () => {
      const menu = await getMarketCategories().catch(() => []);
      if (closed) {
        return;
      }
      if (menu.length > 0) {
        setCategories(menu);
      } else {
        retry = setTimeout(load, RETRY_MS);
      }
    };
    void load();
    return () => {
      closed = true;
      clearTimeout(retry);
    };
  });
  onCleanup(() => {
    clearTimeout(timer);
    last++;
  });

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <PageHeader
        title="Market prices"
        description="What an item costs in each city and on the Black Market. The prices come from the Albion Online Data Project, where players share what they see, so each one tells how old it is. Only the name of the item is sent."
      >
        <label class="flex shrink-0 items-center gap-2 text-xs text-mist">
          Server
          <select class={SELECT} onChange={(e) => setPicked(e.currentTarget.value)}>
            <For each={SERVERS}>
              {(s) => (
                <option value={s} selected={s === server()}>
                  {s}
                </option>
              )}
            </For>
          </select>
        </label>
      </PageHeader>
      <div class="flex flex-wrap items-center gap-3 text-xs text-mist">
        <input
          type="search"
          aria-label="Search an item"
          placeholder="Name of the item"
          value={text()}
          class={`w-72 ${SELECT}`}
          onInput={(e) => {
            setText(e.currentTarget.value);
            setCategory(""); // a name is looked for in the whole market
            search();
          }}
        />
        <label class="flex items-center gap-2">
          Tier
          <select
            class={SELECT}
            onChange={(e) => {
              setTier(Number(e.currentTarget.value));
              search();
            }}
          >
            <option value="0">All</option>
            <For each={TIERS}>{(t) => <option value={String(t)}>T{t}</option>}</For>
          </select>
        </label>
        <label class="flex items-center gap-2">
          Enchantment
          <select
            class={SELECT}
            onChange={(e) => {
              setEnchantment(Number(e.currentTarget.value));
              search();
            }}
          >
            <option value="-1">All</option>
            <For each={ENCHANTMENTS}>{(n) => <option value={String(n)}>.{n}</option>}</For>
          </select>
        </label>
      </div>
      <Show when={error()}>
        <p role="alert" class="mt-4 text-sm text-red-200">
          {error()}
        </p>
      </Show>
      <div class="mt-4 grid items-start gap-4 lg:grid-cols-[13rem_17rem_1fr]">
        <nav
          aria-label="Market categories"
          class="max-h-[65vh] overflow-y-auto rounded-xl border border-white/10 bg-panel p-2"
        >
          <Show
            when={categories().length > 0}
            fallback={
              <p class="p-2 text-xs text-mist">
                The menu comes from the installed game. If it does not show up, choose the folder of
                the game in Settings.
              </p>
            }
          >
            <Categories categories={categories()} chosen={category()} onPick={pickCategory} />
          </Show>
        </nav>
        <Show when={found()}>
          {(f) => (
            <div>
              <ul class="max-h-[65vh] overflow-y-auto rounded-xl border border-white/10 bg-panel p-2">
                <For
                  each={f().items}
                  keyed={(i) => i.item}
                  fallback={<li class="p-2 text-sm text-mist">Nothing found</li>}
                >
                  {(i) => (
                    <li>
                      <button
                        type="button"
                        aria-pressed={item()?.item === i().item ? "true" : "false"}
                        onClick={() => setItem(i())}
                        class={`flex w-full items-center gap-2 rounded-lg px-2 py-1 text-left text-sm focus-visible:outline-2 focus-visible:outline-gold-bright ${
                          item()?.item === i().item
                            ? "bg-panel-2 text-gold-bright"
                            : "hover:bg-panel-2/60"
                        }`}
                      >
                        <ItemIcon name={i().item} />
                        {i().name}
                      </button>
                    </li>
                  )}
                </For>
              </ul>
              <Show when={f().more}>
                <p class="mt-2 text-xs text-mist">
                  Only the first {formatInt(f().items.length)}. Choose a smaller category or a tier,
                  or write more of the name.
                </p>
              </Show>
            </div>
          )}
        </Show>
        <Show when={!found() && !item() && !error()}>
          <div class="lg:col-span-2">
            <EmptyState
              title="Choose a category, or search an item by its name."
              hint="Such as “bag” or “T4.1 bag”."
            />
          </div>
        </Show>
        <Show when={item()} keyed>
          {(i) => <ItemPrices item={i} server={server()} />}
        </Show>
      </div>
    </div>
  );
}
