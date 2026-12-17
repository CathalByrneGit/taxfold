<script lang="ts" module>
  import type { Amount } from "../lib/api";

  interface Tax {
    before: Amount;
    after: Amount;
  }
  export interface AskWhatIfMany {
    date: string;
    sales: { asset: string; name?: string; qty: number; proceeds: Amount; cost: Amount; gain: Amount }[];
    gain: Amount;
    cgt: Tax;
    exit_tax: Tax;
    extra: Amount;
    notice: string;
  }
</script>

<script lang="ts">
  import { Card } from "@kenn-io/kit-ui";
  import { money, qty } from "../lib/api";

  let { sale }: { sale: AskWhatIfMany } = $props();
  const change = (t: Tax) => ({ Minor: t.after.Minor - t.before.Minor, Currency: t.after.Currency });
  const taxes = $derived(
    [
      { label: "CGT", amount: change(sale.cgt) },
      { label: "Exit tax", amount: change(sale.exit_tax) },
    ].filter((t) => t.amount.Minor !== 0),
  );
</script>

<Card>
  <div class="card">
    <strong>If you sold these together</strong>
    <span class="muted small">on {sale.date}</span>
    {#each sale.sales as s (s.asset)}
      <div class="holding">
        <span>{qty(s.qty)} {s.name ?? s.asset}</span>
        <dl class="small">
          <dt>You'd get</dt><dd>{money(s.proceeds)}</dd>
          <dt>They cost you</dt><dd>{money(s.cost)}</dd>
          <dt>{s.gain.Minor < 0 ? "Loss" : "Gain"}</dt><dd>{money(s.gain)}</dd>
        </dl>
      </div>
    {/each}
    <dl>
      <dt>Together</dt><dd>{money(sale.gain)}</dd>
      {#if taxes.length > 1}
        {#each taxes as t (t.label)}<dt>{t.label}</dt><dd>{money(t.amount)}</dd>{/each}
      {/if}
      <dt class="total">Extra tax</dt><dd class="total">{money(sale.extra)}</dd>
    </dl>
    <p class="muted small">Worked out by taxfold in one go, so they share your exemption and losses. Nothing is stored. {sale.notice}</p>
  </div>
</Card>

<style>
  .card,
  .holding {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }
  .holding {
    gap: var(--space-2);
    padding-bottom: var(--space-3);
    border-bottom: 1px solid var(--border-default);
  }
  dl {
    display: grid;
    grid-template-columns: 1fr auto;
    gap: var(--space-2) var(--space-4);
    margin: 0;
  }
  dd {
    margin: 0;
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .total {
    font-weight: var(--font-weight-semibold);
  }
  p {
    margin: 0;
  }
</style>
