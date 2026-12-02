<script lang="ts">
  import { Button, Chip, EmptyState, Notice, Spinner, Table, TableHeaderCell } from "@kenn-io/kit-ui";
  import PromptPreview from "../components/PromptPreview.svelte";
  import { get, money, post, upload, type FormatsResult, type MappingInfo, type ModelStatus } from "../lib/api";

  let info = $state<{ mappings: MappingInfo[]; model: ModelStatus } | null>(null);
  let error = $state("");
  let sample = $state<FileList | null>(null);
  let spec = $state("");
  let res = $state<FormatsResult | null>(null);
  let busy = $state(false);
  let msg = $state("");

  function load() {
    get<{ mappings: MappingInfo[]; model: ModelStatus }>("/api/formats")
      .then((i) => (info = i))
      .catch((e: Error) => (error = e.message));
  }
  $effect(load);

  async function act(action: "test" | "save" | "preview" | "suggest") {
    const f = sample?.[0];
    if (!f) {
      msg = "Attach a sample file from the bank first.";
      return;
    }
    busy = true;
    msg = "";
    const form = new FormData();
    form.append("sample", f);
    form.append("spec", spec);
    form.append("action", action);
    try {
      res = await upload<FormatsResult>("/api/formats", form);
      if (res.spec) spec = res.spec;
      if (res.saved) {
        msg = `Saved ${res.test?.mapping}. Files with these columns now import with it.`;
        load();
      }
    } catch (e) {
      msg = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  async function remove(name: string) {
    try {
      await post("/api/formats/remove", { name });
      msg = `Removed ${name}. Records it imported are kept.`;
      load();
    } catch (e) {
      msg = (e as Error).message;
    }
  }
</script>

{#if error}
  <Notice tone="error" message={error} />
{:else if !info}
  <Spinner />
{:else}
  {#if msg}<Notice tone="info" variant="inline" message={msg} />{/if}
  <section>
    <h2>Your formats</h2>
    {#if info.mappings.length}
      <Table ariaLabel="Your formats" unsorted>
        {#snippet header()}
          <TableHeaderCell label="Name" />
          <TableHeaderCell label="Institution" />
          <TableHeaderCell label="Saved" />
          <TableHeaderCell label="" />
        {/snippet}
        {#each info.mappings as m (m.name)}
          <tr>
            <td class="mono">{m.name}{#if m.problem} <Chip size="sm" tone="danger">{m.problem}</Chip>{/if}</td>
            <td>{m.institution}</td>
            <td class="nowrap">{m.created_at}</td>
            <td><Button size="sm" tone="danger" surface="outline" label="Remove" onclick={() => remove(m.name)} /></td>
          </tr>
        {/each}
      </Table>
    {:else}
      <EmptyState title="No formats of your own" description="Describe a bank's export once below; files with its columns then import automatically." />
    {/if}
  </section>

  <section>
    <h2>Describe a bank's export</h2>
    <p class="small muted">Write a mapping (JSON) naming the file's columns, test it on a real export, and save it only once the test passes. See docs/formats.md for the fields.</p>
    <label class="file">Sample file from the bank<input type="file" accept=".csv,.xlsx" bind:files={sample} /></label>
    <textarea bind:value={spec} rows="12" spellcheck="false" placeholder={'{"name": "examplebank", "institution": "Example Bank", "date": {"column": "Date", "format": "02/01/2006"}, ...}'}></textarea>
    <div class="row">
      <Button label="Test" disabled={busy} onclick={() => act("test")} />
      <Button tone="success" surface="solid" label="Save format" disabled={busy || !res?.test?.ok} onclick={() => act("save")} />
      {#if info.model.enabled}
        <Button label="Show what would be sent to the model" disabled={busy} onclick={() => act("preview")} />
        {#if res?.suggestion && !res.suggestion.sent && !res.suggestion.blocked}
          <Button tone="info" surface="solid" busy={busy} label="Ask the model to suggest one" onclick={() => act("suggest")} />
        {/if}
      {/if}
    </div>
    {#if res?.error}<Notice tone="warning" variant="inline" message={res.error} />{/if}
    {#if res?.suggestion && !res.suggestion.sent}
      <PromptPreview dest={res.suggestion} prompt={res.suggestion.prompt} what={`The header and a few redacted rows of ${res.suggestion.file}`} />
    {/if}
    {#if res?.suggestion?.next_steps}<p class="small">{res.suggestion.next_steps}</p>{/if}
    {#if res?.test}
      {@const t = res.test}
      <Notice
        tone={t.ok ? "success" : "warning"}
        variant="inline"
        title={t.ok ? "The test passed" : "The test did not pass"}
        message={`${t.records} record(s) from ${t.rows} row(s); ${t.skipped} skipped. ${[...(t.problems ?? []), ...(t.warnings ?? [])].join(" ")}`}
      />
      {#each t.row_errors ?? [] as e (e.row)}<p class="small">Row {e.row}: {e.message}</p>{/each}
      {#if t.preview?.length}
        <Table ariaLabel="Preview of the records" unsorted>
          {#snippet header()}
            <TableHeaderCell label="Date" />
            <TableHeaderCell label="Description" />
            <TableHeaderCell label="Amount" numeric />
            <TableHeaderCell label="Kind" />
          {/snippet}
          {#each t.preview as r (r.id)}
            <tr><td class="nowrap">{r.date}</td><td>{r.description}</td><td class="num">{money(r.amount)}</td><td>{r.kind}</td></tr>
          {/each}
        </Table>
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
  }
  textarea {
    font-family: var(--font-mono);
    font-size: var(--font-size-sm);
    padding: var(--space-4);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background: var(--bg-surface);
    color: var(--text-primary);
    resize: vertical;
  }
  .row {
    display: flex;
    gap: var(--space-4);
    flex-wrap: wrap;
  }
  .file {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    font-size: var(--font-size-sm);
  }
  .mono {
    font-family: var(--font-mono);
  }
  .nowrap {
    white-space: nowrap;
  }
</style>
