<script lang="ts">
  import { Button, Chip, EmptyState, Notice, Spinner, Table, TableHeaderCell } from "@kenn-io/kit-ui";
  import PromptPreview from "../components/PromptPreview.svelte";
  import { get, money, post, type Amount, type KindRun, type ReviewView, type WithError } from "../lib/api";

  let { year, onqueued }: { year: number; onqueued: () => void } = $props();

  let view = $state<ReviewView | null>(null);
  let error = $state("");
  let msg = $state("");
  let run = $state<KindRun | null>(null);
  let runError = $state("");
  let busy = $state(false);

  function load() {
    if (!year) return;
    get<ReviewView>(`/api/review?year=${year}`)
      .then((v) => (view = v))
      .catch((e: Error) => (error = e.message));
  }
  $effect(load);

  async function act(path: string, done: (r: Record<string, number | boolean>) => string, body: object = {}) {
    busy = true;
    try {
      msg = done(await post<Record<string, number | boolean>>(path, body));
      run = null;
      onqueued();
      load();
    } catch (e) {
      msg = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  // Mergers that paid new shares are settled by a market value Yahoo's close
  // can estimate; shown first, saved only if you say so.
  interface MergerEstimate {
    date: string;
    from: string;
    to: string;
    from_qty: string;
    to_qty: string;
    new_value: { price: string; currency: string; price_date: string; eur: Amount };
    cash: Amount;
  }
  interface MergerEstimates {
    estimates: MergerEstimate[];
    skipped: string[];
  }
  let mergerEstimates = $state<MergerEstimates | null>(null);
  let mergerMsg = $state<{ ok: boolean; text: string } | null>(null);
  async function estimateMergers(apply: boolean) {
    busy = true;
    mergerMsg = null;
    try {
      const r = await post<{ estimates: MergerEstimates; applied: boolean }>("/api/reorgs/estimate", { apply });
      if (apply) {
        mergerEstimates = null;
        mergerMsg = { ok: true, text: `Saved ${r.estimates.estimates.length} merger value(s). Remove one on the Values page to undo it. Any cash is queued above as sale proceeds for you to apply.` };
        onqueued();
        load();
      } else {
        mergerEstimates = r.estimates;
        if (!r.estimates.estimates.length && !r.estimates.skipped.length) mergerMsg = { ok: true, text: "No merger is waiting for a value." };
      }
    } catch (e) {
      mergerMsg = { ok: false, text: (e as Error).message };
    } finally {
      busy = false;
    }
  }

  async function suggest(send: boolean) {
    busy = true;
    runError = "";
    try {
      const r = await post<WithError<KindRun>>("/api/review/suggest", { year, send });
      run = r.result;
      runError = r.error ?? "";
      if (send) {
        onqueued();
        load();
      }
    } catch (e) {
      runError = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

{#if error}
  <Notice tone="error" message={error} />
{:else if !view}
  <Spinner />
{:else}
  {#if msg}<Notice tone="success" variant="inline" message={msg} />{/if}
  <section>
    <h2>Queued changes <Chip size="sm" tone={view.rows.length ? "info" : "muted"}>{view.rows.length}</Chip></h2>
    {#if view.rows.length}
      <Table ariaLabel="Queued changes" unsorted>
        {#snippet header()}
          <TableHeaderCell label="Date" />
          <TableHeaderCell label="Description" />
          <TableHeaderCell label="Amount" numeric />
          <TableHeaderCell label="Change" />
          <TableHeaderCell label="Suggested by" />
          <TableHeaderCell label="" />
        {/snippet}
        {#each view.rows as row (row.edit.record_id)}
          <tr>
            <td class="nowrap">{row.record.date}</td>
            <td>{row.record.description}<div class="muted small">{row.record.institution}</div></td>
            <td class="num">{money(row.record.amount)}</td>
            <td><Chip size="sm" tone="muted">{row.edit.from}</Chip> → <Chip size="sm" tone="info">{row.edit.to}</Chip></td>
            <td class="small">{row.edit.suggested_by ? `${row.edit.suggested_by}: ${row.edit.reason ?? ""}` : "you"}</td>
            <td>
              <Button
                size="sm"
                surface="outline"
                label="Drop"
                title="Drop this change; the record keeps its kind"
                disabled={busy}
                onclick={() => act("/api/review/drop", () => `Dropped the change to ${row.record.description}.`, { id: row.edit.record_id })}
              />
            </td>
          </tr>
        {/each}
      </Table>
      <div class="actions">
        <Button tone="success" surface="solid" label="Apply all" disabled={busy} onclick={() => act("/api/review/apply", (r) => `Applied ${r.applied} change(s).`)} />
        <Button tone="danger" surface="outline" label="Discard all" disabled={busy} onclick={() => act("/api/review/discard", () => "Discarded the queued changes.")} />
      </div>
    {:else}
      <EmptyState title="Nothing queued" description="Change a record's kind on the Records page; changes wait here until you apply them." />
    {/if}
  </section>

  {#if view.mergers > 0 || mergerEstimates}
    <section>
      <h2>Mergers waiting for a value <Chip size="sm" tone="warning">{view.mergers}</Chip></h2>
      <p class="small">
        A merger that paid new shares, or shares and cash, is settled with the market value of the new shares on the day, which the export does not give. Its cash is not sent to the model: entering the value is what settles it.
        You can estimate the value from Yahoo's closing price on the day and the ECB rate. It is an estimate, not a broker figure.
      </p>
      {#if mergerEstimates}
        {#each mergerEstimates.estimates as e (e.date + e.from)}
          <p class="small">
            <strong>{e.date}: {e.from_qty} {e.from} became {e.to_qty} {e.to}</strong>
            · close {e.new_value.price} {e.new_value.currency} on {e.new_value.price_date} · new shares ≈ {money(e.new_value.eur)}{#if e.cash.Minor > 0} · cash {money(e.cash)}{/if}
          </p>
        {/each}
        {#each mergerEstimates.skipped as s (s)}<p class="muted small">Not estimated: {s}</p>{/each}
        {#if mergerEstimates.estimates.length}
          <div class="actions"><Button tone="info" surface="solid" busy={busy} label="Save these as the merger values" onclick={() => estimateMergers(true)} /></div>
        {/if}
      {:else}
        <div class="actions"><Button busy={busy} label="Estimate from Yahoo prices" onclick={() => estimateMergers(false)} /></div>
      {/if}
      {#if mergerMsg}<Notice tone={mergerMsg.ok ? "success" : "error"} variant="inline" message={mergerMsg.text} />{/if}
    </section>
  {/if}

  <section>
    <h2>Unclassified records in {year} <Chip size="sm" tone={view.unknown ? "warning" : "muted"}>{view.unknown}</Chip></h2>
    {#if view.unknown}
      <p class="small">Your model can suggest kinds for them. Suggestions are only queued here; nothing changes until you apply them.</p>
      {#if !view.model.enabled}
        <p class="muted small">Model suggestions are off. Turn them on in Settings.</p>
      {:else}
        <div class="actions">
          <Button label="Show what would be sent" disabled={busy} onclick={() => suggest(false)} />
          {#if run && !run.sent && !run.blocked}
            <Button tone="info" surface="solid" label="Send and queue suggestions" busy={busy} onclick={() => suggest(true)} />
          {/if}
        </div>
      {/if}
      {#if runError}<Notice tone="warning" variant="inline" message={runError} />{/if}
      {#if run}
        {#if run.sent}
          <Notice
            tone="success"
            variant="inline"
            message={`Queued ${run.queued?.length ?? 0} suggestion(s); the model was unsure about ${run.unsure}. ${run.kept?.length ? `${run.kept.length} of your own queued changes were kept.` : ""}`}
          />
          {#each run.dropped ?? [] as d (d)}<p class="muted small">{d}</p>{/each}
        {:else}
          <PromptPreview dest={run} prompt={run.prompt} what={`${run.prompt?.rows ?? 0} unclassified record(s)`} />
        {/if}
      {/if}
    {/if}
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
    align-items: center;
    gap: var(--space-3);
  }
  .actions {
    display: flex;
    gap: var(--space-4);
  }
  .nowrap {
    white-space: nowrap;
  }
</style>
