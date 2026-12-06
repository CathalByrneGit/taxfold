<script lang="ts">
  import Glossed from "../components/Glossed.svelte";
  import { Chip, EmptyState, Notice, Spinner, Table, TableHeaderCell } from "@kenn-io/kit-ui";
  import { get, type Calendar } from "../lib/api";

  let cal = $state<Calendar | null>(null);
  let error = $state("");
  $effect(() => {
    get<Calendar>("/api/deadlines")
      .then((c) => (cal = c))
      .catch((e: Error) => (error = e.message));
  });
</script>

{#if error}
  <Notice tone="error" message={error} />
{:else if !cal}
  <Spinner />
{:else if !cal.deadlines.length}
  <EmptyState title="No deadlines yet" description="Import some statements first." />
{:else}
  <section>
    <h2>Filing, payment and fund dates <span class="muted small">as of {cal.as_of}</span> <a class="small" href="/api/deadlines.ics" download="taxfold.ics">Download calendar (.ics)</a></h2>
    <Table ariaLabel="Deadlines" unsorted>
      {#snippet header()}
        <TableHeaderCell label="Date" />
        <TableHeaderCell label="Tax year" />
        <TableHeaderCell label="What" />
        <TableHeaderCell label="" />
      {/snippet}
      {#each cal.deadlines as d (d.id + d.date)}
        <tr class:muted={d.past}>
          <td class="nowrap">{d.date}</td>
          <td>{d.tax_year}</td>
          <td><Glossed text={d.title} />{#if d.detail}<div class="muted small"><Glossed text={d.detail} /></div>{/if}</td>
          <td>
            {#if d.past}<Chip size="sm" tone="muted">Past</Chip>{:else if d.kind === "deemed_disposal"}<Chip size="sm" tone="info">Fund anniversary</Chip>{:else}<Chip size="sm" tone="warning">Due</Chip>{/if}
          </td>
        </tr>
      {/each}
    </Table>
    <p class="muted small">The calendar file has the same dates. Import it into your calendar app; downloading it again later updates the same events.</p>
  </section>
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
  .nowrap {
    white-space: nowrap;
  }
</style>
