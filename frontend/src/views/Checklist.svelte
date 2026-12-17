<script lang="ts">
  import { fixesFor } from "../lib/fixes";
  import Glossed from "../components/Glossed.svelte";
  import { Card, Chip, EmptyState, Notice, Spinner, Table, TableHeaderCell, TableSort } from "@kenn-io/kit-ui";
  import { get, money, qty, ruleValue, type Disposal, type Explanation, type Report } from "../lib/api";

  let { year }: { year: number } = $props();

  let report = $state<Report | null>(null);
  let error = $state("");
  let selected = $state<string | null>(null);
  let detail = $state<Explanation | null>(null);
  let detailError = $state("");

  const sorter = new TableSort<Disposal>({
    date: (d) => d.date,
    asset: (d) => d.asset,
    qty: (d) => d.qty,
    proceeds: (d) => d.proceeds.Minor,
    cost: (d) => d.cost.Minor,
    gain: (d) => d.gain.Minor,
  });
  const disposals = $derived(report ? sorter.sort(report.disposals) : []);

  $effect(() => {
    if (!year) return;
    report = null;
    error = "";
    selected = null;
    get<Report>(`/api/report?year=${year}`)
      .then((r) => (report = r))
      .catch((e: Error) => (error = e.message));
  });

  $effect(() => {
    const id = selected;
    detail = null;
    detailError = "";
    if (!id) return;
    get<Explanation>(`/api/explain?year=${year}&id=${encodeURIComponent(id)}`)
      .then((d) => (detail = { ...d, records: d.records ?? [], trades: d.trades ?? [], rules: d.rules ?? [] }))
      .catch((e: Error) => (detailError = e.message));
  });
</script>

{#if error}
  <Notice tone="error" title="The report could not be computed" message={error} />
{:else if !report}
  <Spinner />
{:else}
  <div class="layout" class:with-detail={selected}>
    <div class="main">
      <section>
        <h2>What you need to do</h2>
        <div class="cards">
          {#each report.tasks as t (t.id)}
            <Card title={t.title} meta={t.due ? `By ${t.due}` : undefined}>
              <p class="small"><Glossed text={t.detail} /></p>
            </Card>
          {/each}
        </div>
      </section>

      {#if report.flags.length}
        <section>
          <h2>Needs your decision <Chip tone="warning" size="sm">{report.flags.length}</Chip></h2>
          <div class="flags">
            {#each report.flags as f (f.id)}
              {@const fixes = fixesFor(f, report.year)}
              <Notice tone="warning" variant="inline">
                <div><Glossed text={f.message} /></div>
                {#if fixes.length}
                  <div class="fixes">
                    {#each fixes as fix (fix.href)}<a href={fix.href}>{fix.label} →</a>{/each}
                  </div>
                {/if}
              </Notice>
            {/each}
          </div>
        </section>
      {/if}

      <section>
        <h2>
          Figures
          <a class="small" href={`/api/evidence.zip?year=${report.year}`} download>Download evidence pack (.zip)</a>
        </h2>
        {#if report.figures.length}
          <Table unsorted ariaLabel="Figures for the tax year">
            {#snippet header()}
              <TableHeaderCell label="Figure" />
              <TableHeaderCell label="Form" />
              <TableHeaderCell label="Amount" numeric />
            {/snippet}
            {#each report.figures as f (f.id)}
              <tr class="clickable" class:selected={selected === f.id} onclick={() => (selected = selected === f.id ? null : f.id)}>
                <td><Glossed text={f.label} /><div class="muted small mono">{f.id}</div></td>
                <td>{f.form ?? ""}</td>
                <td class="num">{money(f.amount)}</td>
              </tr>
            {/each}
          </Table>
          <p class="muted small">Select a figure to see the records and rules behind it.</p>
        {:else}
          <EmptyState title="No figures yet" description="Import some statements first." />
        {/if}
      </section>

      {#if report.disposals.length}
        <section>
          <h2>Disposals</h2>
          <Table ariaLabel="Disposals">
            {#snippet header()}
              <TableHeaderCell label="Date" sort={sorter} column="date" />
              <TableHeaderCell label="Asset" sort={sorter} column="asset" />
              <TableHeaderCell label="Quantity" numeric sort={sorter} column="qty" />
              <TableHeaderCell label="Proceeds" numeric sort={sorter} column="proceeds" />
              <TableHeaderCell label="Cost" numeric sort={sorter} column="cost" />
              <TableHeaderCell label="Gain" numeric sort={sorter} column="gain" />
            {/snippet}
            {#each disposals as d (d.trade_id)}
              <tr>
                <td class="nowrap">{d.date}</td>
                <td>{d.asset}</td>
                <td class="num">{qty(d.qty)}</td>
                <td class="num">{money(d.proceeds)}</td>
                <td class="num">{money(d.cost)}</td>
                <td class="num">{money(d.gain)}</td>
              </tr>
            {/each}
          </Table>
        </section>
      {/if}
    </div>

    {#if selected}
      <aside class="detail" aria-label="Figure detail">
        {#if detailError}
          <Notice tone="error" message={detailError} />
        {:else if !detail}
          <Spinner />
        {:else}
          <h2>{detail.figure.label}</h2>
          <p class="amount num">{money(detail.figure.amount)}</p>
          {#if detail.figure.note}<p class="small"><Glossed text={detail.figure.note} /></p>{/if}
          {#if detail.records.length}
            <h3>Records ({detail.records.length})</h3>
            <ul>
              {#each detail.records.slice(0, 50) as r (r.id)}
                <li class="small"><span class="nowrap">{r.date}</span> {r.description} <span class="num">{money(r.amount)}</span></li>
              {/each}
            </ul>
          {/if}
          {#if detail.trades.length}
            <h3>Trades ({detail.trades.length})</h3>
            <ul>
              {#each detail.trades.slice(0, 50) as t (t.id)}
                <li class="small"><span class="nowrap">{t.date}</span> {t.side} {qty(t.qty)} {t.asset} <span class="num">{money(t.total)}</span></li>
              {/each}
            </ul>
          {/if}
          {#if detail.rules.length}
            <h3>Rules</h3>
            <ul>
              {#each detail.rules as v (v.id)}
                <li class="small">{v.label}: {ruleValue(v)} {#if v.source.startsWith("https://")}<a href={v.source} target="_blank" rel="noreferrer">source</a>{/if}</li>
              {/each}
            </ul>
          {/if}
        {/if}
      </aside>
    {/if}
  </div>
{/if}

<style>
  .layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-7);
  }
  .layout.with-detail {
    grid-template-columns: minmax(0, 1fr) clamp(280px, 28vw, 380px);
  }
  .main {
    display: flex;
    flex-direction: column;
    gap: var(--space-7);
  }
  section {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }
  h2 {
    font-size: var(--font-size-md);
    display: flex;
    align-items: center;
    gap: var(--space-3);
  }
  h3 {
    font-size: var(--font-size-sm);
    margin-top: var(--space-5);
  }
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
    gap: var(--space-4);
  }
  .fixes {
    display: flex;
    gap: var(--space-6);
    margin-top: var(--space-2);
    font-weight: var(--font-weight-semibold);
  }
  .fixes a {
    color: var(--accent-blue);
  }
  .flags {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }
  .clickable {
    cursor: pointer;
  }
  .selected {
    background: var(--selected-bg);
  }
  .mono {
    font-family: var(--font-mono);
  }
  .nowrap {
    white-space: nowrap;
  }
  .detail {
    position: sticky;
    top: 0;
    align-self: start;
    border-left: 1px solid var(--border-muted);
    padding-left: var(--space-6);
  }
  .detail ul {
    padding-left: var(--space-6);
    margin: var(--space-3) 0;
  }
  .amount {
    font-size: var(--font-size-xl);
    text-align: left;
    margin: var(--space-3) 0;
  }
  @media (max-width: 900px) {
    .layout.with-detail {
      grid-template-columns: minmax(0, 1fr);
    }
    .detail {
      position: static;
      border-left: 0;
      padding-left: 0;
    }
  }
</style>
