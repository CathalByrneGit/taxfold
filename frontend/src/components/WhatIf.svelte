<script lang="ts">
  import { Button, Notice, SettingsSection, Table, TableHeaderCell, TextInput, Typeahead } from "@kenn-io/kit-ui";
  import { money, post, qty, type PlanHolding, type WhatIfResult } from "../lib/api";

  // pick changes when a holding is clicked on the Plan; n makes a repeat click count.
  let { holdings, pick = null }: { holdings: PlanHolding[]; pick?: { asset: string; n: number } | null } = $props();
  let form = $state({ asset: "", qty: "", price: "", date: "" });
  let res = $state<WhatIfResult | null>(null);
  let error = $state("");
  let busy = $state(false);
  const asset = $derived(form.asset.trim());

  const holding = $derived(holdings.find((h) => h.asset === asset));
  const known = $derived(holding?.price);
  const options = $derived(holdings.map((h) => ({ name: h.asset, label: h.name ?? h.asset, meta: `${h.name ? h.asset + " · " : ""}${qty(h.qty)} held` })));

  function choose(a: string) {
    form.asset = a;
    form.qty = "";
    form.price = holdings.find((h) => h.asset === a)?.price ?? "";
    res = null;
    error = "";
  }
  // Quantities are integers scaled by 1e8.
  function units(scaled: number): string {
    const s = String(Math.floor(scaled)).padStart(9, "0");
    return `${s.slice(0, -8)}.${s.slice(-8)}`.replace(/\.?0+$/, "");
  }
  function sell(scaled: number) {
    form.qty = units(scaled);
    if (form.price) void work();
  }

  let box = $state<HTMLElement>();
  let seen = 0;
  $effect(() => {
    if (!pick || pick.n === seen) return;
    seen = pick.n;
    choose(pick.asset);
    box?.scrollIntoView({ block: "center", behavior: "smooth" });
  });

  async function work() {
    busy = true;
    error = "";
    res = null;
    try {
      res = await post<WhatIfResult>("/api/whatif", { ...form, asset });
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<div bind:this={box}>
<SettingsSection title="What if I sell" description="Try a sale before you make it. taxfold works it out exactly as the report would, and stores nothing.">
  <div class="grid">
    <div class="field">Holding (share, coin or fund)
      <Typeahead {options} value={form.asset} fallbackLabel="Choose a holding" placeholder="Type a name or ticker" allowCustom highlightFirstOption onselect={choose} />
    </div>
    <label>Units (empty: all of it)<TextInput bind:value={form.qty} placeholder="10" /></label>
    <label>Price per unit in euro, after fees<TextInput bind:value={form.price} placeholder="125.50" /></label>
    <label>Date (empty: today)<TextInput bind:value={form.date} placeholder="2026-12-20" /></label>
  </div>
  {#if holding}
    <div class="quick">
      <span class="muted small">Sell:</span>
      {#each [25, 50, 75] as pct (pct)}
        <Button size="sm" label={`${pct}%`} onclick={() => sell((holding.qty * pct) / 100)} />
      {/each}
      <Button size="sm" label={`All (${qty(holding.qty)})`} onclick={() => sell(holding.qty)} />
      {#if holding.tax_free_qty}
        <Button size="sm" tone="success" label={`Most I can sell tax-free (${qty(holding.tax_free_qty)})`} onclick={() => sell(holding.tax_free_qty!)} />
      {/if}
    </div>
  {/if}
  {#if known && form.price !== known}
    <Button label={`Use €${known} (current price, before any fees)`} onclick={() => (form.price = known)} />
  {/if}
  <Button tone="info" surface="solid" label={busy ? "Working it out…" : "Work out the tax"} disabled={busy || !asset || !form.price} onclick={work} />

  {#if error}
    <Notice tone="error" variant="inline" message={error} />
  {:else if res}
    <div class="result">
      <p>
        Selling <strong>{qty(res.qty)} {res.asset}</strong> on {res.date} for {money(res.proceeds)}: a
        {res.gain.Minor < 0 ? "loss" : "gain"} of <strong>{money(res.gain)}</strong> on a cost of {money(res.cost)}.
      </p>
      <Notice
        tone={res.extra.Minor > 0 ? "warning" : "success"}
        variant="inline"
        title={res.extra.Minor > 0 ? `${money(res.extra)} more ${res.regime === "exit_tax" ? "exit tax" : "CGT"}${res.due ? `, due ${res.due}` : ""}` : "No extra tax"}
        message={`${res.year} ${res.regime === "exit_tax" ? "exit tax on fund sales" : "CGT"}: ${money(res.tax_before)} now, ${money(res.tax_after)} with this sale.`}
      />
      <Table ariaLabel="Purchases the sale is matched with" unsorted>
        {#snippet header()}
          <TableHeaderCell label="Bought" />
          <TableHeaderCell label="Units used" numeric />
          <TableHeaderCell label="Their cost" numeric />
        {/snippet}
        {#each res.lots as l (l.trade_id)}
          <tr>
            <td class="nowrap">{l.date}</td>
            <td class="num">{qty(l.qty)}</td>
            <td class="num">{money(l.cost)}</td>
          </tr>
        {/each}
      </Table>
      <ul>
        {#if res.tax_free_qty !== undefined}<li>At this price, selling up to {qty(res.tax_free_qty)} {res.asset} on {res.date} adds no CGT.</li>{/if}
        {#each res.notes as n (n)}<li>{n}</li>{/each}
      </ul>
    </div>
  {/if}
</SettingsSection>
</div>

<style>
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
    gap: var(--space-4) var(--space-6);
    margin-bottom: var(--space-5);
  }
  .quick {
    display: flex;
    gap: var(--space-3);
    align-items: center;
    flex-wrap: wrap;
    margin-bottom: var(--space-4);
  }
  label,
  .field {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    font-size: var(--font-size-sm);
  }
  .result {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    margin-top: var(--space-5);
  }
  ul {
    margin: 0;
    padding-left: var(--space-6);
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
  .nowrap {
    white-space: nowrap;
  }
</style>
