<script lang="ts">
  import { EmptyState, Notice, Spinner, Table, TableHeaderCell } from "@kenn-io/kit-ui";
  import { get, money, type Summary } from "../lib/api";

  let summary = $state<Summary | null>(null);
  let error = $state("");

  $effect(() => {
    get<Summary>("/api/summary")
      .then((s) => (summary = s))
      .catch((e: Error) => (error = e.message));
  });
</script>

{#if error}
  <Notice tone="error" title="The summary could not be built" message={error} />
{:else if !summary}
  <Spinner />
{:else if !summary.years.length}
  <EmptyState title="No records yet" description="Import some statements first." />
{:else}
  <section>
    <h2>Year by year <span class="muted small">euro, as received</span></h2>
    <Table unsorted ariaLabel="Year by year">
      {#snippet header()}
        <TableHeaderCell label="Year" />
        <TableHeaderCell label="Interest" numeric />
        <TableHeaderCell label="Dividends" numeric />
        <TableHeaderCell label="Fund distributions" numeric />
        <TableHeaderCell label="Fees paid" numeric />
        <TableHeaderCell label="Gains" numeric />
        <TableHeaderCell label="Losses" numeric />
        <TableHeaderCell label="Sales" numeric />
      {/snippet}
      {#each summary.years as y (y.year)}
        <tr>
          <td><a href={`/?year=${y.year}`}>{y.year}</a></td>
          <td class="num">{money(y.interest)}</td>
          <td class="num">{money(y.dividends)}</td>
          <td class="num">{money(y.fund_distributions)}</td>
          <td class="num">{money(y.fees)}</td>
          <td class="num">{money(y.gains)}</td>
          <td class="num">{money(y.losses)}</td>
          <td class="num">{y.disposals}</td>
        </tr>
      {/each}
    </Table>
    <p class="muted small">
      Dividends are what arrived, after any tax withheld. Gains and losses are realised capital gains before losses carried forward and
      the exemption; each year's checklist has the tax figures.
      {#if summary.not_in_eur}{summary.not_in_eur} payment(s) not in euro are left out until you fetch exchange rates (Settings).{/if}
    </p>
  </section>

  {#each summary.years as y (y.year)}
    {#if y.accounts.length}
      <section>
        <h2>{y.year} accounts with balances <span class="muted small">average balance and the interest it earned</span></h2>
        <Table unsorted ariaLabel={`${y.year} accounts with balances`}>
          {#snippet header()}
            <TableHeaderCell label="Account" />
            <TableHeaderCell label="Period" />
            <TableHeaderCell label="Average balance" numeric />
            <TableHeaderCell label="Interest" numeric />
            <TableHeaderCell label="Effective rate" numeric />
          {/snippet}
          {#each y.accounts as a (a.account)}
            <tr>
              <td>{a.account}</td>
              <td class="nowrap">{a.from} to {a.to} <span class="muted small">({a.days} days)</span></td>
              <td class="num">{money(a.average_balance)}</td>
              <td class="num">{money(a.interest)}</td>
              <td class="num">{a.effective_rate ?? "—"}</td>
            </tr>
          {/each}
        </Table>
        <p class="muted small">The effective rate is the interest received, divided by the average balance on the days the statements cover, for a year. It needs at least 30 days of balances and some interest.</p>
      </section>
    {/if}
    {#if y.institutions.length}
      <section>
        <h2>{y.year} by institution</h2>
        <Table unsorted ariaLabel={`${y.year} by institution`}>
          {#snippet header()}
            <TableHeaderCell label="Institution" />
            <TableHeaderCell label="Interest" numeric />
            <TableHeaderCell label="Dividends" numeric />
            <TableHeaderCell label="Fund distributions" numeric />
            <TableHeaderCell label="Fees paid" numeric />
            <TableHeaderCell label="Records" numeric />
          {/snippet}
          {#each y.institutions as i (i.institution)}
            <tr>
              <td>{i.institution}</td>
              <td class="num">{money(i.interest)}</td>
              <td class="num">{money(i.dividends)}</td>
              <td class="num">{money(i.fund_distributions)}</td>
              <td class="num">{money(i.fees)}</td>
              <td class="num">{i.records}</td>
            </tr>
          {/each}
        </Table>
      </section>
    {/if}
  {/each}

  <section>
    <h2>About fees</h2>
    {#each summary.fees_notes as n (n)}<p class="muted small">{n}</p>{/each}
  </section>
{/if}

<style>
  section {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }
  .nowrap {
    white-space: nowrap;
  }
  h2 {
    font-size: var(--font-size-md);
    display: flex;
    align-items: baseline;
    gap: var(--space-4);
  }
</style>
