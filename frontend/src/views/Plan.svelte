<script lang="ts">
  import Glossed from "../components/Glossed.svelte";
  import { Button, Chip, MetricCard, Notice, Spinner, Table, TableHeaderCell, TableSort, TextInput } from "@kenn-io/kit-ui";
  import { get, money, post, qty, type LivePrices, type Plan, type PlanHolding, type SharePrices } from "../lib/api";
  import WhatIf from "../components/WhatIfMany.svelte";

  let { year }: { year: number } = $props();
  let plan = $state<Plan | null>(null);
  let error = $state("");

  const sorter = new TableSort<PlanHolding>({
    asset: (h) => h.asset,
    qty: (h) => h.qty,
    cost: (h) => h.cost.Minor,
    breakEven: (h) => Number(h.break_even ?? 0),
    taxFree: (h) => Number(h.tax_free_up_to ?? 0),
    since: (h) => h.lots[0]?.date ?? "",
    price: (h) => Number(h.price ?? -1),
    value: (h) => h.value?.Minor ?? -1,
    gain: (h) => h.unrealised?.Minor ?? Number.NEGATIVE_INFINITY,
    taxFreeQty: (h) => h.tax_free_qty ?? -1,
  });
  const holdings = $derived(plan ? sorter.sort(plan.holdings) : []);

  let pick = $state<{ asset: string; n: number } | null>(null);
  let live = $state<LivePrices | null>(null);
  let refreshing = $state(false);
  let priceError = $state("");
  get<LivePrices>("/api/prices")
    .then((p) => (live = p))
    .catch(() => {});
  let shares = $state<SharePrices | null>(null);
  get<SharePrices>("/api/prices/shares")
    .then((p) => (shares = p))
    .catch(() => {});
  // Each source is tried on its own, so one being down does not stop the other.
  async function refreshPrices() {
    refreshing = true;
    priceError = "";
    const failed: string[] = [];
    if (live?.enabled) {
      try {
        live = await post<LivePrices>("/api/prices/update", {});
      } catch (e) {
        failed.push((e as Error).message);
      }
    }
    if (shares?.enabled) {
      try {
        shares = await post<SharePrices>("/api/prices/shares/update", {});
      } catch (e) {
        failed.push((e as Error).message);
      }
    }
    priceError = failed.join(" ");
    try {
      plan = await get<Plan>(`/api/plan?year=${year}`);
    } catch (e) {
      error = (e as Error).message;
    }
    refreshing = false;
  }

  let editing = $state<string | null>(null);
  let draft = $state("");
  async function savePrice(asset: string, eur: string) {
    priceError = "";
    try {
      await post("/api/prices/manual", { asset, eur });
      editing = null;
      plan = await get<Plan>(`/api/plan?year=${year}`);
    } catch (e) {
      priceError = (e as Error).message;
    }
  }

  $effect(() => {
    if (!year) return;
    plan = null;
    error = "";
    get<Plan>(`/api/plan?year=${year}`)
      .then((p) => (plan = p))
      .catch((e: Error) => (error = e.message));
  });
</script>

{#if error}
  <Notice tone="error" title="The plan could not be worked out" message={error} />
{:else if !plan}
  <Spinner />
{:else}
  <section>
    <div class="metrics">
      <MetricCard label="Tax-free room" value={money(plan.tax_free)} tone={plan.tax_free.Minor > 0 ? "success" : "neutral"} />
      <MetricCard label="Gains this year" value={money(plan.gains)} />
      <MetricCard label="Losses this year" value={money(plan.losses)} />
      <MetricCard label="Losses carried in" value={money(plan.losses_carried)} />
      <MetricCard label="Net" value={money(plan.net)} meta={`Exemption ${money(plan.exemption)}`} />
    </div>
    <Notice tone={plan.tax_free.Minor > 0 ? "success" : "info"} variant="inline" title={`As of ${plan.as_of}`} message={plan.tax_free_note} />
  </section>

  <section>
    <h2>When tax on a sale is due</h2>
    <Table unsorted ariaLabel="CGT payment dates">
      {#snippet header()}
        <TableHeaderCell label="Sold" />
        <TableHeaderCell label="CGT due" />
        <TableHeaderCell label="" />
      {/snippet}
      {#each plan.payments as p (p.window)}
        <tr class:muted={p.past}>
          <td>{p.window}</td>
          <td class="nowrap">{p.due}</td>
          <td>{#if p.past}<Chip size="sm" tone="muted">Closed</Chip>{/if}</td>
        </tr>
      {/each}
    </Table>
  </section>

  {#if plan.warnings.length}
    <section>
      <h2>The 4-week rule</h2>
      {#each plan.warnings as w (w)}
        <Notice tone="warning" variant="inline" message={w} />
      {/each}
    </section>
  {/if}

  <section>
    <h2>What you hold <span class="muted small">as of {plan.holdings_as_of}</span></h2>
    {#if plan.open && live && shares}
      <div class="prices">
        {#if live.enabled || shares.enabled}
          <Button tone="info" surface="solid" busy={refreshing} label="Refresh prices" onclick={refreshPrices} />
        {/if}
        <span class="muted small">
          {#if live.enabled}Crypto: {live.fetched ? `Kraken, ${new Date(live.fetched).toLocaleString("en-IE")}` : "not fetched yet"}.{:else}Crypto prices are off.{/if}
          {#if shares.enabled}Shares and metals: {shares.fetched ? `Yahoo Finance, ${new Date(shares.fetched).toLocaleString("en-IE")}` : "not fetched yet"}.{:else}Share and metal prices are off.{/if}
          {#if !live.enabled || !shares.enabled}<a href="/settings">Turn on in Settings</a>, or type a price in yourself below.{:else}You can type a price in yourself below.{/if}
          Prices change no tax figures.
        </span>
      </div>
      {#if shares.enabled && shares.missed.length}
        <Notice tone="info" variant="inline" message={`No price found for ${shares.missed.join(", ")}. You can type one in.`} />
      {/if}
    {/if}
    {#if priceError}
      <Notice tone="warning" variant="inline" title="That did not work. Any prices you already had are still here." message={priceError} />
    {/if}
    {#if plan.holdings.length}
      <Table ariaLabel="Holdings" stickyHeader>
        {#snippet header()}
          <TableHeaderCell label="Asset" sort={sorter} column="asset" />
          <TableHeaderCell label="Quantity" numeric sort={sorter} column="qty" />
          <TableHeaderCell label="Cost" numeric sort={sorter} column="cost" />
          <TableHeaderCell label="Break-even price" numeric sort={sorter} column="breakEven" />
          <TableHeaderCell label="Tax-free up to" numeric sort={sorter} column="taxFree" />
          <TableHeaderCell label="Held since" sort={sorter} column="since" />
          {#if plan?.open}<TableHeaderCell label="Price now" numeric sort={sorter} column="price" />{/if}
          <TableHeaderCell label="Value" numeric sort={sorter} column="value" />
          <TableHeaderCell label="Gain if sold" numeric sort={sorter} column="gain" />
          <TableHeaderCell label="Tax-free to sell now" numeric sort={sorter} column="taxFreeQty" />
        {/snippet}
        {#each holdings as h (h.asset)}
          <tr class:clickable={plan.open} title={plan.open ? "Try selling this" : undefined} onclick={() => plan?.open && (pick = { asset: h.asset, n: (pick?.n ?? 0) + 1 })}>
            <td>
              {h.name ?? h.asset}
              {#if h.name}<div class="muted small">{h.asset}</div>{/if}
              {#if h.class === "crypto"}<Chip size="sm" tone="muted">crypto</Chip>{/if}
              {#if h.class === "commodity"}<Chip size="sm" tone="muted">metal</Chip>{/if}
              {#if h.recent.length}<Chip size="sm" tone="warning">bought in last 4 weeks</Chip>{/if}
            </td>
            <td class="num">{qty(h.qty)}</td>
            <td class="num">{money(h.cost)}</td>
            <td class="num">{h.break_even ? `€${h.break_even}` : ""}</td>
            <td class="num">{h.tax_free_up_to ? `€${h.tax_free_up_to}` : ""}</td>
            <td class="nowrap">{h.lots[0]?.date ?? ""}</td>
            {#if plan.open}
              <td class="num price" onclick={(e) => e.stopPropagation()}>
                {#if editing === h.asset}
                  <form onsubmit={(e) => { e.preventDefault(); savePrice(h.asset, draft); }}>
                    <TextInput bind:value={draft} placeholder="€ each" ariaLabel={`Price of ${h.name ?? h.asset}`} autofocus />
                    <Button size="sm" tone="info" surface="solid" label="Save" type="submit" />
                    <Button size="sm" label="Cancel" onclick={() => (editing = null)} />
                  </form>
                {:else}
                  <button type="button" class="linkish" onclick={() => { editing = h.asset; draft = h.price ?? ""; }}>{h.price ? `€${h.price}` : "Add price"}</button>
                  {#if h.price_id}<div class="muted small">{h.price_id}{#if h.price_id === "yours"} · <button type="button" class="linkish" onclick={() => savePrice(h.asset, "")}>clear</button>{/if}</div>{/if}
                {/if}
              </td>
            {/if}
            <td class="num">{h.value ? money(h.value) : ""}</td>
            <td class="num">{h.unrealised ? money(h.unrealised) : ""}</td>
            <td class="num">{#if h.tax_free_qty !== undefined}{qty(h.tax_free_qty)} <span class="muted small">(gain {money(h.tax_free_gain)})</span>{/if}</td>
          </tr>
        {/each}
      </Table>
      <p class="muted small">
        {#if plan.open}Click a holding to try selling it.{/if} Prices are per unit, in euro, for selling the whole holding. Above the break-even price a sale is a gain; up to the tax-free price,
        selling everything stays within your tax-free room.
      </p>
    {:else}
      <p class="muted">No shares or crypto held, from the files imported.</p>
    {/if}
  </section>

  <WhatIf holdings={plan.holdings} {pick} />

  {#if plan.open && plan.exemption_notes.length}
    <section>
      <h2>Before selling to use the exemption</h2>
      {#each plan.exemption_notes as n (n.text)}
        <Notice tone="info" variant="inline">
          <div><Glossed text={n.text} /></div>
          <a href={n.source} target="_blank" rel="noreferrer">Source</a>
        </Notice>
      {/each}
    </section>
  {/if}
{/if}

<style>
  section {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }
  h2 {
    font-size: var(--font-size-md);
    display: flex;
    align-items: baseline;
    gap: var(--space-4);
  }
  .metrics {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
    gap: var(--space-4);
  }
  .prices {
    display: flex;
    align-items: center;
    gap: var(--space-4);
    flex-wrap: wrap;
  }
  .clickable {
    cursor: pointer;
  }
  .price {
    cursor: auto;
  }
  .price form {
    display: flex;
    gap: var(--space-2);
    align-items: center;
    justify-content: end;
    min-width: 260px;
  }
  .linkish {
    background: none;
    border: 0;
    padding: 0;
    font: inherit;
    color: inherit;
    text-decoration: underline;
    cursor: pointer;
  }
  .nowrap {
    white-space: nowrap;
  }
</style>
