<script lang="ts">
  import { Button, Card, Disclosure, Notice, SegmentedControl, SelectDropdown, Spinner, Table, TableHeaderCell } from "@kenn-io/kit-ui";
  import { untrack } from "svelte";
  import { post } from "../lib/api";
  import { axes, cell, label, numericColumns, points, problem, slices, type ChartType, type QueryResult } from "../lib/chart";

  interface Props {
    sql: string;
    title?: string;
    chart?: ChartType;
    x?: string;
    y?: string;
  }
  let { sql: initialSQL, title = "", chart = "table", x = "", y = "" }: Props = $props();

  let sql = $state(untrack(() => initialSQL));
  let type = $state<ChartType>(untrack(() => chart));
  let xCol = $state(untrack(() => x));
  let yCol = $state(untrack(() => y));
  let result = $state<QueryResult | null>(null);
  let error = $state("");
  let busy = $state(false);

  async function run() {
    busy = true;
    error = "";
    try {
      const r = await post<QueryResult>("/api/query", { sql });
      ({ x: xCol, y: yCol } = axes(r, xCol, yCol));
      result = r;
    } catch (e) {
      result = null;
      error = (e as Error).message;
    }
    busy = false;
  }
  $effect(() => {
    untrack(() => void run());
  });

  const types = [
    { value: "table", label: "Table" },
    { value: "bar", label: "Bar" },
    { value: "line", label: "Line" },
    { value: "donut", label: "Donut" },
  ];
  const all = $derived(result ? points(result, xCol, yCol) : []);
  const why = $derived(problem(type, all));
  const data = $derived(type === "donut" ? slices(all) : all);
  const show = (v: number) => cell(yCol, v);

  // Bars are scaled to the largest size either side of zero.
  const largest = $derived(Math.max(1, ...data.map((p) => Math.abs(p.value))));
  const lo = $derived(Math.min(0, ...data.map((p) => p.value)));
  const hi = $derived(Math.max(0, ...data.map((p) => p.value)));
  const W = 320;
  const H = 140;
  const px = (i: number) => 6 + (i * (W - 12)) / Math.max(1, data.length - 1);
  const py = (v: number) => H - 6 - ((v - lo) * (H - 12)) / (hi - lo || 1);

  const colours = ["blue", "teal", "amber", "purple", "green", "orange"].map((c) => `var(--accent-${c})`);
  const total = $derived(data.reduce((s, p) => s + p.value, 0));
  // Each slice is a dash on a circle whose circumference is 100.
  const arcs = $derived.by(() => {
    let before = 0;
    return data.map((p, i) => {
      const share = (p.value * 100) / (total || 1);
      const arc = { ...p, share, offset: 25 - before, colour: colours[i % colours.length]! };
      before += share;
      return arc;
    });
  });
</script>

<Card>
  <div class="card">
    {#if title}<strong>{title}</strong>{/if}
    {#if error}
      <Notice tone="error" variant="inline" message={error} />
    {:else if !result}
      <Spinner />
    {:else}
      <div class="controls">
        <SegmentedControl ariaLabel="Show as" options={types} value={type} onchange={(v: string) => (type = v as ChartType)} />
        {#if type !== "table" && result.columns.length > 1}
          <SelectDropdown title="Group by" options={result.columns.map((c) => ({ value: c, label: label(c) }))} value={xCol} onchange={(v: string) => (xCol = v)} />
          <SelectDropdown title="Value" options={numericColumns(result).map((c) => ({ value: c, label: label(c) }))} value={yCol} onchange={(v: string) => (yCol = v)} />
        {/if}
      </div>
      {#if result.rows.length === 0}
        <p class="muted small">No rows matched.</p>
      {:else if why}
        <Notice tone="info" variant="inline" message={why} />
      {:else if type === "table"}
        <div class="scroll">
          <Table unsorted ariaLabel={title || "Query result"}>
            {#snippet header()}
              {#each result!.columns as c (c)}<TableHeaderCell label={label(c)} />{/each}
            {/snippet}
            {#each result.rows as row, i (i)}
              <tr>{#each row as v, j (j)}<td class:num={typeof v === "number"}>{cell(result.columns[j]!, v)}</td>{/each}</tr>
            {/each}
          </Table>
        </div>
      {:else if type === "bar"}
        <ul class="bars">
          {#each data as p, i (i)}
            <li>
              <span class="label" title={p.label}>{p.label}</span>
              <span class="track"><span class="bar" class:negative={p.value < 0} style:width={`${(Math.abs(p.value) * 100) / largest}%`}></span></span>
              <span class="value">{show(p.value)}</span>
            </li>
          {/each}
        </ul>
      {:else if type === "line"}
        <figure>
          <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={title || "Line chart"}>
            <line class="zero" x1="0" x2={W} y1={py(0)} y2={py(0)} />
            <polyline class="line" points={data.map((p, i) => `${px(i)},${py(p.value)}`).join(" ")} />
            {#each data as p, i (i)}
              <circle class="dot" cx={px(i)} cy={py(p.value)} r="3"><title>{p.label}: {show(p.value)}</title></circle>
            {/each}
          </svg>
          <figcaption class="muted small"><span>{data[0]!.label}</span><span>{show(lo)} to {show(hi)}</span><span>{data.at(-1)!.label}</span></figcaption>
        </figure>
      {:else}
        <div class="donut">
          <svg viewBox="0 0 42 42" role="img" aria-label={title || "Donut chart"}>
            {#each arcs as a, i (i)}
              <circle cx="21" cy="21" r="15.915" fill="none" stroke-width="7" style:stroke={a.colour} stroke-dasharray={`${a.share} ${100 - a.share}`} stroke-dashoffset={a.offset}><title>{a.label}: {show(a.value)}</title></circle>
            {/each}
          </svg>
          <ul>
            {#each arcs as a, i (i)}
              <li><span class="swatch" style:background={a.colour}></span><span class="label">{a.label}</span><span>{show(a.value)}</span><span class="muted">{Math.round(a.share)}%</span></li>
            {/each}
          </ul>
        </div>
      {/if}
      <p class="muted small">{result.rows.length} {result.rows.length === 1 ? "row" : "rows"}{result.truncated ? " (there are more)" : ""}. Worked out from your records by the query below; it is not a tax figure.</p>
    {/if}
    <Disclosure title="Query">
      <div class="query">
        <textarea bind:value={sql} rows="5" spellcheck="false" aria-label="SQL query"></textarea>
        <div><Button size="sm" label="Run" disabled={busy || !sql.trim()} onclick={run} /></div>
      </div>
    </Disclosure>
  </div>
</Card>

<style>
  .card,
  .query {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    min-width: 0;
  }
  .controls {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
  }
  .scroll {
    max-height: 320px;
    overflow: auto;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    font-size: var(--font-size-sm);
  }
  .bars {
    max-height: 320px;
    overflow: auto;
  }
  .bars li {
    display: grid;
    grid-template-columns: minmax(56px, 30%) 1fr auto;
    gap: var(--space-3);
    align-items: center;
  }
  .label {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .value {
    font-variant-numeric: tabular-nums;
  }
  .track {
    display: block;
    height: 14px;
  }
  .bar {
    display: block;
    height: 100%;
    min-width: 2px;
    border-radius: var(--radius-sm);
    background: var(--accent-blue);
  }
  .bar.negative {
    background: var(--accent-red);
  }
  figure {
    margin: 0;
  }
  figcaption {
    display: flex;
    justify-content: space-between;
    gap: var(--space-3);
  }
  figure svg {
    width: 100%;
    height: auto;
    display: block;
  }
  .zero {
    stroke: var(--border-default);
  }
  .line {
    fill: none;
    stroke: var(--accent-blue);
    stroke-width: 2;
    stroke-linejoin: round;
  }
  .dot {
    fill: var(--accent-blue);
  }
  .donut {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-5);
  }
  .donut svg {
    width: 140px;
    flex: none;
  }
  .donut ul {
    flex: 1;
    min-width: 180px;
  }
  .donut li {
    display: grid;
    grid-template-columns: 10px 1fr auto 3em;
    gap: var(--space-3);
    align-items: center;
  }
  .swatch {
    width: 10px;
    height: 10px;
    border-radius: var(--radius-sm);
  }
  textarea {
    font-family: var(--font-mono);
    font-size: var(--font-size-xs);
    padding: var(--space-3);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background: var(--bg-surface);
    color: var(--text-primary);
    resize: vertical;
  }
</style>
