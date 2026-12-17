<script lang="ts">
  import { Button, Checkbox, Notice, SegmentedControl, SettingsSection, Table, TableHeaderCell, TextInput, Typeahead } from "@kenn-io/kit-ui";
  import { money, post, qty, type PlanHolding, type WhatIfManyResult } from "../lib/api";

  // pick changes when a holding is clicked on the Plan; n makes a repeat click count.
  let { holdings, pick = null }: { holdings: PlanHolding[]; pick?: { asset: string; n: number } | null } = $props();

  interface Row {
    asset: string;
    on: boolean;
    qty: string;
    price: string;
  }
  let rows = $state<Row[]>([]);
  let date = $state("");
  let res = $state<WhatIfManyResult | null>(null);
  let error = $state("");

  const find = (asset: string) => holdings.find((h) => h.asset === asset);
  const options = $derived(
    holdings
      .filter((h) => !rows.some((r) => r.asset === h.asset))
      .map((h) => ({ name: h.asset, label: h.name ?? h.asset, meta: `${h.name ? h.asset + " · " : ""}${qty(h.qty)} held` })),
  );

  function add(asset: string) {
    const row = rows.find((r) => r.asset === asset);
    if (row) row.on = true;
    else if (find(asset)) rows.push({ asset, on: true, qty: units(find(asset)!.qty), price: find(asset)!.price ?? "" });
  }

  // Quantities are integers scaled by 1e8.
  function units(scaled: number): string {
    const s = String(Math.floor(scaled)).padStart(9, "0");
    return `${s.slice(0, -8)}.${s.slice(-8)}`.replace(/\.?0+$/, "");
  }
  const shares = [
    { value: "25", label: "25%" },
    { value: "50", label: "50%" },
    { value: "75", label: "75%" },
    { value: "100", label: "All" },
  ];
  const shareOf = (r: Row) => shares.find((s) => units((find(r.asset)!.qty * Number(s.value)) / 100) === r.qty)?.value ?? "";

  let box = $state<HTMLElement>();
  let seen = 0;
  $effect(() => {
    if (!pick || pick.n === seen) return;
    seen = pick.n;
    add(pick.asset);
    box?.scrollIntoView({ block: "center", behavior: "smooth" });
  });

  const active = $derived(rows.filter((r) => r.on && find(r.asset)));
  const ready = $derived(active.filter((r) => r.price.trim() && r.qty.trim()));
  const request = $derived(JSON.stringify({ date: date.trim(), sales: ready.map((r) => ({ asset: r.asset, qty: r.qty.trim(), price: r.price.trim() })) }));

  // Works it out again shortly after anything changes; a late answer to an
  // older question is dropped.
  let asked = 0;
  $effect(() => {
    const body = request;
    const mine = ++asked;
    res = null;
    error = "";
    if (!ready.length) return;
    const timer = setTimeout(() => {
      post<WhatIfManyResult>("/api/whatif/many", JSON.parse(body))
        .then((r) => mine === asked && (res = r))
        .catch((e: Error) => mine === asked && (error = e.message));
    }, 400);
    return () => clearTimeout(timer);
  });

  const result = (asset: string) => res?.sales.find((s) => s.asset === asset);
</script>

<div bind:this={box}>
  <SettingsSection title="What if I sell" description="Add one or more holdings and see the tax on selling them together. They share your exemption and losses. Nothing is stored.">
    {#if rows.length}
      <Table ariaLabel="Sales to try" unsorted>
        {#snippet header()}
          <TableHeaderCell label="Holding" />
          <TableHeaderCell label="How much" />
          <TableHeaderCell label="Units" />
          <TableHeaderCell label="Price each (€, after fees)" />
          <TableHeaderCell label="You get" numeric />
          <TableHeaderCell label="Gain or loss" numeric />
          <TableHeaderCell label="" />
        {/snippet}
        {#each rows as r, i (r.asset)}
          {@const h = find(r.asset)}
          {#if h}
            <tr class:off={!r.on}>
              <td>
                <Checkbox bind:checked={r.on} label={h.name ?? r.asset} />
                <div class="muted small">{qty(h.qty)} held</div>
              </td>
              <td>
                <SegmentedControl ariaLabel={`How much ${r.asset} to sell`} options={shares} value={shareOf(r)} disabled={!r.on} onchange={(v: string) => (r.qty = units((h.qty * Number(v)) / 100))} />
                {#if h.tax_free_qty && active.length === 1 && r.on}
                  <div class="max"><Button size="sm" tone="success" label="Most I can sell tax-free" onclick={() => (r.qty = units(h.tax_free_qty!))} /></div>
                {/if}
              </td>
              <td class="input"><TextInput bind:value={r.qty} disabled={!r.on} /></td>
              <td class="input"><TextInput bind:value={r.price} disabled={!r.on} placeholder="price" /></td>
              <td class="num">{r.on && result(r.asset) ? money(result(r.asset)!.proceeds) : ""}</td>
              <td class="num">{r.on && result(r.asset) ? money(result(r.asset)!.gain) : ""}</td>
              <td><Button size="sm" label="Remove" onclick={() => rows.splice(i, 1)} /></td>
            </tr>
          {/if}
        {/each}
      </Table>
    {/if}

    <div class="controls">
      <div class="add">
        <Typeahead {options} fallbackLabel={rows.length ? "Add another holding" : "Add a holding"} placeholder="Type a name or ticker" highlightFirstOption onselect={add} />
      </div>
      {#if rows.length}
        <label>Date <TextInput bind:value={date} placeholder="today" /></label>
      {/if}
    </div>

    {#if error}
      <Notice tone="error" variant="inline" message={error.replace(/^what if: /, "")} />
    {:else if res}
      <Notice
        tone={res.extra.Minor > 0 ? "warning" : "success"}
        variant="inline"
        title={res.extra.Minor > 0 ? `${money(res.extra)} more tax` : "No extra tax"}
      >
        <p>You get {money(res.proceeds)} for holdings that cost {money(res.cost)}: {res.gain.Minor < 0 ? "a loss" : "a gain"} of <strong>{money({ ...res.gain, Minor: Math.abs(res.gain.Minor) })}</strong> overall.</p>
        <p>{res.year} CGT: {money(res.cgt.before)} now, {money(res.cgt.after)} after.{#if res.exit_tax.before.Minor || res.exit_tax.after.Minor} Exit tax on funds: {money(res.exit_tax.before)} now, {money(res.exit_tax.after)} after.{/if}</p>
      </Notice>
    {:else if active.length > ready.length}
      <p class="muted small">Give a price and an amount for each ticked holding.</p>
    {/if}
  </SettingsSection>
</div>

<style>
  .controls {
    display: flex;
    gap: var(--space-6);
    align-items: center;
    flex-wrap: wrap;
    margin: var(--space-4) 0;
  }
  .add {
    min-width: 260px;
  }
  label {
    display: flex;
    gap: var(--space-3);
    align-items: center;
    font-size: var(--font-size-sm);
  }
  .input {
    min-width: 120px;
  }
  .max {
    margin-top: var(--space-2);
  }
  .off td {
    opacity: 0.5;
  }
</style>
