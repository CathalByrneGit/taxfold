<script lang="ts" module>
  import type { Amount } from "../lib/api";

  export interface AskWhatIf {
    year: number;
    date: string;
    asset: string;
    name?: string;
    regime: string;
    qty: number;
    held: number;
    proceeds: Amount;
    cost: Amount;
    gain: Amount;
    extra: Amount;
    due: string;
    notes: string[];
    notice: string;
  }
</script>

<script lang="ts">
  import { Card } from "@kenn-io/kit-ui";
  import { money, qty } from "../lib/api";

  let { sale }: { sale: AskWhatIf } = $props();
  const tax = $derived(sale.regime === "exit_tax" ? "exit tax" : "CGT");
</script>

<Card>
  <div class="card">
    <strong>If you sold {qty(sale.qty)} {sale.name ?? sale.asset}</strong>
    <span class="muted small">of {qty(sale.held)} held, on {sale.date}</span>
    <dl>
      <dt>You'd get</dt><dd>{money(sale.proceeds)}</dd>
      <dt>They cost you</dt><dd>{money(sale.cost)}</dd>
      <dt>{sale.gain.Minor < 0 ? "Loss" : "Gain"}</dt><dd>{money(sale.gain)}</dd>
      <dt class="total">{sale.extra.Minor < 0 ? `Change in ${tax}` : `Extra ${tax}`}</dt><dd class="total">{money(sale.extra)}</dd>
      {#if sale.due}<dt>Pay by</dt><dd>{sale.due}</dd>{/if}
    </dl>
    {#if sale.notes.length}
      <ul class="small">{#each sale.notes as n (n)}<li>{n}</li>{/each}</ul>
    {/if}
    <p class="muted small">Worked out by taxfold the same way as your report. Nothing is stored. {sale.notice}</p>
  </div>
</Card>

<style>
  .card {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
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
  ul {
    margin: 0;
    padding-left: var(--space-5);
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
  p {
    margin: 0;
  }
</style>
