<script lang="ts">
  import { Button } from "@kenn-io/kit-ui";
  import QueryCard from "../components/QueryCard.svelte";
  import type { ChartType } from "../lib/chart";

  let { year }: { year: number } = $props();

  const examples: { title: string; chart: ChartType; sql: (y: number) => string }[] = [
    { title: "Dividends by month", chart: "bar", sql: (y) => `SELECT month, sum(amount_cents) AS total_cents\nFROM payments\nWHERE kind LIKE 'dividend%' AND year = ${y}\nGROUP BY month ORDER BY month` },
    { title: "Interest by institution", chart: "donut", sql: (y) => `SELECT institution, sum(amount_cents) AS total_cents\nFROM payments\nWHERE kind = 'interest' AND year = ${y}\nGROUP BY institution` },
    { title: "Money in by kind", chart: "bar", sql: (y) => `SELECT kind, sum(amount_cents) AS total_cents\nFROM payments\nWHERE amount_cents > 0 AND year = ${y}\nGROUP BY kind ORDER BY total_cents DESC` },
    { title: "Trades", chart: "table", sql: (y) => `SELECT date, asset, side, quantity, total_cents\nFROM trades\nWHERE year = ${y}\nORDER BY date` },
  ];
  let selected = $state(0);
</script>

<p class="muted small">Look through your payments and trades. Pick a starting point, change how it's shown, or open Query and edit the SQL. Nothing here can change your data.</p>
<div class="examples">
  {#each examples as e, i (e.title)}
    <Button size="sm" tone={i === selected ? "info" : undefined} label={e.title} onclick={() => (selected = i)} />
  {/each}
</div>
{#key `${selected}-${year}`}
  <QueryCard title={examples[selected]!.title} chart={examples[selected]!.chart} sql={examples[selected]!.sql(year)} />
{/key}

<style>
  p {
    margin: 0;
  }
  .examples {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
  }
</style>
