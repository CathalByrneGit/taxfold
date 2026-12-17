<script lang="ts">
  import Glossed from "../components/Glossed.svelte";
  import { Chip, Notice, Spinner, Table, TableHeaderCell } from "@kenn-io/kit-ui";
  import { get, post, type ChecksResult, type DocumentsResult } from "../lib/api";

  let { year }: { year: number } = $props();
  let res = $state<ChecksResult | null>(null);
  let docs = $state<DocumentsResult | null>(null);
  let error = $state("");
  // Checked-off findings: looked at and fine. They come back if their text changes.
  let done = $state<string[]>([]);
  let showDone = $state(false);
  let doneError = $state("");
  async function setDone(ids: string[], on: boolean) {
    doneError = "";
    try {
      done = await post<string[]>("/api/checks/done", { year, ids, done: on });
    } catch (e) {
      doneError = (e as Error).message;
    }
  }
  const open = $derived(res?.findings.filter((f) => !done.includes(f.id)) ?? []);
  const ticked = $derived(res?.findings.filter((f) => done.includes(f.id)) ?? []);
  const docTone = { covered: "success", gaps: "warning", unchecked: "muted", get: "neutral" } as const;
  const docLabel = { covered: "Covered by your files", gaps: "Starts late or stops early", unchecked: "Too few records to tell", get: "Download and keep" };
  $effect(() => {
    if (!year) return;
    get<DocumentsResult>(`/api/documents?year=${year}`)
      .then((r) => (docs = r))
      .catch((e: Error) => (error = e.message));
    get<string[]>(`/api/checks/done?year=${year}`)
      .then((d) => (done = d))
      .catch((e: Error) => (doneError = e.message));
    get<ChecksResult>(`/api/checks?year=${year}`)
      .then((r) => (res = r))
      .catch((e: Error) => (error = e.message));
  });
</script>

{#if error}
  <Notice tone="error" message={error} />
{:else if !res}
  <Spinner />
{:else}
  <section>
    <h2>Findings <span class="muted small">as of {res.as_of}</span></h2>
    {#if doneError}<Notice tone="error" variant="inline" message={doneError} />{/if}
    {#if res.findings.length}
      {#each [...open, ...(showDone ? ticked : [])] as f (f.id)}
        {@const ok = done.includes(f.id)}
        <Notice tone={ok ? "success" : "warning"} variant="inline" title={ok ? `${f.check} · done` : f.check}>
          <div><Glossed text={f.message} /></div>
          <div class="fixes">
            {#if f.check === "transfer" && f.refs.length}
              <a href={`/records?${new URLSearchParams({ year: String(year), in: String(year), record: f.refs[0]! })}`}>Change what this payment is →</a>
              <a href={`/import?year=${year}`}>Import the other account →</a>
            {:else if f.check === "gap" || f.check === "coverage"}
              <a href={`/import?year=${year}`}>Import the statement →</a>
            {:else if f.refs.length}
              <a href={`/records?${new URLSearchParams({ year: String(year), in: String(year), record: f.refs[0]! })}`}>See the payment →</a>
            {/if}
            {#if ok}
              <button type="button" onclick={() => setDone([f.id], false)}>Not done after all</button>
            {:else}
              <button type="button" onclick={() => setDone([f.id], true)}>✓ Looks right</button>
            {/if}
          </div>
        </Notice>
      {/each}
      <div class="fixes">
        {#if open.length > 1}
          <button type="button" onclick={() => setDone(open.map((f) => f.id), true)}>✓ All {open.length} look right</button>
        {/if}
        {#if ticked.length}
          <button type="button" onclick={() => (showDone = !showDone)}>{showDone ? "Fold away" : "Show"} {ticked.length} done</button>
        {/if}
      </div>
      <p class="muted small">These are prompts to check nothing is missing, not errors.</p>
    {:else}
      <Notice tone="success" variant="inline" message="Nothing looks missing from the statements imported." />
    {/if}
  </section>
  <section>
    <h2>Accounts</h2>
    <Table ariaLabel="Accounts checked" unsorted>
      {#snippet header()}
        <TableHeaderCell label="Account" />
        <TableHeaderCell label="Records" numeric />
        <TableHeaderCell label="First" />
        <TableHeaderCell label="Last" />
        <TableHeaderCell label="Months with records" numeric />
        <TableHeaderCell label="" />
      {/snippet}
      {#each res.accounts as a (a.name)}
        <tr>
          <td>{a.name}</td>
          <td class="num">{a.records}</td>
          <td class="nowrap">{a.first}</td>
          <td class="nowrap">{a.last}</td>
          <td class="num">{a.active_months} of {a.span_months}</td>
          <td>{#if a.checked}<Chip size="sm" tone="success">Checked</Chip>{:else}<Chip size="sm" tone="muted" title={a.reason}>Not checked</Chip>{/if}</td>
        </tr>
      {/each}
    </Table>
  </section>
  {#if docs}
    <section>
      <h2>Documents to keep for {docs.year}</h2>
      <p class="muted small">Download these at the end of the year and keep them with your records, in case Revenue asks.</p>
      {#if docs.items.length}
        <Table ariaLabel="Documents to keep" unsorted>
          {#snippet header()}
            <TableHeaderCell label="Account" />
            <TableHeaderCell label="Document" />
            <TableHeaderCell label="Why" />
            <TableHeaderCell label="" />
          {/snippet}
          {#each docs.items as d (d.institution + d.document)}
            <tr>
              <td>{d.institution}</td>
              <td>{d.document}</td>
              <td class="muted">{d.why}</td>
              <td><Chip size="sm" tone={docTone[d.status]} title={d.detail}>{docLabel[d.status]}</Chip></td>
            </tr>
          {/each}
        </Table>
      {:else}
        <Notice tone="info" variant="inline" message="Import a statement and taxfold lists what to keep for it." />
      {/if}
    </section>
  {/if}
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
  .fixes {
    display: flex;
    gap: var(--space-6);
    align-items: baseline;
    flex-wrap: wrap;
    margin-top: var(--space-2);
  }
  .fixes a {
    font-weight: 600;
  }
  .fixes button {
    background: none;
    border: 0;
    padding: 0;
    font: inherit;
    color: var(--text-muted);
    text-decoration: underline;
    cursor: pointer;
  }
  .nowrap {
    white-space: nowrap;
  }
</style>
