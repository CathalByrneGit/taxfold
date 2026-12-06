<script lang="ts">
  import Glossed from "../components/Glossed.svelte";
  import { Chip, Notice, Spinner, Table, TableHeaderCell } from "@kenn-io/kit-ui";
  import { get, money, type FilingSheet } from "../lib/api";

  let { year }: { year: number } = $props();
  let sheet = $state<FilingSheet | null>(null);
  let error = $state("");
  $effect(() => {
    if (!year) return;
    sheet = null;
    error = "";
    get<FilingSheet>(`/api/sheet?year=${year}`)
      .then((s) => (sheet = s))
      .catch((e: Error) => (error = e.message));
  });
  const checks = $derived(sheet ? sheet.lines.filter((l) => l.status === "check").length : 0);
</script>

{#if error}
  <Notice tone="error" title="The filing sheet could not be made" message={error} />
{:else if !sheet}
  <Spinner />
{:else}
  <section>
    <p>
      Where each figure goes on {sheet.forms.join(" and ")}, in the order the form asks for it. Line numbers are from Revenue's {sheet.form_year} forms.
    </p>
    {#if checks}
      <Notice tone="warning" variant="inline" message={`${checks} line(s) depend on something taxfold cannot tell from your files: choose from the options shown.`} />
    {/if}
  </section>
  {#each sheet.forms as form (form)}
    <section>
      <h2>{form} <a class="small" href={sheet.form_sources[form]} target="_blank" rel="noreferrer">the form (PDF)</a></h2>
      <Table ariaLabel={`${form} lines`} unsorted>
        {#snippet header()}
          <TableHeaderCell label="Line" />
          <TableHeaderCell label="What" />
          <TableHeaderCell label="Amount" numeric />
          <TableHeaderCell label="" />
        {/snippet}
        {#each sheet.lines.filter((l) => l.form === form) as l, i (form + i)}
          <tr>
            <td class="nowrap">{l.line}</td>
            <td>
              <div><Glossed text={l.text} /></div>
              {#if l.options.length}
                <ul class="small">
                  {#each l.options as o (o)}<li>{o}</li>{/each}
                </ul>
              {/if}
              {#if l.note}<div class="muted small"><Glossed text={l.note} /></div>{/if}
            </td>
            <td class="num nowrap">
              {#if l.count}<span class="muted small">{l.count} disposals,</span>{/if}
              {l.amount ? money(l.amount) : ""}
            </td>
            <td>{#if l.status === "check"}<Chip size="sm" tone="warning">Choose the line</Chip>{/if}</td>
          </tr>
        {/each}
      </Table>
    </section>
  {:else}
    <p class="muted">Nothing to enter for {year} from the records imported.</p>
  {/each}
  <section>
    {#each sheet.notes as n (n)}<p class="muted small"><Glossed text={n} /></p>{/each}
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
  ul {
    margin: var(--space-2) 0;
    padding-left: var(--space-6);
  }
  .nowrap {
    white-space: nowrap;
  }
</style>
